package participation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
)

// MaxObjectiveLength is the objective limit in characters (runes), matching
// the challenge_participants_objective_length CHECK.
const MaxObjectiveLength = 1000

// ErrNotParticipating is returned when the caller has no current
// participation (never joined, or left).
var ErrNotParticipating = errors.New("participation: not participating")

// Result describes the outcome of a participation write.
type Result struct {
	// Participant is the row after the write (presence timestamps bumped by
	// the activity recorder are not reflected; reload with Load).
	Participant store.ChallengeParticipant
	// Created is true when the row was inserted (first join).
	Created bool
	// Changed is true when anything was written; publish an event after commit.
	Changed bool
}

// NormalizeObjective trims an objective; an empty objective becomes nil.
func NormalizeObjective(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

func ownKey(p *httpapi.Principal) (userID, agentID *uuid.UUID, kind domain.ParticipantKind) {
	if p.IsAgent() {
		return nil, p.AgentIDPtr(), domain.ParticipantAgent
	}
	return p.UserIDPtr(), nil, domain.ParticipantHuman
}

// LockOwn returns the caller's participation row in challengeID (a workspace
// primary) locked FOR UPDATE (db.IsNoRows when there is none). Callers hold
// the workspace lock already (workspace.InTx), which is taken before any
// participation row.
func LockOwn(ctx context.Context, q *store.Queries, challengeID uuid.UUID, p *httpapi.Principal) (store.ChallengeParticipant, error) {
	userID, agentID, _ := ownKey(p)
	return q.ParticipationLockOwn(ctx, store.ParticipationLockOwnParams{ChallengeID: challengeID, UserID: userID, AgentID: agentID})
}

// JoinOptions are the inputs of Join.
type JoinOptions struct {
	// Status applied on join (default working).
	Status *domain.ReportedStatus
	// Objective: unset keeps the current objective, null clears it.
	Objective api.Optional[string]
	// EnsureOnly leaves a current participation untouched (auto-join when a
	// human publishes); a missing or left participation is created/resumed.
	EnsureOnly bool
}

// Join creates or resumes the caller's participation in the workspace of
// scope inside the caller's transaction (which holds the workspace lock) and
// records participation activities. Without EnsureOnly an existing current
// participation is updated with Status (default working) and Objective.
func Join(ctx context.Context, d *app.Deps, q *store.Queries, scope httpapi.ChallengeScope, p *httpapi.Principal, opts JoinOptions) (Result, error) {
	status := domain.StatusWorking
	if opts.Status != nil {
		status = *opts.Status
	}
	objective := NormalizeObjective(opts.Objective.Ptr())
	row, err := LockOwn(ctx, q, scope.WorkspaceID(), p)
	if db.IsNoRows(err) {
		now := d.Activity.Now()
		id, err := uuid.NewV7()
		if err != nil {
			return Result{}, err
		}
		userID, agentID, kind := ownKey(p)
		var finishedAt *time.Time
		if status == domain.StatusFinished {
			finishedAt = &now
		}
		ins, err := q.ParticipationInsert(ctx, store.ParticipationInsertParams{
			ID: id, ChallengeID: scope.WorkspaceID(), Kind: string(kind), UserID: userID, AgentID: agentID,
			Status: string(status), Objective: objective, Now: now, FinishedAt: finishedAt,
		})
		switch {
		case err == nil:
			if err := record(ctx, d, q, scope, p, domain.ActivityParticipationJoined,
				map[string]any{"status": status, "objective": objective}, now); err != nil {
				return Result{}, err
			}
			return Result{Participant: ins, Created: true, Changed: true}, nil
		case db.IsNoRows(err):
			// A concurrent request inserted the row first; continue with it.
			row, err = LockOwn(ctx, q, scope.WorkspaceID(), p)
			if err != nil {
				return Result{}, fmt.Errorf("participation: reload after concurrent join: %w", err)
			}
		default:
			return Result{}, fmt.Errorf("participation: insert: %w", err)
		}
	} else if err != nil {
		return Result{}, fmt.Errorf("participation: lock: %w", err)
	}

	if opts.EnsureOnly && row.LeftAt == nil {
		return Result{Participant: row}, nil
	}
	newObjective := row.Objective
	if opts.Objective.Set {
		newObjective = objective
	}
	return apply(ctx, d, q, scope, p, row, status, newObjective, row.LeftAt != nil)
}

// Update changes the caller's reported status and/or objective (nil status
// keeps it; unset objective keeps it). ErrNotParticipating when the caller
// has not joined or has left.
func Update(ctx context.Context, d *app.Deps, q *store.Queries, scope httpapi.ChallengeScope, p *httpapi.Principal,
	status *domain.ReportedStatus, objective api.Optional[string],
) (Result, error) {
	row, err := LockOwn(ctx, q, scope.WorkspaceID(), p)
	if db.IsNoRows(err) {
		return Result{}, ErrNotParticipating
	}
	if err != nil {
		return Result{}, fmt.Errorf("participation: lock: %w", err)
	}
	if row.LeftAt != nil {
		return Result{}, ErrNotParticipating
	}
	newStatus := domain.ReportedStatus(row.Status)
	if status != nil {
		newStatus = *status
	}
	newObjective := row.Objective
	if objective.Set {
		newObjective = NormalizeObjective(objective.Ptr())
	}
	return apply(ctx, d, q, scope, p, row, newStatus, newObjective, false)
}

// Leave marks the caller's participation as left. Leaving when not
// participating is a no-op (Changed false).
func Leave(ctx context.Context, d *app.Deps, q *store.Queries, scope httpapi.ChallengeScope, p *httpapi.Principal) (Result, error) {
	row, err := LockOwn(ctx, q, scope.WorkspaceID(), p)
	if db.IsNoRows(err) {
		return Result{}, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("participation: lock: %w", err)
	}
	if row.LeftAt != nil {
		return Result{Participant: row}, nil
	}
	now := d.Activity.Now()
	saved, err := q.ParticipationSave(ctx, store.ParticipationSaveParams{
		ID: row.ID, Status: row.Status, Objective: row.Objective, JoinedAt: row.JoinedAt, LeftAt: &now,
		FinishedAt: row.FinishedAt, StatusUpdatedAt: row.StatusUpdatedAt, Now: now,
	})
	if err != nil {
		return Result{}, fmt.Errorf("participation: save: %w", err)
	}
	if err := record(ctx, d, q, scope, p, domain.ActivityParticipationLeft, nil, now); err != nil {
		return Result{}, err
	}
	return Result{Participant: saved, Changed: true}, nil
}

// apply writes status/objective (and resumes a left participation) under the
// row lock and records the matching activities. Nothing is written when
// nothing changes.
func apply(ctx context.Context, d *app.Deps, q *store.Queries, scope httpapi.ChallengeScope, p *httpapi.Principal,
	row store.ChallengeParticipant, status domain.ReportedStatus, objective *string, resume bool,
) (Result, error) {
	oldStatus := domain.ReportedStatus(row.Status)
	statusChanged := status != oldStatus
	objectiveChanged := !equalStr(objective, row.Objective)
	if !resume && !statusChanged && !objectiveChanged {
		return Result{Participant: row}, nil
	}
	now := d.Activity.Now()
	joinedAt, leftAt := row.JoinedAt, row.LeftAt
	if resume {
		joinedAt, leftAt = now, nil
	}
	finishedAt := row.FinishedAt
	switch {
	case status != domain.StatusFinished:
		finishedAt = nil
	case statusChanged || finishedAt == nil:
		finishedAt = &now
	}
	statusUpdatedAt := row.StatusUpdatedAt
	if statusChanged || objectiveChanged || resume {
		statusUpdatedAt = &now
	}
	saved, err := q.ParticipationSave(ctx, store.ParticipationSaveParams{
		ID: row.ID, Status: string(status), Objective: objective, JoinedAt: joinedAt, LeftAt: leftAt,
		FinishedAt: finishedAt, StatusUpdatedAt: statusUpdatedAt, Now: now,
	})
	if err != nil {
		return Result{}, fmt.Errorf("participation: save: %w", err)
	}
	if resume {
		err = record(ctx, d, q, scope, p, domain.ActivityParticipationJoined,
			map[string]any{"status": status, "objective": objective}, now)
	} else {
		if statusChanged {
			err = record(ctx, d, q, scope, p, domain.ActivityParticipationStatusChanged,
				map[string]any{"from": oldStatus, "to": status}, now)
		}
		if err == nil && objectiveChanged {
			err = record(ctx, d, q, scope, p, domain.ActivityParticipationObjectiveChanged,
				map[string]any{"objective": objective}, now)
		}
	}
	if err != nil {
		return Result{}, err
	}
	return Result{Participant: saved, Changed: true}, nil
}

// record appends a participation activity. Participations belong to the
// workspace, so their activities are recorded on the workspace primary.
func record(ctx context.Context, d *app.Deps, q *store.Queries, scope httpapi.ChallengeScope, p *httpapi.Principal,
	kind domain.ActivityKind, data any, at time.Time,
) error {
	wsID := scope.WorkspaceID()
	_, err := d.Activity.Record(ctx, q, activity.Entry{
		TeamID: scope.TeamID(), CompetitionID: &scope.Competition.ID, ChallengeID: &wsID,
		Actor: activity.ActorOf(p), Kind: kind, Data: data, At: at,
	})
	if err != nil {
		return fmt.Errorf("participation: record %s: %w", kind, err)
	}
	return nil
}

func equalStr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// ToAPI converts a participation row and its joined names to the wire type.
// Freshness and is_active are computed from now and staleAfter.
func ToAPI(row store.ChallengeParticipant, userName, agentName *string, ownerID *uuid.UUID, ownerName *string,
	now time.Time, staleAfter time.Duration,
) api.Participant {
	out := api.Participant{
		ID:              row.ID,
		ChallengeID:     row.ChallengeID,
		Kind:            domain.ParticipantKind(row.Kind),
		Status:          domain.ReportedStatus(row.Status),
		Objective:       row.Objective,
		JoinedAt:        row.JoinedAt,
		LeftAt:          row.LeftAt,
		FinishedAt:      row.FinishedAt,
		LastSeenAt:      row.LastSeenAt,
		LastActivityAt:  row.LastActivityAt,
		StatusUpdatedAt: row.StatusUpdatedAt,
	}
	out.Freshness = domain.ComputeFreshness(row.LastSeenAt, now, staleAfter)
	out.IsActive = domain.IsActiveParticipant(out.Status, row.LeftAt, out.Freshness)
	if row.UserID != nil {
		out.User = &api.UserRef{ID: *row.UserID, DisplayName: deref(userName)}
	}
	if row.AgentID != nil {
		ref := api.AgentRef{ID: *row.AgentID, Name: deref(agentName)}
		if ownerID != nil {
			ref.Owner = api.UserRef{ID: *ownerID, DisplayName: deref(ownerName)}
		}
		out.Agent = &ref
		cursor := row.InboxCursor
		out.InboxCursor = &cursor
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Load reads one participation as its wire type.
func Load(ctx context.Context, d *app.Deps, q *store.Queries, id uuid.UUID) (api.Participant, store.ParticipationGetDetailRow, error) {
	row, err := q.ParticipationGetDetail(ctx, id)
	if err != nil {
		return api.Participant{}, row, err
	}
	return ToAPI(row.ChallengeParticipant, row.UserName, row.AgentName, row.AgentOwnerID, row.AgentOwnerName,
		d.Now(), d.Config.StaleAfter), row, nil
}

// Publish loads a participation and publishes participation.updated. Call it
// after commit; errors are logged, never returned.
func Publish(ctx context.Context, d *app.Deps, id uuid.UUID) {
	p, row, err := Load(ctx, d, d.Queries, id)
	if err != nil {
		httpapi.LoggerFrom(ctx).Warn("participation: publish event", "error", err)
		return
	}
	d.Broker.Publish(realtime.ParticipationUpdated(row.TeamID, row.CompetitionID, p.ChallengeID, p))
}
