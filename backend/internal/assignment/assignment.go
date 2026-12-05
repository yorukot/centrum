// Package assignment implements agent assignments: a human assigns an agent
// to one challenge (PUT/DELETE /agents/{agentId}/assignment, web only; agent
// creation with assign_challenge_id), or a supervisor assigns one of its
// workers (/me/fleet/...; package supervisor). The agent sees it in GET /me
// and the agent layer (/me/...) works on it. Supervisors are never assigned.
//
// Storage: agents.assigned_challenge_id is the workspace primary of the
// target at assignment time (a merged target resolves to its primary).
// Later merges do not rewrite it; readers resolve its current workspace.
// Archived agents have no assignment (agents_archived_unassigned_check).
//
// Locks: the old and new workspace primaries (FOR NO KEY UPDATE, ID order),
// then the agent row; see package workspace. Changing an assignment records
// agent.unassigned on the old challenge and agent.assigned on the new one
// (meaningful progress for both) and publishes the agent.assigned event.
package assignment

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

var (
	// ErrUnknownChallenge: the target is not a challenge of the agent's team.
	ErrUnknownChallenge = errors.New("assignment: unknown challenge")
	// ErrArchived: archived agents cannot be assigned.
	ErrArchived = errors.New("assignment: agent archived")
	// ErrSupervisor: supervisors are never assigned.
	ErrSupervisor = errors.New("assignment: agent is a supervisor")
)

// Reasons of agent.unassigned.
const (
	ReasonUnassigned = "unassigned"
	ReasonReassigned = "reassigned"
	ReasonArchived   = "archived"
)

// Change is an assignment change made by a human (ByUserID) or by the
// agent's supervisor (ByAgentID set: the supervisor is the activities' actor
// and assigned_by_user_id stays NULL).
type Change struct {
	AgentID uuid.UUID
	TeamID  uuid.UUID
	// ChallengeID is the target (any challenge of the team; nil unassigns).
	ChallengeID *uuid.UUID
	ByUserID    uuid.UUID
	ByAgentID   *uuid.UUID
	// Before runs first inside the transaction (agent creation inserts the
	// agent there); it must be safe to run again on a retry.
	Before func(ctx context.Context, q *store.Queries) error
	// After runs last inside the transaction when the assignment changed,
	// with the agent as locked before the change; it must be safe to run
	// again on a retry. Lock no challenge row in it (they come first in the
	// lock order).
	After func(ctx context.Context, q *store.Queries, agent store.Agent, res Result) error
}

func (c Change) actor() activity.Actor {
	if c.ByAgentID != nil {
		return activity.Agent(*c.ByAgentID)
	}
	return activity.Human(c.ByUserID)
}

// Result is the outcome of Set.
type Result struct {
	Previous *uuid.UUID // the previous assignment (stored challenge ID)
	Current  *uuid.UUID // the new assignment (a workspace primary)
	// CompetitionID is the new assignment's competition (or the previous
	// one's when unassigned).
	CompetitionID *uuid.UUID
	Changed       bool
}

// Set changes an agent's assignment. Call Publish after it returns.
func Set(ctx context.Context, d *app.Deps, c Change) (Result, error) {
	var res Result
	var err error
	for attempt := 1; ; attempt++ {
		res, err = trySet(ctx, d, c)
		if !errors.Is(err, workspace.ErrChanged) || attempt >= workspace.MaxAttempts {
			return res, err
		}
	}
}

