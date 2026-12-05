// Package agent implements agent identities, agent tokens (generated with
// auth.NewAgentToken; authenticated by hash, with an encrypted copy for
// AGENTS.md), the per-agent bundle (AGENTS.md
// and centrum.env, agent/agentsmd) and assignments. Every endpoint is
// web-only (agent tokens get 403 agent-forbidden from the route group), so an
// agent can never manage identities or see other agents' credentials; the
// `centrum` helper script is public (GET /cli/centrum).
//
// Permissions: any team member may list, read and create agents (created
// agents are owned by the caller) and assign them to challenges
// (PUT/DELETE /agents/{agentId}/assignment; package assignment). Updating,
// archiving, listing and revoking tokens need the agent's owner or a team
// admin/owner. Issuing a token and the AGENTS.md download return the agent's
// credentials, so they are for the agent's owner only.
//
// A supervisor (kind supervisor; package supervisor creates it) is an agent
// too: its AGENTS.md is the supervisor manual, without the owner's default
// prompt, and it is never assigned. The exported helpers (Get, IssueToken,
// StoredToken, RenderAgentsMd, Archive) are shared with package supervisor.
package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/agent/agentsmd"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/assignment"
	"github.com/yorukot/centrum/backend/internal/auth"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/participation"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Field limits (see CreateAgentRequest in openapi.yaml).
const (
	maxNameLength        = 100
	maxHarnessLength     = 100
	maxDescriptionLength = 2000
	maxTokenNameLength   = 100
)

// NameConstraint is the unique index on the names of a team's active agents
// (409 name-taken).
const NameConstraint = "agents_team_name_key"

// ErrArchived: the agent is archived (IssueToken).
var ErrArchived = errors.New("agent: archived")

// Register mounts the agent endpoints (all web-only).
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Human.Get("/agents", h.list)
	rt.Human.Post("/agents", h.create)
	rt.Human.Get("/agents/{agentId}", h.get)
	rt.Human.Patch("/agents/{agentId}", h.update)
	rt.Human.Get("/agents/{agentId}/tokens", h.listTokens)
	rt.Human.Post("/agents/{agentId}/tokens", h.createToken)
	rt.Human.Delete("/agents/{agentId}/tokens/{tokenId}", h.revokeToken)
	rt.Human.Get("/agents/{agentId}/agents-md", h.agentsMd)
	rt.Human.Put("/agents/{agentId}/assignment", h.assign)
	rt.Human.Delete("/agents/{agentId}/assignment", h.unassign)
	rt.Public.Get("/cli/centrum", cliScript) // getCentrumCli
}

// cliScript serves the `centrum` helper (static, no secrets) so the web UI
// can bundle it with AGENTS.md and centrum.env.
func cliScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+agentsmd.ScriptFilename+`"`)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, agentsmd.Script)
}

type handler struct {
	d *app.Deps
}

var errOwnerNotMember = errors.New("agent: owner left the team")

// --- wire conversion ------------------------------------------------------------

// Detail is what api.Agent needs besides the agents row: the other columns
// of AgentGetDetail and AgentList.
type Detail struct {
	OwnerName                                  string
	Participations, Tokens                     int64
	ChallengeName, CompetitionName, AssignedBy *string
	CompetitionID                              *uuid.UUID
	FleetWorkers                               int64
	FleetLastReport                            *time.Time
}

func detailOf(row store.AgentGetDetailRow) Detail {
	return Detail{
		OwnerName: row.OwnerDisplayName, Participations: row.CurrentParticipationCount, Tokens: row.ActiveTokenCount,
		ChallengeName: row.AssignedChallengeName, CompetitionName: row.AssignedCompetitionName,
		AssignedBy: row.AssignedByDisplayName, CompetitionID: row.AssignedCompetitionID,
		FleetWorkers: row.FleetWorkerCount, FleetLastReport: row.FleetLastReportAt,
	}
}

