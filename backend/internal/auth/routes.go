package auth

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/assignment"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/team"
)

// Register mounts /auth/* and /me and the expired-session cleanup service.
func Register(rt httpapi.Routers, d *app.Deps) {
	s := NewService(d)
	rt.Public.Post("/auth/register", s.register)
	rt.Public.Post("/auth/login", s.login)
	rt.Public.Post("/auth/logout", s.logout)
	rt.AnyKind.Get("/me", s.me) // workers and supervisors too
	d.Background.Add("session-cleanup", s.cleanupSessions)
}

// NormalizeEmail trims and lowercases an email address.
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

var errEmailTaken = errors.New("email taken")

func (s *Service) register(w http.ResponseWriter, r *http.Request) {
	if !s.throttleIP(w, r) {
		return
	}
	var req api.RegisterRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	req.Email = NormalizeEmail(req.Email)
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	inviteCode := ""
	if req.InviteCode != nil {
		inviteCode = strings.TrimSpace(*req.InviteCode)
	}

	var v httpapi.Validator
	addr, err := mail.ParseAddress(req.Email)
	v.Check(err == nil && addr.Address == req.Email && len(req.Email) <= 254, "email", "must be a valid email address")
	n := utf8.RuneCountInString(req.Password)
	v.Check(n >= 8, "password", "must be at least 8 characters")
	v.Check(n <= 256, "password", "must be at most 256 characters")
	v.Length("display_name", req.DisplayName, 1, 100)
	if v.Failed(w, r) {
		return
	}
	// Without a workspace this registration creates it (see placeNewUser).
	workspaceExists, err := s.d.Queries.AuthWorkspaceExists(r.Context())
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	// Sign-up policy and invite first: before hashing, and before the email
	// is looked at, so these answers never depend on whether it exists.
	if workspaceExists {
		if inviteCode == "" && !s.d.Config.AllowSignup {
			s.signupDisabled(w, r)
			return
		}
		if inviteCode != "" && team.WriteInviteError(w, r, team.CheckInvite(r.Context(), s.d.Queries, inviteCode, s.now())) {
			return
		}
	}

	hash, err := HashPassword(req.Password)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	userID, err := uuid.NewV7()
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	var token string
	var cookieExpiry = s.now()
	err = s.d.InTx(r.Context(), func(q *store.Queries) error {
		_, err := q.AuthCreateUser(r.Context(), store.AuthCreateUserParams{
			ID: userID, Email: req.Email, DisplayName: req.DisplayName, PasswordHash: hash,
		})
		if db.IsUniqueViolation(err, "users_email_key") {
			return errEmailTaken
		}
		if err != nil {
			return err
		}
		if err := s.placeNewUser(r.Context(), q, userID, inviteCode, !workspaceExists); err != nil {
			return err
		}
		token, cookieExpiry, err = s.createSession(r.Context(), q, userID, r)
		return err
	})
	if errors.Is(err, errEmailTaken) {
		httpapi.Conflict(w, r, httpapi.ProblemEmailTaken, "An account with this email already exists.")
		return
	}
	if errors.Is(err, errSignupDisabled) {
		s.signupDisabled(w, r)
		return
	}
	if team.WriteInviteError(w, r, err) {
		return
	}
	me, err := s.humanMe(r.Context(), userID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.SetSessionCookie(w, token, cookieExpiry, s.d.Config.CookieSecure)
	httpapi.WriteJSON(w, http.StatusCreated, me)
}

func (s *Service) signupDisabled(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, r, http.StatusForbidden, httpapi.ProblemSignupDisabled, "Registration requires an invite link from a workspace admin.")
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	if !s.throttleIP(w, r) {
		return
	}
	var req api.LoginRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	v.Length("email", req.Email, 1, 254)
	v.Check(req.Password != "", "password", "is required")
	v.Check(len(req.Password) <= 1024, "password", "is too long")
	if v.Failed(w, r) {
		return
	}
	if !s.throttleEmail(w, r, NormalizeEmail(req.Email)) {
		return
	}
	user, err := s.d.Queries.AuthGetUserByEmail(r.Context(), NormalizeEmail(req.Email))
	if err != nil && !db.IsNoRows(err) {
		httpapi.Internal(w, r, err)
		return
	}
	if db.IsNoRows(err) {
		_, _ = VerifyPassword(dummyHash, req.Password)
		s.invalidCredentials(w, r)
		return
	}
	ok, err := VerifyPassword(user.PasswordHash, req.Password)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if !ok {
		s.invalidCredentials(w, r)
		return
	}
	token, expires, err := s.createSession(r.Context(), s.d.Queries, user.ID, r)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	me, err := s.humanMe(r.Context(), user.ID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.SetSessionCookie(w, token, expires, s.d.Config.CookieSecure)
	httpapi.WriteJSON(w, http.StatusOK, me)
}

func (s *Service) invalidCredentials(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, r, http.StatusUnauthorized, httpapi.ProblemInvalidCredentials, "")
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(httpapi.SessionCookieName); err == nil && c.Value != "" {
		if err := s.d.Queries.AuthDeleteSessionByTokenHash(r.Context(), HashToken(c.Value)); err != nil {
			httpapi.Internal(w, r, err)
			return
		}
	}
	httpapi.ClearSessionCookie(w, s.d.Config.CookieSecure)
	httpapi.NoContent(w)
}

