// Package activity is the single place that writes the activities table and
// maintains the presence/activity timestamps of challenges, participants and
// agents according to these rules (docs/src/content/docs/server/progress.md,
// "Activity and presence"):
//
//   - Human meaningful actions bump challenges.last_human_update_at and the
//     human participant's last_activity_at/last_seen_at. Agents never touch
//     last_human_update_at.
//   - Agent meaningful actions bump challenges.last_agent_activity_at, the
//     agent participant's last_activity_at/last_seen_at and agents.last_seen_at.
//   - A finding (message kind "finding") from anyone bumps challenges.last_finding_at.
//   - Meaningful progress (any message, artifact uploads, participation joins
//     and status/objective changes, assignment changes; domain.ActivityKind.Progress)
//     bumps challenges.last_progress_at, which drives the progress state.
//   - System actors (sync) bump nothing except findings.
//   - Observed presence (polling, reading, heartbeats) only bumps last_seen_at
//     (ObserveAgent / ObserveHuman), throttled to once per 15 s per pair.
//   - Challenge timestamps and participations belong to the workspace: the
//     queries bump the workspace primary of the given challenge (a merged
//     challenge's primary), so callers may pass any member's ID. Callers that
//     write collaboration state hold the workspace lock (package workspace).
//
// Record and Touch run inside the caller's transaction (pass the tx-bound
// *store.Queries); Observe* run outside transactions.
package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// DefaultObserveEvery is the presence write throttle per (participant, challenge).
const DefaultObserveEvery = 15 * time.Second

// Actor identifies who performed an action.
type Actor struct {
	Kind    domain.ActorKind
	UserID  *uuid.UUID
	AgentID *uuid.UUID
}

// Human returns a human actor.
func Human(userID uuid.UUID) Actor { return Actor{Kind: domain.ActorHuman, UserID: &userID} }

// Agent returns an agent actor.
func Agent(agentID uuid.UUID) Actor { return Actor{Kind: domain.ActorAgent, AgentID: &agentID} }

// System returns the system actor (e.g. competition sync).
func System() Actor { return Actor{Kind: domain.ActorSystem} }

// ActorOf returns the actor of an authenticated principal.
func ActorOf(p *httpapi.Principal) Actor {
	if p.IsAgent() {
		return Agent(p.AgentID)
	}
	return Human(p.UserID)
}

func (a Actor) validate() error {
	switch a.Kind {
	case domain.ActorHuman:
		if a.UserID == nil || a.AgentID != nil {
			return errors.New("activity: human actor needs UserID only")
		}
	case domain.ActorAgent:
		if a.AgentID == nil || a.UserID != nil {
			return errors.New("activity: agent actor needs AgentID only")
		}
	case domain.ActorSystem:
		if a.UserID != nil || a.AgentID != nil {
			return errors.New("activity: system actor has no IDs")
		}
	default:
		return fmt.Errorf("activity: unknown actor kind %q", a.Kind)
	}
	return nil
}

// Entry is one activity row to append.
type Entry struct {
	TeamID        uuid.UUID
	CompetitionID *uuid.UUID // required when ChallengeID is set
	ChallengeID   *uuid.UUID
	Actor         Actor
	Kind          domain.ActivityKind
	// Data is the kind-specific payload (see ActivityKind in openapi.yaml);
	// nil stores {}. It must marshal to a JSON object.
	Data any
	// SkipTouch records the row without applying the presence rules.
	SkipTouch bool
	// At overrides the timestamp (default: the recorder clock).
	At time.Time
}

// Touch describes a meaningful action that needs the presence rules applied
// without an activity row (e.g. publishing a message).
type Touch struct {
	ChallengeID uuid.UUID
	Actor       Actor
	// Finding bumps challenges.last_finding_at (message kind "finding").
	Finding bool
	// Progress bumps challenges.last_progress_at (any message; Record sets it
	// from domain.ActivityKind.Progress).
	Progress bool
	At       time.Time
}

// Options configures a Recorder.
type Options struct {
	Now          func() time.Time
	ObserveEvery time.Duration
	Logger       *slog.Logger
}

// Recorder appends activities and maintains presence timestamps.
type Recorder struct {
	q            *store.Queries // pool-bound, used by Observe*
	now          func() time.Time
	observeEvery time.Duration
	logger       *slog.Logger

	mu       sync.Mutex
	observed map[observeKey]time.Time
}

type observeKey struct {
	who         uuid.UUID
	challengeID uuid.UUID
}

// NewRecorder returns a Recorder; q (pool-bound) is used for presence observations.
func NewRecorder(q *store.Queries, opts Options) *Recorder {
	r := &Recorder{q: q, now: opts.Now, observeEvery: opts.ObserveEvery, logger: opts.Logger, observed: map[observeKey]time.Time{}}
	if r.now == nil {
		r.now = time.Now
	}
	if r.observeEvery <= 0 {
		r.observeEvery = DefaultObserveEvery
	}
	if r.logger == nil {
		r.logger = slog.Default()
	}
	return r
}

// Now returns the recorder's clock (UTC).
func (r *Recorder) Now() time.Time { return r.now().UTC() }

