package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
)

// PresenceObserver records observed (not meaningful) agent presence on a
// challenge. Implemented by activity.Recorder.
type PresenceObserver interface {
	ObserveAgent(ctx context.Context, agentID, challengeID uuid.UUID)
}

// Authorizer loads team-scoped resources and enforces team membership. Every
// loader writes the problem response itself and returns ok=false on failure;
// resources of other teams answer 404 (never 403).
type Authorizer struct {
	q        *store.Queries
	presence PresenceObserver
}

// NewAuthorizer returns an Authorizer reading through q. presence may be nil.
func NewAuthorizer(q *store.Queries, presence PresenceObserver) *Authorizer {
	return &Authorizer{q: q, presence: presence}
}

// ChallengeScope is a challenge with its workspace and competition (and
// therefore team).
//
// Challenge is the addressed challenge: use it for per-challenge data
// (provider facts, status, provider attachments, uploaded artifacts).
// Workspace is its workspace primary (the challenge itself unless it was
// merged into another one): collaboration state (messages, participations,
// inbox cursors, receipts, last_* timestamps) lives there, so collaboration
// endpoints read and write WorkspaceID(). Writes must lock the workspace
// first (package workspace), which also re-resolves it under the lock.
type ChallengeScope struct {
	Challenge   store.Challenge
	Workspace   store.Challenge
	Competition store.Competition
}

// TeamID is the team owning the challenge.
func (s ChallengeScope) TeamID() uuid.UUID { return s.Competition.TeamID }

// WorkspaceID is the ID of the workspace primary (COALESCE(merged_into_id, id)).
func (s ChallengeScope) WorkspaceID() uuid.UUID { return s.Workspace.ID }

// Merged reports whether the addressed challenge is merged into another one.
func (s ChallengeScope) Merged() bool { return s.Challenge.MergedIntoID != nil }

// Team checks that the principal belongs to teamID (404 otherwise).
func (a *Authorizer) Team(w http.ResponseWriter, r *http.Request, teamID uuid.UUID) bool {
	if !MustPrincipal(r).InTeam(teamID) {
		NotFound(w, r)
		return false
	}
	return true
}

// TeamRole checks that the principal is a human member of teamID with at
// least min (404 when not a member, 403 when the role is too low).
func (a *Authorizer) TeamRole(w http.ResponseWriter, r *http.Request, teamID uuid.UUID, min domain.TeamRole) bool {
	p := MustPrincipal(r)
	role, ok := p.Role(teamID)
	if !ok {
		NotFound(w, r)
		return false
	}
	if !role.AtLeast(min) {
		Forbidden(w, r, fmt.Sprintf("This action requires the %s role.", min))
		return false
	}
	return true
}

// ListingTeam resolves the optional team_id query parameter of listing
// endpoints. Absent, it is the principal's workspace (Principal.Workspace:
// the agent's team, the human's oldest team); a human without a team gets 422.
// A team_id the principal cannot access answers 404.
func (a *Authorizer) ListingTeam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	p := MustPrincipal(r)
	teamID, ok := QueryUUID(w, r, "team_id")
	if !ok {
		return uuid.Nil, false
	}
	if teamID != nil {
		if !p.InTeam(*teamID) {
			NotFound(w, r)
			return uuid.Nil, false
		}
		return *teamID, true
	}
	if ws := p.Workspace(); ws != uuid.Nil {
		return ws, true
	}
	InvalidField(w, r, "team_id", "you do not belong to a workspace yet")
	return uuid.Nil, false
}

// DefaultTeamID sets *teamID to the principal's workspace when it is
// uuid.Nil: request bodies may omit team_id (single workspace).
func DefaultTeamID(r *http.Request, teamID *uuid.UUID) {
	if *teamID == uuid.Nil {
		*teamID = MustPrincipal(r).Workspace()
	}
}

