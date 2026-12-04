package agent_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/secret"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// getAgentsMd fetches GET agents-md and checks env_file is present (null or set).
func getAgentsMd(t *testing.T, c *testutil.Client, agentID uuid.UUID) api.AgentsMd {
	t.Helper()
	res := c.Get(agentPath(agentID, "/agents-md")).Expect(http.StatusOK)
	var fields map[string]json.RawMessage
	res.JSON(&fields)
	if _, ok := fields["env_file"]; !ok {
		t.Fatalf("env_file missing: %s", res.Body)
	}
	var md api.AgentsMd
	res.JSON(&md)
	if md.IncludesCredentials != (md.EnvFile != nil) {
		t.Fatalf("includes_credentials %v with env_file %v", md.IncludesCredentials, md.EnvFile)
	}
	return md
}

func noCredentials(t *testing.T, md api.AgentsMd, secrets ...string) {
	t.Helper()
	if md.IncludesCredentials || md.EnvFile != nil || strings.Contains(md.Content, "cat > centrum.env") ||
		!strings.Contains(md.Content, "No credentials in this copy.") {
		t.Fatalf("want no credentials: %+v", md)
	}
	for _, s := range secrets {
		if strings.Contains(md.Content, s) {
			t.Fatal("AGENTS.md without credentials contains a token")
		}
	}
}

// withCredentials checks md carries created's token exactly as createAgentToken did.
func withCredentials(t *testing.T, md api.AgentsMd, created api.AgentTokenCreated) {
	t.Helper()
	if !md.IncludesCredentials || md.EnvFile == nil || *md.EnvFile != created.EnvFile || md.Content != created.AgentsMd {
		t.Fatalf("want the AGENTS.md of token %s:\n%s", created.Token.TokenPrefix, md.Content)
	}
	checkSetup(t, api.AgentTokenCreated{Secret: created.Secret, AgentsMd: md.Content, EnvFile: *md.EnvFile})
}

func TestAgentsMdIncludesStoredToken(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	ctx := context.Background()

	// The fixture token predates stored copies: no credentials.
	noCredentials(t, getAgentsMd(t, owner, fx.Agent.ID), fx.AgentToken)

	var first, second api.AgentTokenCreated
	owner.Post(agentPath(fx.Agent.ID, "/tokens"), map[string]any{"name": "first"}).Expect(http.StatusCreated).JSON(&first)
	withCredentials(t, getAgentsMd(t, owner, fx.Agent.ID), first)
	var stored []byte
	if err := env.Pool.QueryRow(ctx, `SELECT encrypted_secret FROM agent_tokens WHERE id = $1`, first.Token.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) == 0 || bytes.Contains(stored, []byte(first.Secret)) {
		t.Fatal("the token is not stored encrypted")
	}
	// Authentication is unchanged (hash only); the token list never shows the secret.
	env.AsAgent(first.Secret).Get("/me").Expect(http.StatusOK)
	if body := owner.Get(agentPath(fx.Agent.ID, "/tokens")).Expect(http.StatusOK).Body; bytes.Contains(body, []byte(first.Secret)) ||
		bytes.Contains(body, []byte("encrypted_secret")) {
		t.Fatal("token list leaks the secret")
	}

	// The newest active token wins; revoking it falls back to the older one.
	owner.Post(agentPath(fx.Agent.ID, "/tokens"), map[string]any{"name": "second"}).Expect(http.StatusCreated).JSON(&second)
	withCredentials(t, getAgentsMd(t, owner, fx.Agent.ID), second)
	owner.Delete(agentPath(fx.Agent.ID, "/tokens/"+second.Token.ID.String())).Expect(http.StatusNoContent)
	withCredentials(t, getAgentsMd(t, owner, fx.Agent.ID), first)
	var left int
	if err := env.Pool.QueryRow(ctx, `SELECT count(*) FROM agent_tokens WHERE id = $1 AND encrypted_secret IS NOT NULL`, second.Token.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("revoking kept the stored copy (%d, %v)", left, err)
	}

	// The render follows the current assignment.
	owner.Put(agentPath(fx.Agent.ID, "/assignment"), map[string]any{"challenge_id": fx.ChallengeID}).Expect(http.StatusOK)
	md := getAgentsMd(t, owner, fx.Agent.ID)
	if !md.IncludesCredentials || !strings.Contains(md.Content, "**warmup** in Practice CTF") || strings.Count(md.Content, first.Secret) != 1 {
		t.Fatalf("assigned render:\n%s", md.Content)
	}

	// A copy moved to another row does not open (associated data): no credentials, no error.
	if _, err := env.Pool.Exec(ctx, `UPDATE agent_tokens SET encrypted_secret = $2 WHERE id = $1`, first.Token.ID, mustSeal(t, env, uuid.New())); err != nil {
		t.Fatal(err)
	}
	noCredentials(t, getAgentsMd(t, owner, fx.Agent.ID), first.Secret)

	// A changed CENTRUM_SECRET_KEY: no credentials, no error.
	var third api.AgentTokenCreated
	owner.Post(agentPath(fx.Agent.ID, "/tokens"), nil).Expect(http.StatusCreated).JSON(&third)
	withCredentials(t, getAgentsMd(t, owner, fx.Agent.ID), third)
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	original := env.Deps.Secrets
	box, err := secret.New(key)
	if err != nil {
		t.Fatal(err)
	}
	env.Deps.Secrets = box
	noCredentials(t, getAgentsMd(t, owner, fx.Agent.ID), third.Secret)
	env.Deps.Secrets = original
	if md := getAgentsMd(t, owner, fx.Agent.ID); !md.IncludesCredentials || *md.EnvFile != third.EnvFile {
		t.Fatal("the original key does not open the copy again")
	}

	// Expired tokens are not shown.
	if _, err := env.Pool.Exec(ctx, `UPDATE agent_tokens SET expires_at = now() - interval '1 minute' WHERE id = $1`, third.Token.ID); err != nil {
		t.Fatal(err)
	}
	noCredentials(t, getAgentsMd(t, owner, fx.Agent.ID), third.Secret)

	// Archiving revokes every token and deletes the stored copies.
	var fourth api.AgentTokenCreated
	owner.Post(agentPath(fx.Agent.ID, "/tokens"), nil).Expect(http.StatusCreated).JSON(&fourth)
	owner.Patch(agentPath(fx.Agent.ID, ""), map[string]any{"archived": true}).Expect(http.StatusOK)
	noCredentials(t, getAgentsMd(t, owner, fx.Agent.ID), fourth.Secret)
	if err := env.Pool.QueryRow(ctx, `SELECT count(*) FROM agent_tokens WHERE agent_id = $1 AND encrypted_secret IS NOT NULL`, fx.Agent.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("archiving kept %d stored copies (%v)", left, err)
	}
}

// mustSeal seals a value bound to tokenID the way createAgentToken does.
func mustSeal(t *testing.T, env *testutil.Env, tokenID uuid.UUID) []byte {
	t.Helper()
	sealed, err := env.Deps.Secrets.Seal([]byte("ctm_not-this-row"), append([]byte("agent-token:"), tokenID[:]...))
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}
