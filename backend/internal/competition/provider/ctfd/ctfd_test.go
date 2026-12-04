package ctfd_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd/ctfdtest"
	"github.com/yorukot/centrum/backend/internal/domain"
)

func newFake(t *testing.T) (*ctfdtest.Server, map[string]int) {
	t.Helper()
	srv := ctfdtest.New()
	t.Cleanup(srv.Close)
	return srv, srv.SeedDefault()
}

func tokenAdapter(t *testing.T, srv *ctfdtest.Server, mut ...func(*provider.Config)) *ctfd.Adapter {
	t.Helper()
	cfg := provider.Config{Network: loopbackOK, BaseURL: srv.URL, AuthMode: domain.AuthModeToken,
		Credentials: provider.Credentials{Token: "test-token"}, VerifyTLS: true, RequestTimeout: 5 * time.Second}
	for _, m := range mut {
		m(&cfg)
	}
	a, err := ctfd.NewAdapter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func kind(t *testing.T, err error, want provider.ErrorKind) *provider.Error {
	t.Helper()
	pe := provider.AsError(err)
	if pe == nil || pe.Kind != want {
		t.Fatalf("error = %v, want kind %s", err, want)
	}
	return pe
}

func byName(cs []provider.ChallengeDetails) map[string]provider.ChallengeDetails {
	out := map[string]provider.ChallengeDetails{}
	for _, c := range cs {
		out[c.Name] = c
	}
	return out
}

func TestTeamsModeSnapshot(t *testing.T) {
	srv, ids := newFake(t)
	solvedAt := time.Date(2026, 12, 4, 7, 50, 42, 0, time.UTC)
	srv.Solve(ids["rev-me"], solvedAt)
	srv.Lock(func(s *ctfdtest.Server) { s.Place = "1st" })
	a := tokenAdapter(t, srv)

	snap, err := provider.Fetch(context.Background(), a, provider.FetchOptions{Concurrency: 2})
	if err != nil {
		t.Fatal(err)
	}
	info := snap.Competition
	if info.AccountMode != ctfd.ModeTeams || info.AccountName != "centrum-team" || info.Score == nil || *info.Score != 300 || info.Rank == nil || *info.Rank != 1 {
		t.Fatalf("competition info: %+v score=%v rank=%v", info, info.Score, info.Rank)
	}
	// secret-crypto is hidden (not listed); locked-misc is an anonymised placeholder.
	if len(snap.Challenges) != 3 || snap.Locked != 1 {
		t.Fatalf("challenges=%d locked=%d", len(snap.Challenges), snap.Locked)
	}
	got := byName(snap.Challenges)
	web := got["web-warmup"]
	if web.Category != "web" || web.Points != 100 || web.Description != "Find the flag on the **warm-up** page." ||
		web.ConnectionInfo != "http://web.ctfd.test:8080" || len(web.Tags) != 1 || web.Tags[0] != "easy" || web.Partial {
		t.Fatalf("web-warmup: %+v", web)
	}
	if len(web.Files) != 1 || web.Files[0].Name != "readme.txt" || web.Files[0].ExternalID != "/files/d34deee0f98a0ecb/readme.txt" ||
		!strings.Contains(web.Files[0].URL, "?token=") || !strings.HasPrefix(web.Files[0].URL, srv.URL) {
		t.Fatalf("files: %+v", web.Files)
	}
	if pwn := got["heap-of-trouble"]; len(pwn.Tags) != 2 || pwn.Tags[1] != "glibc" {
		t.Fatalf("tags: %+v", pwn.Tags)
	}
	if !snap.SolvesKnown || len(snap.Solves) != 1 {
		t.Fatalf("solves: %+v", snap.Solves)
	}
	if at := snap.Solves[itoa(ids["rev-me"])]; at == nil || !at.Equal(solvedAt) {
		t.Fatalf("solve time = %v", at)
	}

	// File identity is stable even though every detail response signs a new token.
	again, err := a.GetChallenge(context.Background(), itoa(ids["web-warmup"]))
	if err != nil {
		t.Fatal(err)
	}
	if again.Files[0].ExternalID != web.Files[0].ExternalID || again.Files[0].URL == web.Files[0].URL {
		t.Fatalf("file refs: %+v vs %+v", again.Files[0], web.Files[0])
	}
	rc, meta, err := a.OpenFile(context.Background(), again.Files[0])
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rc)
	rc.Close()
	if string(body) != "Read me first." || meta.Size != int64(len(body)) {
		t.Fatalf("file body %q meta %+v", body, meta)
	}
	for _, req := range srv.Requests() {
		if strings.HasPrefix(req, "GET /login") {
			t.Fatalf("token mode must not use the login form: %s", req)
		}
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestUsersMode(t *testing.T) {
	srv, ids := newFake(t)
	srv.Lock(func(s *ctfdtest.Server) { s.Mode = "users"; s.Place = "22nd" })
	srv.Solve(ids["web-warmup"], time.Now())
	a := tokenAdapter(t, srv)
	snap, err := provider.Fetch(context.Background(), a, provider.FetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Competition.AccountMode != ctfd.ModeUsers || snap.Competition.AccountName != "player1" || *snap.Competition.Rank != 22 || *snap.Competition.Score != 100 {
		t.Fatalf("info: %+v", snap.Competition)
	}
	// Solving web-warmup unlocked locked-misc.
	if len(snap.Challenges) != 4 || snap.Locked != 0 {
		t.Fatalf("challenges=%d locked=%d", len(snap.Challenges), snap.Locked)
	}
	if _, ok := snap.Solves[itoa(ids["web-warmup"])]; !ok || len(snap.Solves) != 1 {
		t.Fatalf("solves: %+v", snap.Solves)
	}
	var usedTeamSolves bool
	for _, r := range srv.Requests() {
		usedTeamSolves = usedTeamSolves || r == "GET /api/v1/teams/me/solves"
	}
	if usedTeamSolves {
		t.Fatal("user mode must read /users/me/solves")
	}

	// Forcing teams mode against a user-mode CTFd is a clear error.
	_, err = tokenAdapter(t, srv, func(c *provider.Config) { c.UserMode = ctfd.ModeTeams }).GetCompetition(context.Background())
	kind(t, err, provider.ErrBadResponse)
}

func TestTeamsModeWithoutTeam(t *testing.T) {
	srv, _ := newFake(t)
	srv.Lock(func(s *ctfdtest.Server) { s.HasTeam = false })
	a := tokenAdapter(t, srv)
	info, err := a.GetCompetition(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Metadata["warning"] == nil {
		t.Fatalf("missing warning: %+v", info.Metadata)
	}
	_, err = a.ListChallenges(context.Background())
	pe := kind(t, err, provider.ErrForbidden)
	if !strings.Contains(pe.Message, "team") {
		t.Fatalf("message %q should mention the team", pe.Message)
	}
}

func TestInvalidTokenAndAnonymous(t *testing.T) {
	srv, _ := newFake(t)
	bad := tokenAdapter(t, srv, func(c *provider.Config) { c.Credentials.Token = "wrong" })
	_, err := bad.GetCompetition(context.Background())
	pe := kind(t, err, provider.ErrAuth)
	// The provider's own text is logged (Detail), never shown (Error/Message).
	if pe.Status != 401 || !strings.Contains(pe.Detail, "access token is invalid") || strings.Contains(pe.Error(), "access token is invalid") {
		t.Fatalf("error: %v (detail %q)", pe, pe.Detail)
	}

	anon := tokenAdapter(t, srv, func(c *provider.Config) { c.AuthMode = domain.AuthModeNone; c.Credentials = provider.Credentials{} })
	_, err = anon.GetCompetition(context.Background())
	pe = kind(t, err, provider.ErrForbidden)
	if !strings.Contains(pe.Message, "requires an account") {
		t.Fatalf("message: %q", pe.Message)
	}
	_, err = anon.ListSolvedChallenges(context.Background())
	kind(t, err, provider.ErrUnsupported)
}

func TestNotStartedIsReachable(t *testing.T) {
	srv, _ := newFake(t)
	srv.Lock(func(s *ctfdtest.Server) { s.NotStarted = true })
	a := tokenAdapter(t, srv)
	if _, err := a.GetCompetition(context.Background()); err != nil {
		t.Fatalf("verification must pass before the CTF starts: %v", err)
	}
	_, err := provider.Fetch(context.Background(), a, provider.FetchOptions{})
	pe := kind(t, err, provider.ErrForbidden)
	if !strings.Contains(pe.Message, "may not be running") || !strings.Contains(pe.Detail, "has not started yet") || strings.Contains(pe.Error(), "has not started") {
		t.Fatalf("message: %q, detail %q", pe.Message, pe.Detail)
	}
}

func TestRateLimit(t *testing.T) {
	srv, _ := newFake(t)
	srv.Lock(func(s *ctfdtest.Server) { s.RateLimitNext = 1; s.RetryAfter = "1" })
	a := tokenAdapter(t, srv)
	start := time.Now()
	if _, err := a.ListChallenges(context.Background()); err != nil {
		t.Fatalf("short Retry-After must be retried inline: %v", err)
	}
	if time.Since(start) < 900*time.Millisecond {
		t.Fatal("Retry-After was not honoured")
	}

	srv.Lock(func(s *ctfdtest.Server) { s.RateLimitNext = 5; s.RetryAfter = "120" })
	_, err := a.ListChallenges(context.Background())
	pe := kind(t, err, provider.ErrRateLimited)
	if pe.RetryAfter != 120*time.Second || !provider.Fatal(err) {
		t.Fatalf("retry after %v", pe.RetryAfter)
	}
}

func TestSessionModeAndLoginRedirect(t *testing.T) {
	srv, _ := newFake(t)
	cookie := srv.NewSessionCookie()
	a, err := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: srv.URL, AuthMode: domain.AuthModeSession,
		Credentials: provider.Credentials{SessionCookie: "session=" + cookie}, VerifyTLS: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ListChallenges(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Expired session: CTFd redirects non-JSON requests to /login; our requests
	// are JSON, so it answers 403 for the API... except the fake redirects only
	// without JSON. Simulate a proxy that strips Content-Type: the adapter must
	// report the redirect to /login as an authentication problem.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login?next=%2Fapi%2Fv1%2Fchallenges%3F", http.StatusFound)
	}))
	defer proxy.Close()
	b, _ := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: proxy.URL, AuthMode: domain.AuthModeSession,
		Credentials: provider.Credentials{SessionCookie: cookie}, VerifyTLS: true})
	_, err = b.ListChallenges(context.Background())
	pe := kind(t, err, provider.ErrAuth)
	if !strings.Contains(pe.Message, "login page") {
		t.Fatalf("message: %q", pe.Message)
	}

	srv.ExpireSessions()
	_, err = a.ListChallenges(context.Background())
	kind(t, err, provider.ErrForbidden) // CTFd answers JSON requests without a valid session with 403
}

