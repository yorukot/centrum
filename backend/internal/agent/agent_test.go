package agent_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/agent/agentsmd"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func agentPath(id uuid.UUID, rest string) string { return "/agents/" + id.String() + rest }

func TestAgentCRUDAndPermissions(t *testing.T) {
	env := testutil.New(t)
	owner := env.CreateUser("owner")
	admin := env.CreateUser("admin")
	alice := env.CreateUser("alice")
	bob := env.CreateUser("bob")
	teamID := env.CreateTeam(owner, "Red")
	env.AddMember(teamID, admin, domain.RoleAdmin)
	env.AddMember(teamID, alice, domain.RoleMember)
	env.AddMember(teamID, bob, domain.RoleMember)

	a := env.AsUser(alice)
	var created api.Agent
	a.Post("/agents", map[string]any{
		"team_id": teamID, "name": "  claude-pwn-1 ", "harness": "claude-code", "model": " ", "description": "pwn",
	}).Expect(http.StatusCreated).JSON(&created)
	if created.Name != "claude-pwn-1" || created.Owner.ID != alice.ID || created.Owner.DisplayName != "alice" ||
		created.Harness == nil || *created.Harness != "claude-code" || created.Model != nil || created.TeamID != teamID ||
		created.Freshness != domain.FreshnessUnknown || created.ActiveTokenCount != 0 || created.ArchivedAt != nil {
		t.Fatalf("created: %+v", created)
	}
	// Names are unique (case-insensitive) among active agents.
	env.AsUser(bob).Post("/agents", map[string]any{"team_id": teamID, "name": "CLAUDE-PWN-1"}).
		ExpectProblem(http.StatusConflict, httpapi.ProblemNameTaken)
	a.Post("/agents", map[string]any{"team_id": teamID, "name": ""}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	// team_id is optional (defaults to the workspace); a blank name is still invalid.
	a.Post("/agents", map[string]any{"name": "   "}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	a.Post("/agents", map[string]any{"team_id": teamID, "name": strings.Repeat("n", 101)}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	var bobs api.Agent
	env.AsUser(bob).Post("/agents", map[string]any{"team_id": teamID, "name": "codex-web"}).Expect(http.StatusCreated).JSON(&bobs)

	// Any member lists and reads.
	var list api.List[api.Agent]
	env.AsUser(bob).Get("/agents").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 2 || list.Items[0].Name != "claude-pwn-1" || list.Items[1].Name != "codex-web" || list.NextCursor != nil {
		t.Fatalf("list: %+v", list.Items)
	}
	env.AsUser(bob).Get("/agents?owner_user_id=" + alice.ID.String()).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].ID != created.ID {
		t.Fatalf("owner filter: %+v", list.Items)
	}
	env.AsUser(bob).Get(agentPath(created.ID, "")).Expect(http.StatusOK)

	// Only the owner or an admin manages.
	b := env.AsUser(bob)
	b.Patch(agentPath(created.ID, ""), map[string]any{"name": "mine"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	b.Get(agentPath(created.ID, "/tokens")).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	b.Post(agentPath(created.ID, "/tokens"), nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	b.Get(agentPath(created.ID, "/agents-md")).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)

	// Credentials (a new token, AGENTS.md) are for the owner only: team admins and the team
	// owner get 403, but can still list and revoke the agent's tokens.
	var aliceTok api.AgentTokenCreated
	a.Post(agentPath(created.ID, "/tokens"), nil).Expect(http.StatusCreated).JSON(&aliceTok)
	a.Get(agentPath(created.ID, "/agents-md")).Expect(http.StatusOK)
	for _, u := range []testutil.User{admin, owner} {
		c := env.AsUser(u)
		c.Post(agentPath(created.ID, "/tokens"), nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
		c.Get(agentPath(created.ID, "/agents-md")).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
		c.Get(agentPath(created.ID, "/tokens")).Expect(http.StatusOK)
	}
	env.AsUser(admin).Delete(agentPath(created.ID, "/tokens/"+aliceTok.Token.ID.String())).Expect(http.StatusNoContent)
	env.AsAgent(aliceTok.Secret).Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)

	var patched api.Agent
	a.Patch(agentPath(created.ID, ""), map[string]any{"model": "claude-opus", "harness": nil, "description": "updated"}).
		Expect(http.StatusOK).JSON(&patched)
	if patched.Model == nil || *patched.Model != "claude-opus" || patched.Harness != nil || patched.Description != "updated" || patched.Name != "claude-pwn-1" {
		t.Fatalf("owner patch: %+v", patched)
	}
	env.AsUser(admin).Patch(agentPath(created.ID, ""), map[string]any{"name": "claude-pwn-2"}).Expect(http.StatusOK).JSON(&patched)
	if patched.Name != "claude-pwn-2" {
		t.Fatalf("admin patch: %+v", patched)
	}
	env.AsUser(owner).Patch(agentPath(bobs.ID, ""), map[string]any{"description": "team owner edit"}).Expect(http.StatusOK)
	a.Patch(agentPath(created.ID, ""), map[string]any{"name": "codex-web"}).ExpectProblem(http.StatusConflict, httpapi.ProblemNameTaken)
	a.Patch(agentPath(created.ID, ""), map[string]any{}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	// Agent tokens never reach management endpoints, not even for themselves.
	tok := env.CreateAgentToken(created.ID)
	ag := env.AsAgent(tok)
	ag.Get("/agents").ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Post("/agents", map[string]any{"team_id": teamID, "name": "x"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Get(agentPath(created.ID, "")).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Patch(agentPath(created.ID, ""), map[string]any{"name": "x"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Get(agentPath(created.ID, "/tokens")).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Post(agentPath(created.ID, "/tokens"), nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Delete(agentPath(created.ID, "/tokens/"+uuid.Must(uuid.NewV7()).String())).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Get(agentPath(created.ID, "/agents-md")).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)

	// Other teams: 404, never 403.
	mallory := env.CreateUser("mallory")
	evil := env.CreateTeam(mallory, "Evil")
	m := env.AsUser(mallory)
	m.Get(agentPath(created.ID, "")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Patch(agentPath(created.ID, ""), map[string]any{"name": "x"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Get(agentPath(created.ID, "/tokens")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Post(agentPath(created.ID, "/tokens"), nil).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Get(agentPath(created.ID, "/agents-md")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Post("/agents", map[string]any{"team_id": teamID, "name": "spy"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Get("/agents?team_id="+teamID.String()).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Get("/agents?team_id=" + evil.String()).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 0 {
		t.Fatalf("mallory sees agents: %+v", list.Items)
	}
}

func TestAgentTokens(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	member := env.CreateUser("member")
	env.AddMember(fx.TeamID, member, domain.RoleMember)
	owner := env.AsUser(fx.Owner)

	var created api.AgentTokenCreated
	owner.Post(agentPath(fx.Agent.ID, "/tokens"), map[string]any{"name": "laptop", "expires_in_days": 30}).
		Expect(http.StatusCreated).JSON(&created)
	if !strings.HasPrefix(created.Secret, "ctm_") || len(created.Secret) != 44 || created.Token.Name != "laptop" ||
		!strings.HasPrefix(created.Secret, created.Token.TokenPrefix) || created.Token.ExpiresAt == nil ||
		created.Token.CreatedBy == nil || created.Token.CreatedBy.ID != fx.Owner.ID || created.Token.RevokedAt != nil {
		t.Fatalf("token: %+v", created)
	}
	for _, want := range []string{"http://centrum.test/api/v1", fx.Agent.ID.String(), fx.Agent.Name, "owner", "10 minutes", "centrum.env"} {
		if !strings.Contains(created.AgentsMd, want) {
			t.Errorf("AGENTS.md lacks %q", want)
		}
	}
	// AGENTS.md is self-contained: the token exactly once, in the Setup heredoc that writes
	// exactly the env_file lines.
	checkSetup(t, created)
	// centrum.env carries the credentials, shell-quoted.
	for _, want := range []string{
		"CENTRUM_URL='http://centrum.test/api/v1'\n", "CENTRUM_TOKEN='" + created.Secret + "'\n",
		"CENTRUM_AGENT=" + agentsmd.ShellQuote(fx.Agent.Name) + "\n", "CENTRUM_AGENT_ID='" + fx.Agent.ID.String() + "'\n",
	} {
		if !strings.Contains(created.EnvFile, want) {
			t.Errorf("env_file lacks %q:\n%s", want, created.EnvFile)
		}
	}

	// The token works for the agent, then is listed without its secret.
	var me api.Me
	env.AsAgent(created.Secret).Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Agent == nil || me.Agent.ID != fx.Agent.ID {
		t.Fatalf("me: %+v", me)
	}
	res := owner.Get(agentPath(fx.Agent.ID, "/tokens")).Expect(http.StatusOK)
	if strings.Contains(string(res.Body), created.Secret) || strings.Contains(string(res.Body), "token_hash") {
		t.Fatal("token list leaks the secret")
	}
	var tokens api.List[api.AgentToken]
	res.JSON(&tokens)
	if len(tokens.Items) != 2 || tokens.Items[0].ID != created.Token.ID || tokens.Items[0].LastUsedAt == nil {
		t.Fatalf("tokens (newest first, last_used_at set): %+v", tokens.Items)
	}

	// Revocation is immediate, idempotent, and needs owner/admin.
	revoke := agentPath(fx.Agent.ID, "/tokens/"+created.Token.ID.String())
	env.AsUser(member).Delete(revoke).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	owner.Delete(revoke).Expect(http.StatusNoContent)
	env.AsAgent(created.Secret).Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)
	env.AsAgent(created.Secret).Get("/challenges/"+fx.ChallengeID.String()+"/inbox").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)
	owner.Delete(revoke).Expect(http.StatusNoContent)
	owner.Delete(agentPath(fx.Agent.ID, "/tokens/"+uuid.Must(uuid.NewV7()).String())).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	other := env.CreateAgent(fx.TeamID, fx.Owner, "other")
	owner.Delete(agentPath(other.ID, "/tokens/"+created.Token.ID.String())).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	owner.Get(agentPath(fx.Agent.ID, "/tokens")).Expect(http.StatusOK).JSON(&tokens)
	if tokens.Items[0].RevokedAt == nil {
		t.Fatalf("revoked token not marked: %+v", tokens.Items[0])
	}
	// The fixture token is unaffected.
	env.AsAgent(fx.AgentToken).Get("/me").Expect(http.StatusOK)

	owner.Post(agentPath(fx.Agent.ID, "/tokens"), map[string]any{"expires_in_days": 0}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	owner.Post(agentPath(fx.Agent.ID, "/tokens"), map[string]any{"name": strings.Repeat("x", 101)}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	// Rotation (revoke, then create): the new AGENTS.md carries the new secret only.
	var rotated api.AgentTokenCreated
	owner.Post(agentPath(fx.Agent.ID, "/tokens"), map[string]any{"name": "rotated"}).Expect(http.StatusCreated).JSON(&rotated)
	checkSetup(t, rotated)
	if strings.Contains(rotated.AgentsMd, created.Secret) {
		t.Error("the rotated AGENTS.md contains the previous token")
	}
}

func TestArchiveAgent(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	env.AsAgent(fx.AgentToken).Put("/challenges/"+fx.ChallengeID.String()+"/participation", nil).Expect(http.StatusCreated)
	sub := env.Deps.Broker.Subscribe(fx.TeamID)
	defer sub.Close()

	var archived api.Agent
	owner.Patch(agentPath(fx.Agent.ID, ""), map[string]any{"archived": true}).Expect(http.StatusOK).JSON(&archived)
	if archived.ArchivedAt == nil || archived.ActiveTokenCount != 0 || archived.CurrentParticipationCount != 0 {
		t.Fatalf("archived: %+v", archived)
	}
	env.AsAgent(fx.AgentToken).Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)
	var left *time.Time
	_ = env.Pool.QueryRow(context.Background(), `SELECT left_at FROM challenge_participants WHERE agent_id = $1`, fx.Agent.ID).Scan(&left)
	if left == nil {
		t.Fatal("archiving did not end the participation")
	}
	select {
	case ev := <-sub.Events():
		if ev.Type != "participation.updated" {
			t.Fatalf("event %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no participation.updated event on archive")
	}
	owner.Post(agentPath(fx.Agent.ID, "/tokens"), nil).ExpectProblem(http.StatusConflict, httpapi.ProblemConflict)

	var list api.List[api.Agent]
	owner.Get("/agents").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 0 {
		t.Fatalf("archived agent listed: %+v", list.Items)
	}
	owner.Get("/agents?include_archived=true").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 {
		t.Fatalf("include_archived: %+v", list.Items)
	}
	// The name is free again while archived; restoring then conflicts.
	var clash api.Agent
	owner.Post("/agents", map[string]any{"team_id": fx.TeamID, "name": fx.Agent.Name}).Expect(http.StatusCreated).JSON(&clash)
	owner.Patch(agentPath(fx.Agent.ID, ""), map[string]any{"archived": false}).ExpectProblem(http.StatusConflict, httpapi.ProblemNameTaken)
	owner.Patch(agentPath(clash.ID, ""), map[string]any{"archived": true}).Expect(http.StatusOK)
	var restored api.Agent
	owner.Patch(agentPath(fx.Agent.ID, ""), map[string]any{"archived": false}).Expect(http.StatusOK).JSON(&restored)
	if restored.ArchivedAt != nil {
		t.Fatalf("restore: %+v", restored)
	}
	// Tokens stay revoked after restoring; a new one works.
	env.AsAgent(fx.AgentToken).Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)
	var tok api.AgentTokenCreated
	owner.Post(agentPath(fx.Agent.ID, "/tokens"), nil).Expect(http.StatusCreated).JSON(&tok)
	env.AsAgent(tok.Secret).Get("/me").Expect(http.StatusOK)
}

// checkSetup: the AGENTS.md of a token creation holds the secret exactly once,
// inside the Setup section's heredoc, which holds exactly the env_file lines.
func checkSetup(t *testing.T, created api.AgentTokenCreated) {
	t.Helper()
	md := created.AgentsMd
	if n := strings.Count(md, created.Secret); n != 1 {
		t.Fatalf("AGENTS.md contains the token %d times, want 1", n)
	}
	start, end := strings.Index(md, "## Setup"), strings.Index(md, "## Credentials")
	if start < 0 || end < start || !strings.Contains(md[start:end], created.Secret) {
		t.Fatalf("the token is not inside the Setup section:\n%s", md)
	}
	lines := created.EnvFile[strings.Index(created.EnvFile, "CENTRUM_URL="):]
	if !strings.Contains(md[start:end], "cat > centrum.env <<'EOF'\n"+lines+"EOF\n") ||
		!strings.Contains(md[start:end], `curl -fsSL "http://centrum.test/api/v1/cli/centrum" -o centrum`) {
		t.Fatalf("Setup section:\n%s", md[start:end])
	}
}
