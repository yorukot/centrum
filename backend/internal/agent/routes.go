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
package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/agent/agentsmd"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/assignment"
	"github.com/yorukot/centrum/backend/internal/auth"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/participation"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Field limits (see CreateAgentRequest in openapi.yaml).
const (
	maxNameLength        = 100
	maxHarnessLength     = 100
	maxDescriptionLength = 2000
	maxTokenNameLength   = 100
	nameConstraint       = "agents_team_name_key"
)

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

var (
	errArchived       = errors.New("agent: archived")
	errOwnerNotMember = errors.New("agent: owner left the team")
)

// --- wire conversion ------------------------------------------------------------

// assignmentRef holds the assigned_* columns of AgentGetDetail / AgentList.
type assignmentRef struct {
	challengeName, competitionName, assignedBy *string
	competitionID                              *uuid.UUID
}

func (h *handler) toAPI(a store.Agent, ownerName string, participations, tokens int64, as assignmentRef) api.Agent {
	var assigned *api.AgentAssignment
	if a.AssignedChallengeID != nil && a.AssignedAt != nil && as.competitionID != nil {
		assigned = &api.AgentAssignment{
			ChallengeID: *a.AssignedChallengeID, ChallengeName: deref(as.challengeName),
			CompetitionID: *as.competitionID, CompetitionName: deref(as.competitionName), AssignedAt: *a.AssignedAt,
		}
		if a.AssignedByUserID != nil {
			assigned.AssignedBy = &api.UserRef{ID: *a.AssignedByUserID, DisplayName: deref(as.assignedBy)}
		}
	}
	return api.Agent{
		Assignment: assigned,
		ID:         a.ID, TeamID: a.TeamID, Name: a.Name, Harness: a.Harness, Model: a.Model, Description: a.Description,
		Owner:                     api.UserRef{ID: a.OwnerUserID, DisplayName: ownerName},
		LastSeenAt:                a.LastSeenAt,
		Freshness:                 domain.ComputeFreshness(a.LastSeenAt, h.d.Now(), h.d.Config.StaleAfter),
		CurrentParticipationCount: participations,
		ActiveTokenCount:          tokens,
		CreatedAt:                 a.CreatedAt, UpdatedAt: a.UpdatedAt, ArchivedAt: a.ArchivedAt,
	}
}