// Record appends an activity row inside the caller's transaction and, unless
// SkipTouch is set, applies the presence rules for e.Actor on e.ChallengeID.
func (r *Recorder) Record(ctx context.Context, q *store.Queries, e Entry) (store.Activity, error) {
	if !e.Kind.Valid() {
		return store.Activity{}, fmt.Errorf("activity: unknown kind %q", e.Kind)
	}
	if err := e.Actor.validate(); err != nil {
		return store.Activity{}, err
	}
	if e.ChallengeID != nil && e.CompetitionID == nil {
		return store.Activity{}, errors.New("activity: CompetitionID is required with ChallengeID")
	}
	data := json.RawMessage(`{}`)
	if e.Data != nil {
		b, err := json.Marshal(e.Data)
		if err != nil {
			return store.Activity{}, fmt.Errorf("activity: marshal data: %w", err)
		}
		if len(b) == 0 || b[0] != '{' {
			return store.Activity{}, errors.New("activity: Data must marshal to a JSON object")
		}
		data = b
	}
	at := e.At
	if at.IsZero() {
		at = r.Now()
	}
	id, err := uuid.NewV7()
	if err != nil {
		return store.Activity{}, err
	}
	row, err := q.ActivityInsert(ctx, store.ActivityInsertParams{
		ID:            id,
		TeamID:        e.TeamID,
		CompetitionID: e.CompetitionID,
		ChallengeID:   e.ChallengeID,
		ActorKind:     string(e.Actor.Kind),
		ActorUserID:   e.Actor.UserID,
		ActorAgentID:  e.Actor.AgentID,
		Kind:          string(e.Kind),
		Data:          data,
		CreatedAt:     at,
	})
	if err != nil {
		return store.Activity{}, fmt.Errorf("activity: insert: %w", err)
	}
	if e.ChallengeID != nil && !e.SkipTouch {
		if err := r.Touch(ctx, q, Touch{ChallengeID: *e.ChallengeID, Actor: e.Actor, Progress: e.Kind.Progress(), At: at}); err != nil {
			return store.Activity{}, err
		}
	}
	return row, nil
}

// Touch applies the presence rules for a meaningful action inside the caller's transaction.
func (r *Recorder) Touch(ctx context.Context, q *store.Queries, t Touch) error {
	if err := t.Actor.validate(); err != nil {
		return err
	}
	at := t.At
	if at.IsZero() {
		at = r.Now()
	}
	human := t.Actor.Kind == domain.ActorHuman
	agent := t.Actor.Kind == domain.ActorAgent
	if human || agent || t.Finding || t.Progress {
		if err := q.ActivityBumpChallenge(ctx, store.ActivityBumpChallengeParams{
			ChallengeID: t.ChallengeID, At: at, Human: human, Agent: agent, Finding: t.Finding, Progress: t.Progress,
		}); err != nil {
			return fmt.Errorf("activity: bump challenge: %w", err)
		}
	}
	if human || agent {
		if err := q.ActivityBumpParticipant(ctx, store.ActivityBumpParticipantParams{
			ChallengeID: t.ChallengeID, At: at, UserID: t.Actor.UserID, AgentID: t.Actor.AgentID,
		}); err != nil {
			return fmt.Errorf("activity: bump participant: %w", err)
		}
	}
	if agent {
		if err := q.ActivityBumpAgentSeen(ctx, store.ActivityBumpAgentSeenParams{AgentID: *t.Actor.AgentID, At: at}); err != nil {
			return fmt.Errorf("activity: bump agent: %w", err)
		}
	}
	return nil
}

// ObserveAgent records that an agent made a request scoped to challengeID:
// its participation's last_seen_at is updated (at most once per ObserveEvery).
// Not meaningful activity. Called automatically by httpapi.Authorizer.Challenge;
// errors are logged, never returned.
func (r *Recorder) ObserveAgent(ctx context.Context, agentID, challengeID uuid.UUID) {
	r.observe(ctx, observeKey{who: agentID, challengeID: challengeID}, nil, &agentID)
}

// ObserveHuman is ObserveAgent for human heartbeats.
func (r *Recorder) ObserveHuman(ctx context.Context, userID, challengeID uuid.UUID) {
	r.observe(ctx, observeKey{who: userID, challengeID: challengeID}, &userID, nil)
}

func (r *Recorder) observe(ctx context.Context, key observeKey, userID, agentID *uuid.UUID) {
	now := r.Now()
	r.mu.Lock()
	if last, ok := r.observed[key]; ok && now.Sub(last) < r.observeEvery {
		r.mu.Unlock()
		return
	}
	r.observed[key] = now
	if len(r.observed) > 10000 {
		for k, t := range r.observed {
			if now.Sub(t) >= r.observeEvery {
				delete(r.observed, k)
			}
		}
	}
	r.mu.Unlock()

	err := r.q.ActivityObserveParticipant(context.WithoutCancel(ctx), store.ActivityObserveParticipantParams{
		ChallengeID: key.challengeID, At: now, UserID: userID, AgentID: agentID,
	})
	if err != nil {
		r.logger.Warn("activity: observe presence", slog.Any("error", err))
	}
}
