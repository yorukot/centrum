// Package team implements the workspace team, members, roles and invites
// (web only). An installation has one team, created by the first
// registration (internal/auth); there is no endpoint to create or list teams.
//
// It is the worked example of (docs/src/content/docs/server/add-an-endpoint.md,
// "Write the handler"): handlers decode into internal/api request types,
// authorize with d.Authz, run writes in d.InTx, and answer with internal/api
// wire types or httpapi problems.
package team

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Register mounts the team endpoints.
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Human.Get("/teams/{teamId}", h.get)
	rt.Human.Patch("/teams/{teamId}", h.update)
	rt.Human.Get("/teams/{teamId}/members", h.listMembers)
	rt.Human.Patch("/teams/{teamId}/members/{userId}", h.updateMember)
	rt.Human.Delete("/teams/{teamId}/members/{userId}", h.removeMember)
	rt.Human.Get("/teams/{teamId}/invites", h.listInvites)
	rt.Human.Post("/teams/{teamId}/invites", h.createInvite)
	rt.Human.Delete("/teams/{teamId}/invites/{inviteId}", h.revokeInvite)
	rt.Public.Get("/invites/{code}", h.getInvite)
	rt.Human.Post("/invites/{code}/accept", h.acceptInvite)
}

type handler struct {
	d *app.Deps
}

// teamParam parses {teamId} and checks membership (404 otherwise).
func (h *handler) teamParam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, ok := httpapi.PathUUID(w, r, "teamId")
	if !ok || !h.d.Authz.Team(w, r, id) {
		return uuid.Nil, false
	}
	return id, true
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.teamParam(w, r)
	if !ok {
		return
	}
	h.writeTeam(w, r, http.StatusOK, teamID, httpapi.MustPrincipal(r).UserID)
}

func (h *handler) writeTeam(w http.ResponseWriter, r *http.Request, status int, teamID, userID uuid.UUID) {
	t, err := h.d.Queries.TeamGetForUser(r.Context(), store.TeamGetForUserParams{TeamID: teamID, UserID: userID})
	if db.IsNoRows(err) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, status, api.Team{ID: t.ID, Name: t.Name, Role: domain.TeamRole(t.Role), MemberCount: t.MemberCount, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt})
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	teamID, ok := httpapi.PathUUID(w, r, "teamId")
	if !ok || !h.d.Authz.TeamRole(w, r, teamID, domain.RoleAdmin) {
		return
	}
	var req api.UpdateTeamRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	v.Check(req.Name != nil, "name", "at least one field is required")
	if req.Name != nil {
		*req.Name = strings.TrimSpace(*req.Name)
		v.Length("name", *req.Name, 1, 100)
	}
	if v.Failed(w, r) {
		return
	}
	if err := h.d.Queries.TeamUpdateName(r.Context(), store.TeamUpdateNameParams{ID: teamID, Name: *req.Name}); err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	h.writeTeam(w, r, http.StatusOK, teamID, httpapi.MustPrincipal(r).UserID)
}

func toAPIMember(m store.TeamGetMemberRow) api.Member {
	return api.Member{
		User:     api.User{ID: m.ID, Email: m.Email, DisplayName: m.DisplayName, CreatedAt: m.CreatedAt},
		Role:     domain.TeamRole(m.Role),
		JoinedAt: m.JoinedAt,
	}
}

func (h *handler) listMembers(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.teamParam(w, r)
	if !ok {
		return
	}
	rows, err := h.d.Queries.TeamListMembers(r.Context(), teamID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items := make([]api.Member, 0, len(rows))
	for _, m := range rows {
		items = append(items, toAPIMember(store.TeamGetMemberRow(m)))
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, nil))
}

// errLastOwner aborts a transaction that would leave the team without owners.
var errLastOwner = errors.New("last owner")

// membership state loaded under row locks.
type lockedMembers struct {
	roles  map[uuid.UUID]domain.TeamRole
	owners int
}

func lockMembers(r *http.Request, q *store.Queries, teamID uuid.UUID) (lockedMembers, error) {
	rows, err := q.TeamLockMembers(r.Context(), teamID)
	if err != nil {
		return lockedMembers{}, err
	}
	lm := lockedMembers{roles: make(map[uuid.UUID]domain.TeamRole, len(rows))}
	for _, row := range rows {
		role := domain.TeamRole(row.Role)
		lm.roles[row.UserID] = role
		if role == domain.RoleOwner {
			lm.owners++
		}
	}
	return lm, nil
}

