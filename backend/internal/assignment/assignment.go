// Package assignment implements agent assignments: a human assigns an agent
// to one challenge (PUT/DELETE /agents/{agentId}/assignment, web only; agent
// creation with assign_challenge_id). The agent sees it in GET /me and the
// agent layer (/me/...) works on it.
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
)

// Reasons of agent.unassigned.
const (
	ReasonUnassigned = "unassigned"
	ReasonReassigned = "reassigned"
	ReasonArchived   = "archived"
)

// Change is an assignment change made by a human.
type Change struct {
	AgentID uuid.UUID
	TeamID  uuid.UUID
	// ChallengeID is the target (any challenge of the team; nil unassigns).
	ChallengeID *uuid.UUID
	ByUserID    uuid.UUID
	// Before runs first inside the transaction (agent creation inserts the
	// agent there); it must be safe to run again on a retry.
	Before func(ctx context.Context, q *store.Queries) error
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
		if target != nil {
			params.ChallengeID, params.AssignedAt, params.AssignedByUserID = &target.WorkspaceID, &now, &c.ByUserID
		}
		if err := q.AssignmentSet(ctx, params); err != nil {
			return fmt.Errorf("assignment: set: %w", err)
		}
		res.Changed = true
		// Same workspace (the stored challenge was merged into the target):
		// the stored ID is refreshed, nothing happened for the activity log.
		if oldPrimary != nil && target != nil && *oldPrimary == target.WorkspaceID {
			return nil
		}
		actor := activity.Actor{Kind: domain.ActorHuman, UserID: &c.ByUserID}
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
// caller, inside its transaction) because it is being archived, and records
// agent.unassigned without touching the challenge row (the agent row is
// locked already, and challenge rows come first in the lock order).
func ClearForArchive(ctx context.Context, d *app.Deps, q *store.Queries, agent store.Agent, by uuid.UUID, now time.Time) (Result, error) {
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
		Actor: activity.Actor{Kind: domain.ActorHuman, UserID: &by}, Kind: domain.ActivityAgentUnassigned,
		Data: map[string]any{"agent_id": agent.ID, "agent_name": agent.Name, "reason": ReasonArchived,
			"next_challenge_id": nil},
		SkipTouch: true, At: now,
	}); err != nil {
		return Result{}, err
	}
	return Result{Previous: agent.AssignedChallengeID, CompetitionID: &t.CompetitionID, Changed: true}, nil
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