// ToAPI converts an agent to its wire form.
func ToAPI(d *app.Deps, a store.Agent, x Detail) api.Agent {
	var assigned *api.AgentAssignment
	if a.AssignedChallengeID != nil && a.AssignedAt != nil && x.CompetitionID != nil {
		assigned = &api.AgentAssignment{
			ChallengeID: *a.AssignedChallengeID, ChallengeName: deref(x.ChallengeName),
			CompetitionID: *x.CompetitionID, CompetitionName: deref(x.CompetitionName), AssignedAt: *a.AssignedAt,
		}
		if a.AssignedByUserID != nil {
			assigned.AssignedBy = &api.UserRef{ID: *a.AssignedByUserID, DisplayName: deref(x.AssignedBy)}
		}
	}
	return api.Agent{
		Assignment: assigned,
		ID:         a.ID, TeamID: a.TeamID, Name: a.Name, Harness: a.Harness, Model: a.Model, Description: a.Description,
		Owner:                     api.UserRef{ID: a.OwnerUserID, DisplayName: x.OwnerName},
		LastSeenAt:                a.LastSeenAt,
		Freshness:                 domain.ComputeFreshness(a.LastSeenAt, d.Now(), d.Config.StaleAfter),
		CurrentParticipationCount: x.Participations,
		ActiveTokenCount:          x.Tokens,
		CreatedAt:                 a.CreatedAt, UpdatedAt: a.UpdatedAt, ArchivedAt: a.ArchivedAt,
		Kind:         domain.AgentKind(a.Kind),
		SupervisorID: a.SupervisorID,
		Health:       api.HealthOf(a.HealthState, a.HealthNote, a.HealthAt),
		Fleet:        api.FleetOf(a.Kind, x.FleetWorkers, x.FleetLastReport),
	}
}

// Get loads an agent in its wire form.
func Get(ctx context.Context, d *app.Deps, id uuid.UUID) (api.Agent, error) {
	row, err := d.Queries.AgentGetDetail(ctx, id)
	if err != nil {
		return api.Agent{}, err
	}
	return ToAPI(d, row.Agent, detailOf(row)), nil
}

// PublishUpdated publishes agent.updated with the agent as it is now (after
// the commit). A failed read is logged: the change itself is committed.
func PublishUpdated(ctx context.Context, d *app.Deps, id uuid.UUID) {
	a, err := Get(ctx, d, id)
	if err != nil {
		d.Logger.Warn("agent.updated: cannot load the agent", "agent_id", id, "err", err)
		return
	}
	d.Broker.Publish(realtime.AgentUpdated(a.TeamID, a))
}

func (h *handler) writeAgent(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) {
	a, err := Get(r.Context(), h.d, id)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, status, a)
}

// canManage: the agent's owner or a team admin/owner (403 otherwise).
func (h *handler) canManage(w http.ResponseWriter, r *http.Request, a store.Agent, action string) bool {
	p := httpapi.MustPrincipal(r)
	if p.UserID == a.OwnerUserID || p.HasRole(a.TeamID, domain.RoleAdmin) {
		return true
	}
	httpapi.Forbidden(w, r, "Only the agent's owner or a team admin can "+action+".")
	return false
}

// isOwner allows the agent's owner only (403 for everyone else, team admins
// included): tokens and AGENTS.md carry the agent's credentials.
func (h *handler) isOwner(w http.ResponseWriter, r *http.Request, a store.Agent, action string) bool {
	if httpapi.MustPrincipal(r).UserID == a.OwnerUserID {
		return true
	}
	httpapi.Forbidden(w, r, "Only the agent's owner can "+action+".")
	return false
}