func (h *handler) writeAgent(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) {
	row, err := h.d.Queries.AgentGetDetail(r.Context(), id)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, status, h.toAPI(row.Agent, row.OwnerDisplayName, row.CurrentParticipationCount, row.ActiveTokenCount,
		assignmentRef{row.AssignedChallengeName, row.AssignedCompetitionName, row.AssignedByDisplayName, row.AssignedCompetitionID}))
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
	includeArchived, ok := httpapi.QueryBool(w, r, "include_archived", false)
	if !ok {
		return
	}
	rows, err := h.d.Queries.AgentList(r.Context(), store.AgentListParams{TeamID: teamID, OwnerUserID: owner, IncludeArchived: includeArchived})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items := make([]api.Agent, 0, len(rows))
	for _, row := range rows {
		items = append(items, h.toAPI(row.Agent, row.OwnerDisplayName, row.CurrentParticipationCount, row.ActiveTokenCount,
			assignmentRef{row.AssignedChallengeName, row.AssignedCompetitionName, row.AssignedByDisplayName, row.AssignedCompetitionID}))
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
			Description: description, Now: h.d.Now(),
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
	case db.IsUniqueViolation(err, nameConstraint):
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
			// Archive: clear the assignment, revoke every token and end
			// current participations.
			if cleared, err = assignment.ClearForArchive(ctx, h.d, q, cur, p.UserID, now); err != nil {
				return err
			}
			if err := q.AgentSetArchived(ctx, store.AgentSetArchivedParams{ID: a.ID, ArchivedAt: &now, Now: now}); err != nil {
				return err
			}
			if err := q.AgentRevokeAllTokens(ctx, store.AgentRevokeAllTokensParams{AgentID: a.ID, Now: now}); err != nil {
				return err
			}
			left, err = q.AgentLeaveAllParticipations(ctx, store.AgentLeaveAllParticipationsParams{AgentID: &a.ID, Now: now})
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
	case db.IsUniqueViolation(err, nameConstraint):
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
	h.writeAgent(w, r, http.StatusOK, a.ID)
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
	tok, err := auth.NewAgentToken()
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	id, err := uuid.NewV7()
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	var expires *time.Time
	if req.ExpiresInDays != nil {
		t := now.Add(time.Duration(*req.ExpiresInDays) * 24 * time.Hour)
		expires = &t
	}
	// The plaintext is also kept encrypted, so GET agents-md can include it.
	sealed, err := h.d.Secrets.Seal([]byte(tok.Plaintext), tokenSecretAD(id))
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	var row store.AgentToken
	err = h.d.InTx(ctx, func(q *store.Queries) error {
		cur, err := q.AgentLock(ctx, a.ID) // serialises with archiving
		if err != nil {
			return err
		}
		if cur.ArchivedAt != nil {
			return errArchived
		}
		row, err = q.AgentTokenCreate(ctx, store.AgentTokenCreateParams{
			ID: id, AgentID: a.ID, Name: name, TokenHash: tok.Hash, TokenPrefix: tok.Prefix,
			CreatedByUserID: &p.UserID, Now: now, ExpiresAt: expires, EncryptedSecret: sealed,
		})
		return err
	})
	if errors.Is(err, errArchived) {
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The agent is archived; restore it before issuing tokens.")
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	// AGENTS.md is self-contained: its Setup section writes centrum.env (the
	// same lines as env_file) and downloads the helper.
	creds := h.env(a, tok.Plaintext)
	md, prompt, err := h.render(ctx, a.ID, agentsmd.NewSetup(creds))
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	created := api.AgentToken{
		ID: row.ID, AgentID: row.AgentID, Name: row.Name, TokenPrefix: row.TokenPrefix,
		CreatedBy: &api.UserRef{ID: p.UserID, DisplayName: p.DisplayName}, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt,
	}
	httpapi.WriteJSON(w, http.StatusCreated, api.AgentTokenCreated{
		Token: created, Secret: tok.Plaintext, AgentsMd: md, EnvFile: agentsmd.EnvFile(creds), DefaultPrompt: prompt,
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
	stored, err := h.d.Queries.AgentTokenActiveSecret(ctx, store.AgentTokenActiveSecretParams{AgentID: a.ID, Now: h.d.Now()})
	switch {
	case err == nil:
		plain, err := h.d.Secrets.Open(stored.EncryptedSecret, tokenSecretAD(stored.ID))
		if err != nil {
			h.d.Logger.Warn("agents-md: the stored token cannot be decrypted (CENTRUM_SECRET_KEY changed?); rendering without credentials",
				"agent_id", a.ID, "token_id", stored.ID)
			break
		}
		creds := h.env(a, string(plain))
		setup = agentsmd.NewSetup(creds)
		f := agentsmd.EnvFile(creds)
		envFile = &f
	case !db.IsNoRows(err):
		httpapi.Internal(w, r, err)
		return
	}
	md, prompt, err := h.render(ctx, a.ID, setup)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, api.AgentsMd{
		Filename: agentsmd.Filename, Content: md, IncludesCredentials: setup != nil, EnvFile: envFile, DefaultPrompt: prompt,
	})
}

// env are the centrum.env values for agent a with token.
func (h *handler) env(a store.Agent, token string) agentsmd.Env {
	return agentsmd.Env{URL: h.d.Config.PublicURL + "/api/v1", Token: token, AgentName: a.Name, AgentID: a.ID.String()}
}

// tokenSecretAD binds an agent token's encrypted copy to its row.
func tokenSecretAD(tokenID uuid.UUID) []byte {
	return append([]byte("agent-token:"), tokenID[:]...)
}

// render personalises AGENTS.md for the agent. setup carries the token for
// the Setup section (nil: a render without credentials). The agent owner's
// default prompt, if any, is appended; it is returned for the response's
// default_prompt.
func (h *handler) render(ctx context.Context, agentID uuid.UUID, setup *agentsmd.Setup) (string, *api.DefaultPromptRef, error) {
	row, err := h.d.Queries.AgentGetDetail(ctx, agentID)
	if err != nil {
		return "", nil, err
	}
	data := agentsmd.Data{
		BaseURL:    h.d.Config.PublicURL + "/api/v1",
		AgentID:    row.Agent.ID.String(),
		AgentName:  row.Agent.Name,
		TeamName:   row.TeamName,
		OwnerName:  row.OwnerDisplayName,
		StaleAfter: h.d.Config.StaleAfter,
		Setup:      setup,
	}
	if row.Agent.AssignedChallengeID != nil && row.AssignedCompetitionID != nil {
		data.Assignment = &agentsmd.Assignment{
			ChallengeID: row.Agent.AssignedChallengeID.String(), ChallengeName: deref(row.AssignedChallengeName),
			CompetitionName: deref(row.AssignedCompetitionName),
		}
	}
	var ref *api.DefaultPromptRef
	prompt, err := h.d.Queries.PromptUserDefault(ctx, store.PromptUserDefaultParams{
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
