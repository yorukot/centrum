package auth_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/auth"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func TestPasswordHashing(t *testing.T) {
	h, err := auth.HashPassword("s3cret-password")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$") {
		t.Fatalf("unexpected hash format %q", h)
	}
	if ok, err := auth.VerifyPassword(h, "s3cret-password"); err != nil || !ok {
		t.Fatalf("verify correct password: ok=%v err=%v", ok, err)
	}
	if ok, _ := auth.VerifyPassword(h, "wrong"); ok {
		t.Fatal("wrong password verified")
	}
	if _, err := auth.VerifyPassword("$bcrypt$x", "x"); err == nil {
		t.Fatal("malformed hash accepted")
	}
}

func TestNewAgentToken(t *testing.T) {
	a, err := auth.NewAgentToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := auth.NewAgentToken()
	if !strings.HasPrefix(a.Plaintext, "ctm_") || len(a.Plaintext) != 44 || a.Plaintext == b.Plaintext {
		t.Fatalf("bad token %q", a.Plaintext)
	}
	if !strings.HasPrefix(a.Plaintext, a.Prefix) || len(a.Prefix) != 10 {
		t.Fatalf("bad prefix %q", a.Prefix)
	}
	if string(a.Hash) != string(auth.HashToken(a.Plaintext)) {
		t.Fatal("hash mismatch")
	}
}

func TestRegisterLoginLogout(t *testing.T) {
	env := testutil.New(t, testutil.WithConfig(func(c *config.Config) { c.AllowSignup = true }))
	c := env.Anonymous()

	var me api.Me
	c.Post("/auth/register", map[string]any{"email": "  Alice@Example.COM ", "password": "password123", "display_name": "Alice"}).
		Expect(http.StatusCreated).JSON(&me)
	if me.Kind != "human" || me.User == nil || me.User.Email != "alice@example.com" || me.Agent != nil || len(me.Teams) != 1 ||
		me.Workspace == nil || me.Workspace.ID != me.Teams[0].ID {
		t.Fatalf("unexpected me: %+v", me)
	}
	if !strings.HasSuffix(me.User.CreatedAt.Format(time.RFC3339), "Z") {
		t.Fatalf("timestamps must be UTC, got %s", me.User.CreatedAt)
	}
	if c.SessionCookie() == "" {
		t.Fatal("register did not set the session cookie")
	}
	c.Get("/me").Expect(http.StatusOK)

	// Duplicate email (case-insensitive).
	env.Anonymous().Post("/auth/register", map[string]any{"email": "ALICE@example.com", "password": "password123", "display_name": "A2"}).
		ExpectProblem(http.StatusConflict, httpapi.ProblemEmailTaken)

	// Logout clears the cookie and deletes the session.
	old := c.SessionCookie()
	c.Post("/auth/logout", nil).Expect(http.StatusNoContent)
	if c.SessionCookie() != "" {
		t.Fatal("logout did not clear the cookie")
	}
	c.Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemUnauthenticated)
	// Replaying the old cookie value does not work either.
	env.Anonymous().WithHeader("Cookie", httpapi.SessionCookieName+"="+old).Get("/me").
		ExpectProblem(http.StatusUnauthorized, httpapi.ProblemUnauthenticated)

	// Login.
	env.Anonymous().Post("/auth/login", map[string]any{"email": "alice@example.com", "password": "nope-nope"}).
		ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidCredentials)
	env.Anonymous().Post("/auth/login", map[string]any{"email": "bob@example.com", "password": "password123"}).
		ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidCredentials)
	login := env.Anonymous()
	login.Post("/auth/login", map[string]any{"email": "Alice@example.com", "password": "password123"}).Expect(http.StatusOK)
	login.Get("/me").Expect(http.StatusOK)
}

func TestRegisterValidation(t *testing.T) {
	env := testutil.New(t)
	res := env.Anonymous().Post("/auth/register", map[string]any{"email": "not-an-email", "password": "short", "display_name": " "})
	p := res.ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	fields := map[string]bool{}
	for _, e := range p.Errors {
		fields[e.Field] = true
	}
	for _, f := range []string{"email", "password", "display_name"} {
		if !fields[f] {
			t.Errorf("missing field error for %s: %+v", f, p.Errors)
		}
	}
	env.Anonymous().Post("/auth/register", `{"email":"a@b.co","password":"password123","display_name":"x","admin":true}`).
		ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
}