func trySet(ctx context.Context, d *app.Deps, c Change) (Result, error) {
	// Unlocked reads decide what to lock; everything is re-checked under the locks.
	var stored *uuid.UUID
	if c.Before == nil {
		a, err := d.Queries.AuthzGetAgent(ctx, c.AgentID)
		if err != nil {
			return Result{}, err
		}
		stored = a.AssignedChallengeID
	}
	var target *store.AssignmentGetTargetRow
	if c.ChallengeID != nil {
		t, err := d.Queries.AssignmentGetTarget(ctx, *c.ChallengeID)
		if db.IsNoRows(err) || (err == nil && t.TeamID != c.TeamID) {
			return Result{}, ErrUnknownChallenge
		}
		if err != nil {
			return Result{}, err
		}
		target = &t
	}
	var oldPrimary *uuid.UUID
	if stored != nil {
		ws, err := d.Queries.WorkspaceResolve(ctx, *stored)
		if err != nil && !db.IsNoRows(err) {
			return Result{}, err
		}
		if err == nil {
			oldPrimary = &ws
		}
	}

	var res Result
	err := d.InTx(ctx, func(q *store.Queries) error {
		res = Result{}
		if c.Before != nil {
			if err := c.Before(ctx, q); err != nil {
				return err
			}
		}
		var ids []uuid.UUID
		if target != nil {
			ids = append(ids, target.WorkspaceID)
		}
		if oldPrimary != nil && (target == nil || *oldPrimary != target.WorkspaceID) {
			ids = append(ids, *oldPrimary)
		}
		locked, err := workspace.LockChallenges(ctx, q, ids, nil)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if locked[id].MergedIntoID != nil {
				return workspace.ErrChanged // merged meanwhile: resolve again
			}
		}
		agent, err := q.AgentLock(ctx, c.AgentID)
		if err != nil {
			return err
		}
		if c.Before == nil && !equalID(agent.AssignedChallengeID, stored) {
			return workspace.ErrChanged
		}
		if agent.ArchivedAt != nil {
			if target == nil {
				return nil // nothing to clear
			}
			return ErrArchived
		}
		if domain.AgentKind(agent.Kind) == domain.AgentSupervisor {
			if target == nil {
				return nil // never assigned
			}
			return ErrSupervisor
		}
		res.Previous = agent.AssignedChallengeID
		if target != nil {
			res.Current = &target.WorkspaceID
			res.CompetitionID = &target.CompetitionID
		} else if oldPrimary != nil {
			cid := locked[*oldPrimary].CompetitionID
			res.CompetitionID = &cid
		}
		if equalID(res.Previous, res.Current) {
			return nil
		}
		now := d.Activity.Now()
		params := store.AssignmentSetParams{ID: c.AgentID, Now: now}
		actor := c.actor()
		if target != nil {
			params.ChallengeID, params.AssignedAt, params.AssignedByUserID = &target.WorkspaceID, &now, actor.UserID
		}
		if err := q.AssignmentSet(ctx, params); err != nil {
			return fmt.Errorf("assignment: set: %w", err)
		}
		res.Changed = true
		if c.After != nil {
			if err := c.After(ctx, q, agent, res); err != nil {
				return err
			}
		}
		// Same workspace (the stored challenge was merged into the target):
		// the stored ID is refreshed, nothing happened for the activity log.
		if oldPrimary != nil && target != nil && *oldPrimary == target.WorkspaceID {
			return nil
		}
		if oldPrimary != nil {
			reason := ReasonUnassigned
			if target != nil {
				reason = ReasonReassigned
			}
			old := locked[*oldPrimary]
			if _, err := d.Activity.Record(ctx, q, activity.Entry{
				TeamID: c.TeamID, CompetitionID: &old.CompetitionID, ChallengeID: oldPrimary, Actor: actor,
				Kind: domain.ActivityAgentUnassigned, At: now,
				Data: map[string]any{"agent_id": c.AgentID, "agent_name": agent.Name, "reason": reason,
					"next_challenge_id": res.Current},
			}); err != nil {
				return err
			}
		}
		if target != nil {
			if _, err := d.Activity.Record(ctx, q, activity.Entry{
				TeamID: c.TeamID, CompetitionID: &target.CompetitionID, ChallengeID: &target.WorkspaceID, Actor: actor,
				Kind: domain.ActivityAgentAssigned, At: now,
				Data: map[string]any{"agent_id": c.AgentID, "agent_name": agent.Name, "previous_challenge_id": oldPrimary},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

// ClearForArchive clears the assignment of agent (locked FOR UPDATE by the
// caller, inside its transaction) because it is being archived by actor, and
// records agent.unassigned without touching the challenge row (the agent row
// is locked already, and challenge rows come first in the lock order).
func ClearForArchive(ctx context.Context, d *app.Deps, q *store.Queries, agent store.Agent, actor activity.Actor, now time.Time) (Result, error) {
	if agent.AssignedChallengeID == nil {
		return Result{}, nil
	}
	if err := q.AssignmentSet(ctx, store.AssignmentSetParams{ID: agent.ID, Now: now}); err != nil {
		return Result{}, fmt.Errorf("assignment: clear: %w", err)
	}
	t, err := q.AssignmentGetTarget(ctx, *agent.AssignedChallengeID)
	if err != nil {
		return Result{}, err
	}
	if _, err := d.Activity.Record(ctx, q, activity.Entry{
		TeamID: agent.TeamID, CompetitionID: &t.CompetitionID, ChallengeID: &t.WorkspaceID,
		Actor: actor, Kind: domain.ActivityAgentUnassigned,
		Data: map[string]any{"agent_id": agent.ID, "agent_name": agent.Name, "reason": ReasonArchived,
			"next_challenge_id": nil},
		SkipTouch: true, At: now,
	}); err != nil {
		return Result{}, err
	}
	return Result{Previous: agent.AssignedChallengeID, CompetitionID: &t.CompetitionID, Changed: true}, nil
}

// Target is an assignment target locked by LockTargets.
type Target struct {
	WorkspaceID   uuid.UUID
	CompetitionID uuid.UUID
}

// LockTargets resolves challenge IDs of teamID to their workspaces and locks
// them, inside the caller's transaction, for AssignNew; the result is keyed
// by the given IDs. Call it before locking any agent row. ErrUnknownChallenge
// when one is not a challenge of the team; workspace.ErrChanged when one was
// merged meanwhile (retry the transaction).
func LockTargets(ctx context.Context, q *store.Queries, teamID uuid.UUID, challengeIDs []uuid.UUID) (map[uuid.UUID]Target, error) {
	out := make(map[uuid.UUID]Target, len(challengeIDs))
	ids := make([]uuid.UUID, 0, len(challengeIDs))
	for _, id := range challengeIDs {
		t, err := q.AssignmentGetTarget(ctx, id)
		if db.IsNoRows(err) || (err == nil && t.TeamID != teamID) {
			return nil, ErrUnknownChallenge
		}
		if err != nil {
			return nil, err
		}
		out[id] = Target{WorkspaceID: t.WorkspaceID, CompetitionID: t.CompetitionID}
		ids = append(ids, t.WorkspaceID)
	}
	locked, err := workspace.LockChallenges(ctx, q, ids, nil)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if locked[id].MergedIntoID != nil {
			return nil, workspace.ErrChanged
		}
	}
	return out, nil
}

// AssignNew assigns an agent the caller has just created in its transaction
// to a target locked by LockTargets, and records agent.assigned. Call
// Publish after the commit.
func AssignNew(ctx context.Context, d *app.Deps, q *store.Queries, teamID uuid.UUID, agentID uuid.UUID, agentName string,
	t Target, actor activity.Actor, now time.Time) (Result, error) {
	if err := q.AssignmentSet(ctx, store.AssignmentSetParams{
		ID: agentID, Now: now, ChallengeID: &t.WorkspaceID, AssignedAt: &now, AssignedByUserID: actor.UserID,
	}); err != nil {
		return Result{}, fmt.Errorf("assignment: set: %w", err)
	}
	if _, err := d.Activity.Record(ctx, q, activity.Entry{
		TeamID: teamID, CompetitionID: &t.CompetitionID, ChallengeID: &t.WorkspaceID, Actor: actor,
		Kind: domain.ActivityAgentAssigned, At: now,
		Data: map[string]any{"agent_id": agentID, "agent_name": agentName, "previous_challenge_id": nil},
	}); err != nil {
		return Result{}, err
	}
	return Result{Current: &t.WorkspaceID, CompetitionID: &t.CompetitionID, Changed: true}, nil
}

// Publish publishes agent.assigned for a changed assignment (after commit).
func Publish(d *app.Deps, teamID, agentID uuid.UUID, res Result) {
	if !res.Changed {
		return
	}
	d.Broker.Publish(realtime.AgentAssigned(teamID, res.CompetitionID, res.Current, api.AgentAssignedData{
		AgentID: agentID, ChallengeID: res.Current, PreviousChallengeID: res.Previous,
	}))
}

// Load returns an agent's assignment (nil when it has none).
func Load(ctx context.Context, q *store.Queries, agentID uuid.UUID) (*api.AgentAssignment, error) {
	row, err := q.AssignmentGetForAgent(ctx, agentID)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &api.AgentAssignment{
		ChallengeID: row.ChallengeID, ChallengeName: row.ChallengeName,
		CompetitionID: row.CompetitionID, CompetitionName: row.CompetitionName, AssignedAt: row.AssignedAt,
	}
	if row.AssignedByUserID != nil {
		out.AssignedBy = &api.UserRef{ID: *row.AssignedByUserID, DisplayName: deref(row.AssignedByDisplayName)}
	}
	return out, nil
}

func equalID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