func (h *handler) updateMember(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	teamID, ok := httpapi.PathUUID(w, r, "teamId")
	if !ok || !h.d.Authz.TeamRole(w, r, teamID, domain.RoleAdmin) {
		return
	}
	userID, ok := httpapi.PathUUID(w, r, "userId")
	if !ok {
		return
	}
	var req api.UpdateMemberRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	if !req.Role.Valid() {
		httpapi.InvalidField(w, r, "role", "must be owner, admin or member")
		return
	}
	actorRole, _ := p.Role(teamID)
	var notFound, forbidden bool
	err := h.d.InTx(r.Context(), func(q *store.Queries) error {
		lm, err := lockMembers(r, q, teamID)
		if err != nil {
			return err
		}
		current, ok := lm.roles[userID]
		if !ok {
			notFound = true
			return nil
		}
		if (current == domain.RoleOwner || req.Role == domain.RoleOwner) && actorRole != domain.RoleOwner {
			forbidden = true
			return nil
		}
		if current == domain.RoleOwner && req.Role != domain.RoleOwner && lm.owners <= 1 {
			return errLastOwner
		}
		return q.TeamUpdateMemberRole(r.Context(), store.TeamUpdateMemberRoleParams{TeamID: teamID, UserID: userID, Role: string(req.Role)})
	})
	switch {
	case errors.Is(err, errLastOwner):
		httpapi.Conflict(w, r, httpapi.ProblemLastOwner, "Promote another member to owner first.")
		return
	case err != nil:
		httpapi.Internal(w, r, err)
		return
	case notFound:
		httpapi.NotFound(w, r)
		return
	case forbidden:
		httpapi.Forbidden(w, r, "Only owners can grant or remove the owner role.")
		return
	}
	m, err := h.d.Queries.TeamGetMember(r.Context(), store.TeamGetMemberParams{TeamID: teamID, UserID: userID})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, toAPIMember(m))
}

func (h *handler) removeMember(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	teamID, ok := h.teamParam(w, r)
	if !ok {
		return
	}
	userID, ok := httpapi.PathUUID(w, r, "userId")
	if !ok {
		return
	}
	self := userID == p.UserID
	actorRole, _ := p.Role(teamID)
	if !self && !actorRole.AtLeast(domain.RoleAdmin) {
		httpapi.Forbidden(w, r, "This action requires the admin role.")
		return
	}
	var notFound, forbidden bool
	err := h.d.InTx(r.Context(), func(q *store.Queries) error {
		lm, err := lockMembers(r, q, teamID)
		if err != nil {
			return err
		}
		current, ok := lm.roles[userID]
		if !ok {
			notFound = true
			return nil
		}
		if !self && current == domain.RoleOwner && actorRole != domain.RoleOwner {
			forbidden = true
			return nil
		}
		if current == domain.RoleOwner && lm.owners <= 1 {
			return errLastOwner
		}
		ctx := r.Context()
		args := store.TeamLeaveMemberParticipationsParams{TeamID: teamID, UserID: &userID}
		if err := q.TeamLeaveMemberParticipations(ctx, args); err != nil {
			return err
		}
		if err := q.TeamRevokeMemberAgentTokens(ctx, store.TeamRevokeMemberAgentTokensParams{TeamID: teamID, UserID: userID}); err != nil {
			return err
		}
		if err := q.TeamArchiveMemberAgents(ctx, store.TeamArchiveMemberAgentsParams{TeamID: teamID, UserID: userID}); err != nil {
			return err
		}
		return q.TeamDeleteMember(ctx, store.TeamDeleteMemberParams{TeamID: teamID, UserID: userID})
	})
	switch {
	case errors.Is(err, errLastOwner):
		httpapi.Conflict(w, r, httpapi.ProblemLastOwner, "The last owner cannot leave; promote another member to owner first.")
	case err != nil:
		httpapi.Internal(w, r, err)
	case notFound:
		httpapi.NotFound(w, r)
	case forbidden:
		httpapi.Forbidden(w, r, "Only owners can remove owners.")
	default:
		httpapi.NoContent(w)
	}
}