// optionalText trims s; empty becomes nil.
func optionalText(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

// --- agents -----------------------------------------------------------------------

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.d.Authz.ListingTeam(w, r)
	if !ok {
		return
	}
	owner, ok := httpapi.QueryUUID(w, r, "owner_user_id")
	if !ok {
		return
	}
	supervisor, ok := httpapi.QueryUUID(w, r, "supervisor_id")
	if !ok {
		return
	}
	includeArchived, ok := httpapi.QueryBool(w, r, "include_archived", false)
	if !ok {
		return
	}
	rows, err := h.d.Queries.AgentList(r.Context(), store.AgentListParams{
		TeamID: teamID, OwnerUserID: owner, SupervisorID: supervisor, IncludeArchived: includeArchived,
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items := make([]api.Agent, 0, len(rows))
	for _, row := range rows {
		items = append(items, ToAPI(h.d, row.Agent, Detail{
			OwnerName: row.OwnerDisplayName, Participations: row.CurrentParticipationCount, Tokens: row.ActiveTokenCount,
			ChallengeName: row.AssignedChallengeName, CompetitionName: row.AssignedCompetitionName,
			AssignedBy: row.AssignedByDisplayName, CompetitionID: row.AssignedCompetitionID,
			FleetWorkers: row.FleetWorkerCount, FleetLastReport: row.FleetLastReportAt,
		}))
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, nil))
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	var req api.CreateAgentRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	httpapi.DefaultTeamID(r, &req.TeamID) // optional: the workspace
	if req.TeamID == uuid.Nil {
		httpapi.InvalidField(w, r, "team_id", "is required")
		return
	}
	if !h.d.Authz.Team(w, r, req.TeamID) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	harness, model := optionalText(req.Harness), optionalText(req.Model)
	description := ""
	if req.Description != nil {
		description = strings.TrimSpace(*req.Description)
	}
	var v httpapi.Validator
	v.Length("name", req.Name, 1, maxNameLength)
	if harness != nil {
		v.Length("harness", *harness, 0, maxHarnessLength)
	}
	if model != nil {
		v.Length("model", *model, 0, maxHarnessLength)
	}
	v.Length("description", description, 0, maxDescriptionLength)
	if v.Failed(w, r) {
		return
	}
	id, err := uuid.NewV7()
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	insert := func(ctx context.Context, q *store.Queries) error {
		_, err := q.AgentCreate(ctx, store.AgentCreateParams{
			ID: id, TeamID: req.TeamID, OwnerUserID: p.UserID, Name: req.Name, Harness: harness, Model: model,
			Description: description, Kind: string(domain.AgentWorker), Now: h.d.Now(),
		})
		return err
	}
	var res assignment.Result
	if req.AssignChallengeID == nil {
		err = insert(r.Context(), h.d.Queries)
	} else {
		// The agent and its assignment are created atomically.
		res, err = assignment.Set(r.Context(), h.d, assignment.Change{
			AgentID: id, TeamID: req.TeamID, ChallengeID: req.AssignChallengeID, ByUserID: p.UserID, Before: insert,
		})
	}
	switch {
	case err == nil:
	case db.IsUniqueViolation(err, NameConstraint):
		httpapi.Conflict(w, r, httpapi.ProblemNameTaken, "An active agent of this team already uses this name.")
		return
	case errors.Is(err, assignment.ErrUnknownChallenge):
		httpapi.InvalidField(w, r, "assign_challenge_id", "is not a challenge of this team")
		return
	default:
		httpapi.Internal(w, r, err)
		return
	}
	assignment.Publish(h.d, req.TeamID, id, res)
	h.writeAgent(w, r, http.StatusCreated, id)
}

// assign implements PUT /agents/{agentId}/assignment (any team member).
func (h *handler) assign(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	a, ok := h.d.Authz.Agent(w, r)
	if !ok {
		return
	}
	var req api.AssignAgentRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	if req.ChallengeID == uuid.Nil {
		httpapi.InvalidField(w, r, "challenge_id", "is required")
		return
	}
	h.setAssignment(w, r, a, &req.ChallengeID, p.UserID)
}

// unassign implements DELETE /agents/{agentId}/assignment (any team member;
// idempotent).
func (h *handler) unassign(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	a, ok := h.d.Authz.Agent(w, r)
	if !ok {
		return
	}
	h.setAssignment(w, r, a, nil, p.UserID)
}

func (h *handler) setAssignment(w http.ResponseWriter, r *http.Request, a store.Agent, challengeID *uuid.UUID, by uuid.UUID) {
	res, err := assignment.Set(r.Context(), h.d, assignment.Change{
		AgentID: a.ID, TeamID: a.TeamID, ChallengeID: challengeID, ByUserID: by,
	})
	switch {
	case err == nil:
	case errors.Is(err, assignment.ErrUnknownChallenge):
		httpapi.InvalidField(w, r, "challenge_id", "is not a challenge of this team")
		return
	case errors.Is(err, assignment.ErrArchived):
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The agent is archived; restore it before assigning it.")
		return
	case errors.Is(err, assignment.ErrSupervisor):
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The agent is a supervisor; supervisors are never assigned.")
		return
	default:
		httpapi.Internal(w, r, err)
		return
	}
	assignment.Publish(h.d, a.TeamID, a.ID, res)
	if challengeID == nil {
		httpapi.NoContent(w)
		return
	}
	h.writeAgent(w, r, http.StatusOK, a.ID)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	a, ok := h.d.Authz.Agent(w, r)
	if !ok {
		return
	}
	h.writeAgent(w, r, http.StatusOK, a.ID)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, ok := h.d.Authz.Agent(w, r)
	if !ok || !h.canManage(w, r, a, "change this agent") {
		return
	}
	var req api.UpdateAgentRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	if req.Name == nil && !req.Harness.Set && !req.Model.Set && req.Description == nil && req.Archived == nil {
		v.Add("name", "at least one field is required")
	}
	if req.Name != nil {
		*req.Name = strings.TrimSpace(*req.Name)
		v.Length("name", *req.Name, 1, maxNameLength)
	}
	harness, model := optionalText(req.Harness.Ptr()), optionalText(req.Model.Ptr())
	if harness != nil {
		v.Length("harness", *harness, 0, maxHarnessLength)
	}
	if model != nil {
		v.Length("model", *model, 0, maxHarnessLength)
	}
	if req.Description != nil {
		*req.Description = strings.TrimSpace(*req.Description)
		v.Length("description", *req.Description, 0, maxDescriptionLength)
	}
	if v.Failed(w, r) {
		return
	}
	var left []uuid.UUID
	var cleared assignment.Result
	p := httpapi.MustPrincipal(r)
	err := h.d.InTx(ctx, func(q *store.Queries) error {
		cleared = assignment.Result{}
		cur, err := q.AgentLock(ctx, a.ID)
		if err != nil {
			return err
		}
		now := h.d.Now()
		if err := q.AgentUpdate(ctx, store.AgentUpdateParams{
			ID: a.ID, Name: req.Name, SetHarness: req.Harness.Set, Harness: harness,
			SetModel: req.Model.Set, Model: model, Description: req.Description, Now: now,
		}); err != nil {
			return err
		}
		if req.Archived == nil {
			return nil
		}
		switch {
		case *req.Archived && cur.ArchivedAt == nil:
			left, cleared, err = Archive(ctx, h.d, q, cur, activity.Human(p.UserID), now)
			return err
		case !*req.Archived && cur.ArchivedAt != nil:
			// Restore (tokens stay revoked). The owner must still be a member.
			member, err := q.AgentOwnerIsMember(ctx, a.ID)
			if err != nil {
				return err
			}
			if !member {
				return errOwnerNotMember
			}
			return q.AgentSetArchived(ctx, store.AgentSetArchivedParams{ID: a.ID, ArchivedAt: nil, Now: now})
		}
		return nil
	})
	switch {
	case err == nil:
	case db.IsUniqueViolation(err, NameConstraint):
		httpapi.Conflict(w, r, httpapi.ProblemNameTaken, "An active agent of this team already uses this name.")
		return
	case errors.Is(err, errOwnerNotMember):
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The agent's owner is no longer a member of the team; it cannot be restored.")
		return
	default:
		httpapi.Internal(w, r, err)
		return
	}
	for _, id := range left {
		participation.Publish(ctx, h.d, id)
	}
	assignment.Publish(h.d, a.TeamID, a.ID, cleared)
	PublishUpdated(ctx, h.d, a.ID)
	h.writeAgent(w, r, http.StatusOK, a.ID)
}

// Archive archives cur (locked FOR UPDATE by the caller, inside its
// transaction; not archived yet) for actor: clears its assignment, revokes
// every token and ends its current participations. The caller publishes
// participation.Publish for each left participation, assignment.Publish for
// cleared, and PublishUpdated, after the commit.
func Archive(ctx context.Context, d *app.Deps, q *store.Queries, cur store.Agent, actor activity.Actor, now time.Time) (left []uuid.UUID, cleared assignment.Result, err error) {
	if cleared, err = assignment.ClearForArchive(ctx, d, q, cur, actor, now); err != nil {
		return nil, cleared, err
	}
	if err := q.AgentSetArchived(ctx, store.AgentSetArchivedParams{ID: cur.ID, ArchivedAt: &now, Now: now}); err != nil {
		return nil, cleared, err
	}
	if err := q.AgentRevokeAllTokens(ctx, store.AgentRevokeAllTokensParams{AgentID: cur.ID, Now: now}); err != nil {
		return nil, cleared, err
	}
	left, err = q.AgentLeaveAllParticipations(ctx, store.AgentLeaveAllParticipationsParams{AgentID: &cur.ID, Now: now})
	return left, cleared, err
}

// --- tokens -------------------------------------------------------------------------

func tokenToAPI(row store.AgentTokenListRow) api.AgentToken {
	t := api.AgentToken{
		ID: row.ID, AgentID: row.AgentID, Name: row.Name, TokenPrefix: row.TokenPrefix, CreatedAt: row.CreatedAt,
		ExpiresAt: row.ExpiresAt, LastUsedAt: row.LastUsedAt, RevokedAt: row.RevokedAt,
	}
	if row.CreatedByUserID != nil {
		t.CreatedBy = &api.UserRef{ID: *row.CreatedByUserID, DisplayName: deref(row.CreatedByDisplayName)}
	}
	return t
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (h *handler) listTokens(w http.ResponseWriter, r *http.Request) {
	a, ok := h.d.Authz.Agent(w, r)
	if !ok || !h.canManage(w, r, a, "see this agent's tokens") {
		return
	}
	rows, err := h.d.Queries.AgentTokenList(r.Context(), a.ID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items := make([]api.AgentToken, 0, len(rows))
	for _, row := range rows {
		items = append(items, tokenToAPI(row))
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, nil))
}

func (h *handler) createToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	a, ok := h.d.Authz.Agent(w, r)
	if !ok || !h.isOwner(w, r, a, "issue tokens for this agent") {
		return
	}
	var req api.CreateAgentTokenRequest
	if !httpapi.DecodeOptionalJSON(w, r, &req) {
		return
	}
	name := ""
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
	}
	var v httpapi.Validator
	v.Length("name", name, 0, maxTokenNameLength)
	if req.ExpiresInDays != nil {
		v.Check(*req.ExpiresInDays >= 1 && *req.ExpiresInDays <= 365, "expires_in_days", "must be between 1 and 365")
	}
	if v.Failed(w, r) {
		return
	}
	now := h.d.Now()
	var expires *time.Time
	if req.ExpiresInDays != nil {
		t := now.Add(time.Duration(*req.ExpiresInDays) * 24 * time.Hour)
		expires = &t
	}
	var row store.AgentToken
	var secret string
	err := h.d.InTx(ctx, func(q *store.Queries) error {
		cur, err := q.AgentLock(ctx, a.ID) // serialises with archiving
		if err != nil {
			return err
		}
		row, secret, err = IssueToken(ctx, h.d, q, cur, name, &p.UserID, expires)
		return err
	})
	if errors.Is(err, ErrArchived) {
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The agent is archived; restore it before issuing tokens.")
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	// AGENTS.md is self-contained: its Setup section writes centrum.env (the
	// same lines as env_file) and downloads the helper.
	creds := Env(h.d, a, secret)
	md, prompt, err := RenderAgentsMd(ctx, h.d, a.ID, agentsmd.NewSetup(creds), false)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	created := api.AgentToken{
		ID: row.ID, AgentID: row.AgentID, Name: row.Name, TokenPrefix: row.TokenPrefix,
		CreatedBy: &api.UserRef{ID: p.UserID, DisplayName: p.DisplayName}, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt,
	}
	httpapi.WriteJSON(w, http.StatusCreated, api.AgentTokenCreated{
		Token: created, Secret: secret, AgentsMd: md, EnvFile: agentsmd.EnvFile(creds), DefaultPrompt: prompt,
	})
}

func (h *handler) revokeToken(w http.ResponseWriter, r *http.Request) {
	a, ok := h.d.Authz.Agent(w, r)
	if !ok || !h.canManage(w, r, a, "revoke this agent's tokens") {
		return
	}
	tokenID, ok := httpapi.PathUUID(w, r, "tokenId")
	if !ok {
		return
	}
	n, err := h.d.Queries.AgentTokenRevoke(r.Context(), store.AgentTokenRevokeParams{ID: tokenID, AgentID: a.ID, Now: h.d.Now()})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if n == 0 {
		httpapi.NotFound(w, r)
		return
	}
	httpapi.NoContent(w)
}

// --- AGENTS.md ------------------------------------------------------------------------

// agentsMd renders AGENTS.md with the agent's newest active token when its
// encrypted copy is stored and opens; otherwise (tokens from before the copy
// was kept, none active, or a changed CENTRUM_SECRET_KEY) without
// credentials, and the Setup section asks for a new token.
func (h *handler) agentsMd(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, ok := h.d.Authz.Agent(w, r)
	if !ok || !h.isOwner(w, r, a, "download this agent's AGENTS.md") {
		return
	}
	var setup *agentsmd.Setup
	var envFile *string
	token, ok, err := StoredToken(ctx, h.d, a.ID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if ok {
		creds := Env(h.d, a, token)
		setup = agentsmd.NewSetup(creds)
		f := agentsmd.EnvFile(creds)
		envFile = &f
	}
	md, prompt, err := RenderAgentsMd(ctx, h.d, a.ID, setup, false)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, api.AgentsMd{
		Filename: agentsmd.Filename, Content: md, IncludesCredentials: setup != nil, EnvFile: envFile, DefaultPrompt: prompt,
	})
}

// IssueToken creates a token for cur (locked FOR UPDATE by the caller,
// inside its transaction), stored with its encrypted copy so AGENTS.md can
// be rendered with it later; by is its creator (nil: created by the agent's
// supervisor). Returns the row and the plaintext. ErrArchived for an
// archived agent.
func IssueToken(ctx context.Context, d *app.Deps, q *store.Queries, cur store.Agent, name string, by *uuid.UUID,
	expires *time.Time) (store.AgentToken, string, error) {
	if cur.ArchivedAt != nil {
		return store.AgentToken{}, "", ErrArchived
	}
	tok, err := auth.NewAgentToken()
	if err != nil {
		return store.AgentToken{}, "", err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return store.AgentToken{}, "", err
	}
	// The plaintext is also kept encrypted, so GET agents-md can include it.
	sealed, err := d.Secrets.Seal([]byte(tok.Plaintext), tokenSecretAD(id))
	if err != nil {
		return store.AgentToken{}, "", err
	}
	row, err := q.AgentTokenCreate(ctx, store.AgentTokenCreateParams{
		ID: id, AgentID: cur.ID, Name: name, TokenHash: tok.Hash, TokenPrefix: tok.Prefix,
		CreatedByUserID: by, Now: d.Now(), ExpiresAt: expires, EncryptedSecret: sealed,
	})
	return row, tok.Plaintext, err
}

// StoredToken returns the plaintext of the agent's newest token that is
// neither revoked nor expired, from its encrypted copy; ok is false when
// there is none, or it has no copy (tokens from before the copy was kept)
// or the copy does not open (a changed CENTRUM_SECRET_KEY).
func StoredToken(ctx context.Context, d *app.Deps, agentID uuid.UUID) (token string, ok bool, err error) {
	stored, err := d.Queries.AgentTokenActiveSecret(ctx, store.AgentTokenActiveSecretParams{AgentID: agentID, Now: d.Now()})
	if db.IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	plain, err := d.Secrets.Open(stored.EncryptedSecret, tokenSecretAD(stored.ID))
	if err != nil {
		d.Logger.Warn("agents-md: the stored token cannot be decrypted (CENTRUM_SECRET_KEY changed?); rendering without credentials",
			"agent_id", agentID, "token_id", stored.ID)
		return "", false, nil
	}
	return string(plain), true, nil
}

// Env are the centrum.env values for agent a with token.
func Env(d *app.Deps, a store.Agent, token string) agentsmd.Env {
	return agentsmd.Env{URL: d.Config.PublicURL + "/api/v1", Token: token, AgentName: a.Name, AgentID: a.ID.String()}
}

// tokenSecretAD binds an agent token's encrypted copy to its row.
func tokenSecretAD(tokenID uuid.UUID) []byte {
	return append([]byte("agent-token:"), tokenID[:]...)
}

// RenderAgentsMd personalises AGENTS.md for the agent: the supervisor manual
// for a supervisor, else the worker manual (its supervised variant when
// supervised is set). setup carries the token for the Setup section (nil: a
// render without credentials; must be nil when supervised). A worker's
// owner's default prompt, if any, is appended and returned for the
// response's default_prompt; a supervisor's never is (the prompt is written
// for solving, which a supervisor never does).
func RenderAgentsMd(ctx context.Context, d *app.Deps, agentID uuid.UUID, setup *agentsmd.Setup, supervised bool) (string, *api.DefaultPromptRef, error) {
	row, err := d.Queries.AgentGetDetail(ctx, agentID)
	if err != nil {
		return "", nil, err
	}
	data := agentsmd.Data{
		BaseURL:    d.Config.PublicURL + "/api/v1",
		AgentID:    row.Agent.ID.String(),
		AgentName:  row.Agent.Name,
		TeamName:   row.TeamName,
		OwnerName:  row.OwnerDisplayName,
		StaleAfter: d.Config.StaleAfter,
		Setup:      setup,
		Supervised: supervised,
	}
	if domain.AgentKind(row.Agent.Kind) == domain.AgentSupervisor {
		md, err := agentsmd.RenderSupervisor(data)
		return md, nil, err
	}
	if row.Agent.AssignedChallengeID != nil && row.AssignedCompetitionID != nil {
		data.Assignment = &agentsmd.Assignment{
			ChallengeID: row.Agent.AssignedChallengeID.String(), ChallengeName: deref(row.AssignedChallengeName),
			CompetitionName: deref(row.AssignedCompetitionName),
		}
	}
	var ref *api.DefaultPromptRef
	prompt, err := d.Queries.PromptUserDefault(ctx, store.PromptUserDefaultParams{
		UserID: row.Agent.OwnerUserID, TeamID: row.Agent.TeamID,
	})
	switch {
	case err == nil:
		data.Instructions = &prompt.Content
		ref = &api.DefaultPromptRef{ID: prompt.ID, Title: prompt.Title}
	case !db.IsNoRows(err):
		return "", nil, err
	}
	md, err := agentsmd.Render(data)
	return md, ref, err
}
