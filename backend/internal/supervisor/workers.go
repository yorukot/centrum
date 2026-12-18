package supervisor

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/agent"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/assignment"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// Limits (see CreateSupervisorRequest and AddWorkersRequest in openapi.yaml).
const (
	MaxPrefixLength       = 80
	MaxHarnessLength      = 100
	MaxCreateChallenges   = 32
	MaxWorkerGroups       = 10
	DefaultPrefix         = "agent"
	WorkerTokenName       = "supervisor"
	maxNameRetries        = 3
	trailingNumberPattern = `-[0-9]+$`
)

// ErrFleetFull: the supervisor would have more than
// domain.MaxWorkersPerSupervisor active workers (422 fleet-full).
var ErrFleetFull = errors.New("supervisor: fleet full")

// ErrNotSupervisor: the agent is not a supervisor (404).
var ErrNotSupervisor = errors.New("supervisor: not a supervisor")

var (
	prefixRe         = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	trailingNumberRe = regexp.MustCompile(trailingNumberPattern)
)

// ValidPrefix: a worker name prefix is folder-safe (worker names become
// folder names).
func ValidPrefix(p string) bool { return len(p) <= MaxPrefixLength && prefixRe.MatchString(p) }

// PlanNames returns count names "<prefix>-<n>" for n = 1, 2, ..., skipping
// lower-cased names in taken (as the web app's planNames).
func PlanNames(prefix string, count int, taken map[string]bool) []string {
	out := make([]string, 0, count)
	for n := 1; len(out) < count; n++ {
		name := prefix + "-" + strconv.Itoa(n)
		if !taken[strings.ToLower(name)] {
			out = append(out, name)
		}
	}
	return out
}

// Spec is what new workers get: harness, model and the name prefix.
type Spec struct {
	Harness, Model *string
	Prefix         string
}

// Defaults are the spec of the supervisor's newest active worker (the
// prefix: its name without a trailing "-<number>"), or no harness, no model
// and DefaultPrefix when it has none.
func Defaults(ctx context.Context, q *store.Queries, supID uuid.UUID) (Spec, error) {
	w, err := q.SupervisorNewestWorker(ctx, supID)
	if db.IsNoRows(err) {
		return Spec{Prefix: DefaultPrefix}, nil
	}
	if err != nil {
		return Spec{}, err
	}
	prefix := trailingNumberRe.ReplaceAllString(w.Name, "")
	if !ValidPrefix(prefix) {
		prefix = DefaultPrefix
	}
	return Spec{Harness: w.Harness, Model: w.Model, Prefix: prefix}, nil
}

// Batch is how many workers one challenge gets, and what they are.
type Batch struct {
	ChallengeID uuid.UUID
	Count       int
	Spec        Spec
}

// challengeIDs are the batches' challenges, each once, in order.
func challengeIDs(batches []Batch) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(batches))
	for _, b := range batches {
		if !slices.Contains(ids, b.ChallengeID) {
			ids = append(ids, b.ChallengeID)
		}
	}
	return ids
}

// Added is the outcome of adding workers: their IDs in batch order, and
// what to publish after the commit.
type Added struct {
	IDs        []uuid.UUID
	names      []string
	challenges []uuid.UUID // the stored challenge of each
	results    []assignment.Result
	teamID     uuid.UUID
}

// Publish publishes agent.assigned and agent.updated for every new worker
// (after the commit).
func (a Added) Publish(ctx context.Context, d *app.Deps) {
	for i, id := range a.IDs {
		assignment.Publish(d, a.teamID, id, a.results[i])
		agent.PublishUpdated(ctx, d, id)
	}
}

// Adder says who adds workers: actor for the activities, tokenBy as the
// creator of their tokens (nil: the supervisor), and own when the supervisor
// adds them itself (they are then not reported back at its check-in).
type Adder struct {
	Actor   activity.Actor
	TokenBy *uuid.UUID
	Own     bool
}

