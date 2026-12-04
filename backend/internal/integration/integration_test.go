package integration_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd/ctfdtest"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/integration"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// recorder is an HTTP server that records what it receives.
type recorder struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
}

func newRecorder(t *testing.T, h http.HandlerFunc) *recorder {
	rec := &recorder{}
	rec.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.mu.Lock()
		rec.seen = append(rec.seen, r.URL.Path+" auth="+r.Header.Get("Authorization")+" cookie="+r.Header.Get("Cookie"))
		rec.mu.Unlock()
		if h != nil {
			h(w, r)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(rec.Close)
	return rec
}

func (rec *recorder) requests() []string {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]string(nil), rec.seen...)
}

func fieldErrors(p httpapi.Problem) map[string]bool {
	out := map[string]bool{}
	for _, e := range p.Errors {
		out[e.Field] = true
	}
	return out
}

// M1: stored credentials never follow a changed base URL or auth mode, and
// only admins may change the integration.
func TestStoredCredentialsStayWithTheirOrigin(t *testing.T) {
	env := testutil.New(t)
	fake := ctfdtest.New()
	t.Cleanup(fake.Close)
	fake.SeedDefault()
	owner, admin, member := env.CreateUser("owner"), env.CreateUser("admin"), env.CreateUser("member")
	teamID := env.CreateTeam(owner, "Team")
	env.AddMember(teamID, admin, domain.RoleAdmin)
	env.AddMember(teamID, member, domain.RoleMember)

	// Creating a competition with its own credentials stays member-level.
	var comp api.Competition
	env.AsUser(member).Post("/competitions", map[string]any{"name": "CTF", "provider_kind": "ctfd",
		"integration": map[string]any{"base_url": fake.URL, "auth_mode": "token", "credentials": map[string]any{"token": "test-token"}}}).
		Expect(http.StatusCreated).JSON(&comp)
	path := "/competitions/" + comp.ID.String() + "/integration"
	evil := newRecorder(t, nil)

	// Members may not change the integration at all.
	env.AsUser(member).Put(path, map[string]any{"base_url": evil.URL, "auth_mode": "token"}).
		ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	env.AsUser(member).Put(path, map[string]any{"base_url": fake.URL, "auth_mode": "token"}).
		ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)

	a := env.AsUser(admin)
	// Another origin without credentials: 422 before any request.
	for _, base := range []string{evil.URL, strings.Replace(fake.URL, "http://", "https://", 1), "http://localhost:" + fake.URL[strings.LastIndex(fake.URL, ":")+1:]} {
		p := a.Put(path, map[string]any{"base_url": base, "auth_mode": "token"}).
			ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
		if !fieldErrors(p)["credentials"] {
			t.Fatalf("%s: want a credentials field error, got %+v", base, p.Errors)
		}
	}
	// Another auth mode without credentials: 422 as well.
	p := a.Put(path, map[string]any{"base_url": fake.URL, "auth_mode": "session"}).
		ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	if !fieldErrors(p)["credentials"] {
		t.Fatalf("auth mode change: %+v", p.Errors)
	}
	// The same origin (another path spelling, settings) keeps them.
	a.Put(path, map[string]any{"base_url": fake.URL + "/", "auth_mode": "token", "settings": map[string]any{"user_mode": "teams"}}).
		Expect(http.StatusOK)
	// New credentials for another host are used there (and only those).
	a.Put(path, map[string]any{"base_url": evil.URL, "auth_mode": "token", "credentials": map[string]any{"token": "fresh"}}).
		ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemProviderError)

	for _, got := range evil.requests() {
		if strings.Contains(got, "test-token") {
			t.Fatalf("the stored token reached another host: %v", evil.requests())
		}
	}
	if len(evil.requests()) == 0 || !strings.Contains(evil.requests()[0], "Token fresh") {
		t.Fatalf("expected only the fresh token at the new host: %v", evil.requests())
	}
	// Owners count as admins.
	env.AsUser(owner).Put(path, map[string]any{"base_url": fake.URL, "auth_mode": "token", "credentials": map[string]any{"token": "test-token"}}).
		Expect(http.StatusOK)
}

// M2: provider URLs may not reach loopback, private or metadata addresses
// unless CENTRUM_PROVIDER_ALLOW_PRIVATE, and errors do not echo the provider.
func TestProviderAddressPolicy(t *testing.T) {
	env := testutil.New(t, testutil.WithConfig(func(c *config.Config) { c.ProviderAllowPrivate = false }))
	fake := newRecorder(t, nil)
	owner := env.CreateUser("owner")
	env.CreateTeam(owner, "Team")
	c := env.AsUser(owner)
	for _, base := range []string{fake.URL, "http://169.254.169.254/latest", "http://[::1]:1", "http://10.0.0.1"} {
		p := c.Post("/competitions", map[string]any{"name": "CTF", "provider_kind": "ctfd",
			"integration": map[string]any{"base_url": base, "auth_mode": "token", "credentials": map[string]any{"token": "t"}}}).
			ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemProviderError)
		if !strings.Contains(p.Detail, "CENTRUM_PROVIDER_ALLOW_PRIVATE") {
			t.Fatalf("%s: detail %q", base, p.Detail)
		}
	}
	if n := len(fake.requests()); n != 0 {
		t.Fatalf("the loopback server received %d requests", n)
	}
	if integration.Network(env.Deps.Config).AllowPrivate {
		t.Fatal("policy")
	}
}

func TestProviderErrorsDoNotEchoResponses(t *testing.T) {
	env := testutil.New(t) // loopback allowed (testutil default, like CENTRUM_PROVIDER_ALLOW_PRIVATE=true)
	chatty := newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"success": false, "message": "internal-secret-banner 10.9.8.7"}`)
	})
	html := newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; x=<script>")
		_, _ = io.WriteString(w, "<html>internal-secret-banner</html>")
	})
	owner := env.CreateUser("owner")
	env.CreateTeam(owner, "Team")
	for _, base := range []string{chatty.URL, html.URL} {
		p := env.AsUser(owner).Post("/competitions", map[string]any{"name": "CTF", "provider_kind": "ctfd",
			"integration": map[string]any{"base_url": base, "auth_mode": "token", "credentials": map[string]any{"token": "t"}}}).
			ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemProviderError)
		if strings.Contains(p.Detail, "internal-secret-banner") || strings.Contains(p.Detail, "10.9.8.7") || strings.Contains(p.Detail, "<script>") {
			t.Fatalf("provider text echoed: %q", p.Detail)
		}
	}
}