func TestPasswordMode(t *testing.T) {
	srv, ids := newFake(t)
	a, err := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: srv.URL, AuthMode: domain.AuthModePassword,
		Credentials: provider.Credentials{Username: "player1", Password: "player-pass"}, VerifyTLS: true})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := provider.Fetch(context.Background(), a, provider.FetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Challenges) != 3 || snap.Competition.AccountName != "centrum-team" {
		t.Fatalf("snapshot: %d challenges, %+v", len(snap.Challenges), snap.Competition)
	}
	logins := 0
	for _, r := range srv.Requests() {
		if r == "POST /login" {
			logins++
		}
	}
	if logins != 1 {
		t.Fatalf("logins = %d, want 1 (session reused)", logins)
	}
	// File downloads reuse the session cookie.
	d, err := a.GetChallenge(context.Background(), itoa(ids["heap-of-trouble"]))
	if err != nil {
		t.Fatal(err)
	}
	rc, _, err := a.OpenFile(context.Background(), d.Files[0])
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()

	wrong, _ := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: srv.URL, AuthMode: domain.AuthModePassword,
		Credentials: provider.Credentials{Username: "player1", Password: "nope"}, VerifyTLS: true})
	_, err = wrong.GetCompetition(context.Background())
	pe := kind(t, err, provider.ErrAuth)
	if !strings.Contains(pe.Message, "username or password") {
		t.Fatalf("message: %q", pe.Message)
	}
}