// AddWorkers creates workers of supervisor supID, assigned per batch, each
// with a stored token, in one transaction: the targets are locked first,
// then the supervisor row (so the cap is checked race-free). Retried when a
// target was merged meanwhile or a planned name was taken concurrently.
// ErrArchived, ErrNotSupervisor, ErrFleetFull, assignment.ErrUnknownChallenge.
func AddWorkers(ctx context.Context, d *app.Deps, supID uuid.UUID, batches []Batch, by Adder) (Added, error) {
	var out Added
	var err error
	for attempt := 1; ; attempt++ {
		err = d.InTx(ctx, func(q *store.Queries) error {
			targets, err := assignment.LockTargets(ctx, q, teamOf(ctx, q, supID), challengeIDs(batches))
			if err != nil {
				return err
			}
			sup, err := q.AgentLock(ctx, supID)
			if err != nil {
				return err
			}
			if domain.AgentKind(sup.Kind) != domain.AgentSupervisor {
				return ErrNotSupervisor
			}
			if sup.ArchivedAt != nil {
				return ErrArchived
			}
			out, err = createWorkers(ctx, d, q, sup, targets, batches, by, d.Now())
			if err != nil || !by.Own {
				return err
			}
			return noteOwn(ctx, q, supID, func(st *state) {
				for i, id := range out.IDs {
					st.Workers[id.String()] = workerState{Name: out.names[i], Challenge: out.challenges[i].String(),
						Fresh: domain.FreshnessUnknown}
				}
			})
		})
		retry := errors.Is(err, workspace.ErrChanged) && attempt < workspace.MaxAttempts ||
			db.IsUniqueViolation(err, agent.NameConstraint) && attempt < maxNameRetries
		if !retry {
			return out, err
		}
	}
}

// teamOf is the supervisor's team (unlocked: a team never changes).
func teamOf(ctx context.Context, q *store.Queries, supID uuid.UUID) uuid.UUID {
	a, err := q.AuthzGetAgent(ctx, supID)
	if err != nil {
		return uuid.Nil // LockTargets then answers ErrUnknownChallenge; AgentLock the real error
	}
	return a.TeamID
}

// createWorkers inserts the workers of sup (locked, active) for batches on
// targets (locked), checks the cap, assigns them and issues their tokens.
func createWorkers(ctx context.Context, d *app.Deps, q *store.Queries, sup store.Agent, targets map[uuid.UUID]assignment.Target,
	batches []Batch, by Adder, now time.Time) (Added, error) {
	total := 0
	for _, b := range batches {
		total += b.Count
	}
	have, err := q.SupervisorWorkerCount(ctx, sup.ID)
	if err != nil {
		return Added{}, err
	}
	if have+int64(total) > domain.MaxWorkersPerSupervisor {
		return Added{}, ErrFleetFull
	}
	takenList, err := q.SupervisorTakenNames(ctx, sup.TeamID)
	if err != nil {
		return Added{}, err
	}
	taken := make(map[string]bool, len(takenList))
	for _, n := range takenList {
		taken[n] = true
	}
	out := Added{teamID: sup.TeamID}
	for _, b := range batches {
		t := targets[b.ChallengeID]
		// Planned per batch, so a later batch with the same prefix goes on numbering.
		names := PlanNames(b.Spec.Prefix, b.Count, taken)
		for _, name := range names {
			taken[strings.ToLower(name)] = true
		}
		for i := range b.Count {
			id, err := uuid.NewV7()
			if err != nil {
				return Added{}, err
			}
			w, err := q.AgentCreate(ctx, store.AgentCreateParams{
				ID: id, TeamID: sup.TeamID, OwnerUserID: sup.OwnerUserID, Name: names[i], Harness: b.Spec.Harness,
				Model: b.Spec.Model, Kind: string(domain.AgentWorker), SupervisorID: &sup.ID, Now: now,
			})
			if err != nil {
				return Added{}, err
			}
			res, err := assignment.AssignNew(ctx, d, q, sup.TeamID, id, w.Name, t, by.Actor, now)
			if err != nil {
				return Added{}, err
			}
			if _, _, err := agent.IssueToken(ctx, d, q, w, WorkerTokenName, by.TokenBy, nil); err != nil {
				return Added{}, err
			}
			out.IDs = append(out.IDs, id)
			out.names = append(out.names, w.Name)
			out.challenges = append(out.challenges, t.WorkspaceID)
			out.results = append(out.results, res)
		}
	}
	return out, nil
}