func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	var me api.Me
	var err error
	if p.IsAgent() {
		me, err = s.agentMe(r.Context(), p.AgentID)
	} else {
		me, err = s.humanMe(r.Context(), p.UserID)
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, withWorkspace(me))
}

func (s *Service) humanMe(ctx context.Context, userID uuid.UUID) (api.Me, error) {
	u, err := s.d.Queries.AuthGetUser(ctx, userID)
	if err != nil {
		return api.Me{}, err
	}
	memberships, err := s.d.Queries.AuthListMemberships(ctx, userID)
	if err != nil {
		return api.Me{}, err
	}
	teams := make([]api.MeTeam, 0, len(memberships))
	for _, m := range memberships {
		role := domain.TeamRole(m.Role)
		teams = append(teams, api.MeTeam{ID: m.TeamID, Name: m.TeamName, Role: &role})
	}
	return withWorkspace(api.Me{
		Kind:  string(httpapi.PrincipalHuman),
		User:  &api.User{ID: u.ID, Email: u.Email, DisplayName: u.DisplayName, CreatedAt: u.CreatedAt},
		Teams: teams,
	}), nil
}

func (s *Service) agentMe(ctx context.Context, agentID uuid.UUID) (api.Me, error) {
	row, err := s.d.Queries.AuthGetAgentForMe(ctx, agentID)
	if err != nil {
		return api.Me{}, err
	}
	a := row.Agent
	agent := api.Agent{
		ID:                        a.ID,
		TeamID:                    a.TeamID,
		Name:                      a.Name,
		Harness:                   a.Harness,
		Model:                     a.Model,
		Description:               a.Description,
		Owner:                     api.UserRef{ID: a.OwnerUserID, DisplayName: row.OwnerDisplayName},
		LastSeenAt:                a.LastSeenAt,
		Freshness:                 domain.ComputeFreshness(a.LastSeenAt, s.now(), s.d.Config.StaleAfter),
		CurrentParticipationCount: row.CurrentParticipationCount,
		ActiveTokenCount:          row.ActiveTokenCount,
		CreatedAt:                 a.CreatedAt,
		UpdatedAt:                 a.UpdatedAt,
		ArchivedAt:                a.ArchivedAt,
		Kind:                      domain.AgentKind(a.Kind),
		SupervisorID:              a.SupervisorID,
		Health:                    api.HealthOf(a.HealthState, a.HealthNote, a.HealthAt),
		Fleet:                     api.FleetOf(a.Kind, row.FleetWorkerCount, row.FleetLastReportAt),
	}
	if agent.Assignment, err = assignment.Load(ctx, s.d.Queries, a.ID); err != nil {
		return api.Me{}, err
	}
	return api.Me{
		Kind:  string(httpapi.PrincipalAgent),
		Agent: &agent,
		Teams: []api.MeTeam{{ID: a.TeamID, Name: row.TeamName}},
	}, nil
}