func TestHTMLErrorPagesAndNonCTFd(t *testing.T) {
	srv, ids := newFake(t)
	a := tokenAdapter(t, srv)
	// A 5xx HTML page is "unreachable" (retried, then fatal).
	srv.Lock(func(s *ctfdtest.Server) { s.Fail["/api/v1/challenges"] = http.StatusBadGateway })
	_, err := a.ListChallenges(context.Background())
	kind(t, err, provider.ErrUnreachable)
	srv.Lock(func(s *ctfdtest.Server) { delete(s.Fail, "/api/v1/challenges") })

	// A detail answering 403 keeps the list entry (Partial); a 404 drops it.
	srv.Lock(func(s *ctfdtest.Server) {
		s.Fail["/api/v1/challenges/"+itoa(ids["rev-me"])] = http.StatusForbidden
	})
	snap, err := provider.Fetch(context.Background(), a, provider.FetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rev := byName(snap.Challenges)["rev-me"]
	if !rev.Partial || rev.Points != 300 || snap.DetailErrors[itoa(ids["rev-me"])] == "" {
		t.Fatalf("partial entry: %+v errors %+v", rev, snap.DetailErrors)
	}

	// Something that is not a CTFd: HTML with 200.
	html := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html>hello</html>")
	}))
	defer html.Close()
	b, _ := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: html.URL, AuthMode: domain.AuthModeToken, Credentials: provider.Credentials{Token: "x"}, VerifyTLS: true})
	_, err = b.GetCompetition(context.Background())
	pe := kind(t, err, provider.ErrBadResponse)
	if !strings.Contains(pe.Message, "text/html") {
		t.Fatalf("message: %q", pe.Message)
	}
}