func TestSignupDisabledRequiresInvite(t *testing.T) {
	env := testutil.New(t, testutil.WithConfig(func(c *config.Config) { c.AllowSignup = false }))
	owner := env.CreateUser("owner")
	teamID := env.CreateTeam(owner, "Team")

	env.Anonymous().Post("/auth/register", map[string]any{"email": "new@example.com", "password": "password123", "display_name": "New"}).
		ExpectProblem(http.StatusForbidden, httpapi.ProblemSignupDisabled)

	var inv api.Invite
	env.AsUser(owner).Post("/teams/"+teamID.String()+"/invites", map[string]any{"role": "admin"}).Expect(http.StatusCreated).JSON(&inv)

	env.Anonymous().Post("/auth/register", map[string]any{"email": "x@example.com", "password": "password123", "display_name": "X", "invite_code": "unknown"}).
		ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)

	var me api.Me
	env.Anonymous().Post("/auth/register", map[string]any{"email": "new@example.com", "password": "password123", "display_name": "New", "invite_code": inv.Code}).
		Expect(http.StatusCreated).JSON(&me)
	if len(me.Teams) != 1 || me.Teams[0].ID != teamID || me.Teams[0].Role == nil || *me.Teams[0].Role != domain.RoleAdmin {
		t.Fatalf("expected admin membership of %s, got %+v", teamID, me.Teams)
	}
	// The invite is single-use.
	env.Anonymous().Post("/auth/register", map[string]any{"email": "third@example.com", "password": "password123", "display_name": "T", "invite_code": inv.Code}).
		ExpectProblem(http.StatusGone, httpapi.ProblemInviteUsed)
}

func TestAgentTokenAuthentication(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	agent := env.AsAgent(fx.AgentToken)

	var me api.Me
	agent.Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Kind != "agent" || me.Agent == nil || me.Agent.ID != fx.Agent.ID || me.User != nil {
		t.Fatalf("unexpected agent me: %+v", me)
	}
	if len(me.Teams) != 1 || me.Teams[0].ID != fx.TeamID || me.Teams[0].Role != nil {
		t.Fatalf("agent teams: %+v", me.Teams)
	}
	if me.Agent.Owner.ID != fx.Owner.ID || me.Agent.ActiveTokenCount != 1 || me.Agent.Freshness != domain.FreshnessRecent {
		t.Fatalf("agent details: %+v", me.Agent)
	}

	// last_used_at is recorded.
	var lastUsed *time.Time
	if err := env.Pool.QueryRow(context.Background(), `SELECT last_used_at FROM agent_tokens WHERE agent_id = $1`, fx.Agent.ID).Scan(&lastUsed); err != nil || lastUsed == nil {
		t.Fatalf("last_used_at not recorded: %v %v", lastUsed, err)
	}

	// Agent tokens cannot use web-only endpoints and never need the CSRF header.
	agent.Get("/teams/"+fx.TeamID.String()).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	agent.Patch("/teams/"+fx.TeamID.String(), map[string]any{"name": "x"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	if me.Workspace == nil || me.Workspace.ID != fx.TeamID || me.Workspace.Role != nil {
		t.Fatalf("agent workspace: %+v", me.Workspace)
	}

	// Bad tokens never fall back to anonymous or the cookie.
	env.AsAgent("ctm_doesnotexist").Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)
	env.AsAgent("not-a-centrum-token").Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)
	env.AsUser(fx.Owner).WithHeader("Authorization", "Basic abc").Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)

	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := env.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	// Expired tokens.
	expired := env.CreateAgentToken(fx.Agent.ID)
	exec(`UPDATE agent_tokens SET expires_at = now() - interval '1 minute' WHERE token_hash = $1`, auth.HashToken(expired))
	env.AsAgent(expired).Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)

	// Revocation is immediate.
	exec(`UPDATE agent_tokens SET revoked_at = now() WHERE token_hash = $1`, auth.HashToken(fx.AgentToken))
	agent.Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)

	// Archived agents and agents whose owner left the team are rejected.
	tok := env.CreateAgentToken(fx.Agent.ID)
	env.AsAgent(tok).Get("/me").Expect(http.StatusOK)
	exec(`UPDATE agents SET archived_at = now() WHERE id = $1`, fx.Agent.ID)
	env.AsAgent(tok).Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)
	exec(`UPDATE agents SET archived_at = NULL WHERE id = $1`, fx.Agent.ID)
	env.AsAgent(tok).Get("/me").Expect(http.StatusOK)
	exec(`DELETE FROM team_members WHERE user_id = $1`, fx.Owner.ID)
	env.AsAgent(tok).Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)
}

func TestCSRFRule(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	u := fx.Owner
	c := env.AsUser(u)
	team := "/teams/" + fx.TeamID.String()

	c.WithoutCSRFHeader().Patch(team, map[string]any{"name": "T"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemCSRF)
	c.WithHeader("Content-Type", "text/plain").Patch(team, `{"name":"T"}`).ExpectProblem(http.StatusForbidden, httpapi.ProblemCSRF)
	c.Patch(team, map[string]any{"name": "T"}).Expect(http.StatusOK)
	// Login (anonymous) is protected too, so a cross-site form cannot log a victim in.
	env.Anonymous().WithoutCSRFHeader().Post("/auth/login", map[string]any{"email": u.Email, "password": u.Password}).
		ExpectProblem(http.StatusForbidden, httpapi.ProblemCSRF)
	// Safe methods need no header.
	c.WithoutCSRFHeader().Get(team).Expect(http.StatusOK)
}