func (h *handler) listInvites(w http.ResponseWriter, r *http.Request) {
	teamID, ok := httpapi.PathUUID(w, r, "teamId")
	if !ok || !h.d.Authz.TeamRole(w, r, teamID, domain.RoleAdmin) {
		return
	}
	rows, err := h.d.Queries.TeamListPendingInvites(r.Context(), teamID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	items := make([]api.Invite, 0, len(rows))
	for _, row := range rows {
		inv := store.TeamInvite{ID: row.ID, Code: row.Code, TeamID: row.TeamID, Role: row.Role, CreatedByUserID: row.CreatedByUserID,
			CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, UsedAt: row.UsedAt, UsedByUserID: row.UsedByUserID}
		items = append(items, toAPIInvite(h.d.Config.PublicURL, inv, row.CreatedByDisplayName, now))
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, nil))
}

func (h *handler) createInvite(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	teamID, ok := httpapi.PathUUID(w, r, "teamId")
	if !ok || !h.d.Authz.TeamRole(w, r, teamID, domain.RoleAdmin) {
		return
	}
	var req api.CreateInviteRequest
	if !httpapi.DecodeOptionalJSON(w, r, &req) {
		return
	}
	role := domain.RoleMember
	if req.Role != nil {
		role = *req.Role
	}
	hours := 168
	if req.ExpiresInHours != nil {
		hours = *req.ExpiresInHours
	}
	var v httpapi.Validator
	v.Check(role == domain.RoleMember || role == domain.RoleAdmin, "role", "must be admin or member")
	v.Check(hours >= 1 && hours <= 720, "expires_in_hours", "must be between 1 and 720")
	if v.Failed(w, r) {
		return
	}
	code, err := newInviteCode()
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
	inv, err := h.d.Queries.TeamCreateInvite(r.Context(), store.TeamCreateInviteParams{
		ID: id, Code: code, TeamID: teamID, Role: string(role), CreatedByUserID: &p.UserID,
		ExpiresAt: now.Add(timeHours(hours)),
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	name := p.DisplayName
	httpapi.WriteJSON(w, http.StatusCreated, toAPIInvite(h.d.Config.PublicURL, inv, &name, now))
}

func (h *handler) revokeInvite(w http.ResponseWriter, r *http.Request) {
	teamID, ok := httpapi.PathUUID(w, r, "teamId")
	if !ok || !h.d.Authz.TeamRole(w, r, teamID, domain.RoleAdmin) {
		return
	}
	inviteID, ok := httpapi.PathUUID(w, r, "inviteId")
	if !ok {
		return
	}
	n, err := h.d.Queries.TeamDeleteInvite(r.Context(), store.TeamDeleteInviteParams{ID: inviteID, TeamID: teamID})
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

func (h *handler) getInvite(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	row, err := h.d.Queries.TeamGetInviteByCode(r.Context(), code)
	if db.IsNoRows(err) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, api.InvitePreview{
		Code:      row.Code,
		Team:      api.TeamRef{ID: row.TeamID, Name: row.TeamName},
		Role:      domain.TeamRole(row.Role),
		Status:    inviteStatus(row.UsedAt, row.ExpiresAt, h.d.Now()),
		ExpiresAt: row.ExpiresAt,
	})
}

func (h *handler) acceptInvite(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	code := chi.URLParam(r, "code")
	var teamID uuid.UUID
	err := h.d.InTx(r.Context(), func(q *store.Queries) error {
		var err error
		teamID, _, err = AcceptInvite(r.Context(), q, code, p.UserID, h.d.Now())
		return err
	})
	if WriteInviteError(w, r, err) {
		return
	}
	h.writeTeam(w, r, http.StatusOK, teamID, p.UserID)
}

// WriteInviteError maps AcceptInvite errors to problems. It returns true when
// it wrote a response (err != nil).
func WriteInviteError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrInviteNotFound):
		httpapi.NotFound(w, r)
	case errors.Is(err, ErrInviteExpired):
		httpapi.WriteError(w, r, http.StatusGone, httpapi.ProblemInviteExpired, "Ask a team admin for a new invite.")
	case errors.Is(err, ErrInviteUsed):
		httpapi.WriteError(w, r, http.StatusGone, httpapi.ProblemInviteUsed, "Invites are single-use; ask a team admin for a new one.")
	default:
		httpapi.Internal(w, r, err)
	}
	return true
}

func timeHours(h int) time.Duration { return time.Duration(h) * time.Hour }