func TestTimeoutAndUnreachable(t *testing.T) {
	srv, _ := newFake(t)
	srv.Lock(func(s *ctfdtest.Server) { s.Delay = 2 * time.Second })
	a := tokenAdapter(t, srv, func(c *provider.Config) { c.RequestTimeout = 200 * time.Millisecond })
	_, err := a.ListChallenges(context.Background())
	pe := kind(t, err, provider.ErrUnreachable)
	if !strings.Contains(pe.Message, "timed out") {
		t.Fatalf("message: %q", pe.Message)
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	url := closed.URL
	closed.Close()
	b, _ := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: url, AuthMode: domain.AuthModeToken, Credentials: provider.Credentials{Token: "x"}, VerifyTLS: true})
	_, err = b.GetCompetition(context.Background())
	kind(t, err, provider.ErrUnreachable)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = a.ListChallenges(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
}

func TestBasePathPrefix(t *testing.T) {
	srv, _ := newFake(t)
	prefixed := httptest.NewServer(http.StripPrefix("/ctf", srv.Config.Handler))
	defer prefixed.Close()
	a := tokenAdapter(t, srv, func(c *provider.Config) { c.BaseURL = prefixed.URL + "/ctf/" })
	snap, err := provider.Fetch(context.Background(), a, provider.FetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Challenges) != 3 {
		t.Fatalf("challenges: %d", len(snap.Challenges))
	}
}

func TestNewValidatesConfig(t *testing.T) {
	cases := []provider.Config{
		{BaseURL: "ftp://x", AuthMode: domain.AuthModeNone},
		{BaseURL: "https://user:pw@x", AuthMode: domain.AuthModeNone},
		{BaseURL: "https://x", AuthMode: domain.AuthModeToken},
		{BaseURL: "https://x", AuthMode: domain.AuthModeSession},
		{BaseURL: "https://x", AuthMode: domain.AuthModePassword, Credentials: provider.Credentials{Username: "u"}},
		{BaseURL: "https://x", AuthMode: domain.AuthModeNone, UserMode: "weird"},
	}
	for i, c := range cases {
		if _, err := ctfd.NewAdapter(c); err == nil {
			t.Errorf("case %d: expected an error", i)
		}
	}
	if kinds := provider.Kinds(); len(kinds) == 0 || kinds[0] != domain.ProviderCTFd {
		t.Fatalf("registry: %v", kinds)
	}
}