// Competition loads the {competitionId} path parameter.
func (a *Authorizer) Competition(w http.ResponseWriter, r *http.Request) (store.Competition, bool) {
	id, ok := PathUUID(w, r, "competitionId")
	if !ok {
		return store.Competition{}, false
	}
	return a.CompetitionByID(w, r, id)
}

// CompetitionByID loads a competition of the principal's teams.
func (a *Authorizer) CompetitionByID(w http.ResponseWriter, r *http.Request, id uuid.UUID) (store.Competition, bool) {
	c, err := a.q.AuthzGetCompetition(r.Context(), id)
	if err != nil {
		a.loadFailed(w, r, err, "competition")
		return store.Competition{}, false
	}
	if !a.Team(w, r, c.TeamID) {
		return store.Competition{}, false
	}
	return c, true
}

// Challenge loads the {challengeId} path parameter with its workspace primary
// and competition. For agent principals it also records observed presence on
// the workspace's participation (throttled), so every challenge-scoped agent
// request counts as "seen" automatically.
func (a *Authorizer) Challenge(w http.ResponseWriter, r *http.Request) (ChallengeScope, bool) {
	id, ok := PathUUID(w, r, "challengeId")
	if !ok {
		return ChallengeScope{}, false
	}
	return a.ChallengeByID(w, r, id)
}

// ChallengeByID is Challenge for an explicit ID (e.g. from an attachment row).
func (a *Authorizer) ChallengeByID(w http.ResponseWriter, r *http.Request, id uuid.UUID) (ChallengeScope, bool) {
	scope, err := LoadChallengeScope(r.Context(), a.q, id)
	if err != nil {
		a.loadFailed(w, r, err, "challenge")
		return ChallengeScope{}, false
	}
	if !a.Team(w, r, scope.Competition.TeamID) {
		return ChallengeScope{}, false
	}
	if p := MustPrincipal(r); p.IsAgent() && a.presence != nil {
		a.presence.ObserveAgent(r.Context(), p.AgentID, scope.WorkspaceID())
	}
	return scope, true
}

// LoadChallengeScope loads a challenge, its workspace primary and its
// competition without any authorization (callers have authorized the
// challenge already, e.g. when re-resolving a workspace after a concurrent
// merge). pgx.ErrNoRows when the challenge does not exist.
func LoadChallengeScope(ctx context.Context, q *store.Queries, id uuid.UUID) (ChallengeScope, error) {
	row, err := q.AuthzGetChallenge(ctx, id)
	if err != nil {
		return ChallengeScope{}, err
	}
	scope := ChallengeScope{Challenge: row.Challenge, Workspace: row.Challenge, Competition: row.Competition}
	if row.Challenge.MergedIntoID != nil {
		if scope.Workspace, err = q.WorkspaceGet(ctx, *row.Challenge.MergedIntoID); err != nil {
			return ChallengeScope{}, fmt.Errorf("load workspace: %w", err)
		}
	}
	return scope, nil
}

// Agent loads the {agentId} path parameter (an agent of the principal's teams).
func (a *Authorizer) Agent(w http.ResponseWriter, r *http.Request) (store.Agent, bool) {
	id, ok := PathUUID(w, r, "agentId")
	if !ok {
		return store.Agent{}, false
	}
	return a.AgentByID(w, r, id)
}

// AgentByID loads an agent of the principal's teams.
func (a *Authorizer) AgentByID(w http.ResponseWriter, r *http.Request, id uuid.UUID) (store.Agent, bool) {
	ag, err := a.q.AuthzGetAgent(r.Context(), id)
	if err != nil {
		a.loadFailed(w, r, err, "agent")
		return store.Agent{}, false
	}
	if !a.Team(w, r, ag.TeamID) {
		return store.Agent{}, false
	}
	return ag, true
}

func (a *Authorizer) loadFailed(w http.ResponseWriter, r *http.Request, err error, what string) {
	if errors.Is(err, pgx.ErrNoRows) {
		NotFound(w, r)
		return
	}
	Internal(w, r, fmt.Errorf("load %s: %w", what, err))
}
