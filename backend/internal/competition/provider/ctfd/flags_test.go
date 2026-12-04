package ctfd_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd/ctfdtest"
	"github.com/yorukot/centrum/backend/internal/domain"
)

func flagFake(t *testing.T) (*ctfdtest.Server, string) {
	t.Helper()
	srv, ids := newFake(t)
	srv.Update(ids["rev-me"], func(c *ctfdtest.Challenge) { c.Flag = "flag{r3v}" })
	return srv, itoa(ids["rev-me"])
}

func TestSubmitFlagTokenMode(t *testing.T) {
	srv, id := flagFake(t)
	a := tokenAdapter(t, srv)
	ctx := context.Background()

	res, err := a.SubmitFlag(ctx, id, "flag{nope}")
	if err != nil || res.Status != provider.SubmitIncorrect || res.Message != "Incorrect" {
		t.Fatalf("wrong flag: %+v %v", res, err)
	}
	res, err = a.SubmitFlag(ctx, id, "flag{r3v}")
	if err != nil || res.Status != provider.SubmitCorrect || res.Message != "Correct" {
		t.Fatalf("right flag: %+v %v", res, err)
	}
	res, err = a.SubmitFlag(ctx, id, "flag{r3v}")
	if err != nil || res.Status != provider.SubmitAlreadySolved {
		t.Fatalf("again: %+v %v", res, err)
	}
	// One request per attempt: no nonce page, no retries.
	var posts int
	for _, r := range srv.Requests() {
		if r == "POST /api/v1/challenges/attempt" {
			posts++
		} else if !strings.HasPrefix(r, "GET /api/") {
			t.Errorf("unexpected request %s", r)
		}
	}
	if posts != 3 || len(srv.Attempts()) != 3 {
		t.Fatalf("posts = %d, attempts = %+v", posts, srv.Attempts())
	}
}

func TestSubmitFlagSessionAndPasswordModesSendCSRFNonce(t *testing.T) {
	srv, id := flagFake(t)
	session, err := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: srv.URL, AuthMode: domain.AuthModeSession,
		Credentials: provider.Credentials{SessionCookie: srv.NewSessionCookie()}, VerifyTLS: true})
	if err != nil {
		t.Fatal(err)
	}
	res, err := session.SubmitFlag(context.Background(), id, "flag{wrong}")
	if err != nil || res.Status != provider.SubmitIncorrect {
		t.Fatalf("session: %+v %v", res, err)
	}

	password, err := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: srv.URL, AuthMode: domain.AuthModePassword,
		Credentials: provider.Credentials{Username: "player1", Password: "player-pass"}, VerifyTLS: true})
	if err != nil {
		t.Fatal(err)
	}
	res, err = password.SubmitFlag(context.Background(), id, "flag{r3v}")
	if err != nil || res.Status != provider.SubmitCorrect {
		t.Fatalf("password: %+v %v", res, err)
	}
	// An expired session logs in again before the attempt (never after it).
	srv.ExpireSessions()
	srv.Requests()
	res, err = password.SubmitFlag(context.Background(), id, "flag{r3v}")
	if err != nil || res.Status != provider.SubmitAlreadySolved {
		t.Fatalf("after expiry: %+v %v", res, err)
	}
	var posts, logins int
	for _, r := range srv.Requests() {
		switch r {
		case "POST /api/v1/challenges/attempt":
			posts++
		case "POST /login":
			logins++
		}
	}
	if posts != 1 || logins != 1 {
		t.Fatalf("posts = %d, logins = %d", posts, logins)
	}

	// A session CTFd does not know is redirected to the login page before
	// anything is sent.
	srv.Requests()
	stale, _ := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: srv.URL, AuthMode: domain.AuthModeSession,
		Credentials: provider.Credentials{SessionCookie: "unknown"}, VerifyTLS: true})
	_, err = stale.SubmitFlag(context.Background(), id, "flag{x}")
	kind(t, err, provider.ErrAuth)
	for _, r := range srv.Requests() {
		if strings.HasPrefix(r, "POST") {
			t.Fatalf("stale session sent %s", r)
		}
	}
}

func TestSubmitFlagRequiresCSRFNonceWithSession(t *testing.T) {
	srv, id := flagFake(t)
	// The fake enforces CTFd's CSRF rule: without the header, 403.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/challenges/attempt",
		strings.NewReader(`{"challenge_id": `+id+`, "submission": "flag{r3v}"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "session", Value: srv.NewSessionCookie()})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || len(srv.Attempts()) != 0 {
		t.Fatalf("status %d, attempts %+v", resp.StatusCode, srv.Attempts())
	}
}

func TestSubmitFlagFailures(t *testing.T) {
	srv, id := flagFake(t)
	a := tokenAdapter(t, srv)
	ctx := context.Background()

	srv.Lock(func(s *ctfdtest.Server) { s.RateLimitAttempts = 1; s.RetryAfter = "30" })
	_, err := a.SubmitFlag(ctx, id, "flag{a}")
	if pe := kind(t, err, provider.ErrRateLimited); pe.RetryAfter != 30*time.Second || strings.Contains(pe.Message, "Slow down") {
		t.Fatalf("rate limited: %+v", pe)
	}
	srv.Lock(func(s *ctfdtest.Server) { s.RateLimitNext = 1; s.RetryAfter = "1" })
	_, err = a.SubmitFlag(ctx, id, "flag{b}")
	kind(t, err, provider.ErrRateLimited)

	srv.Lock(func(s *ctfdtest.Server) { s.Paused = true })
	_, err = a.SubmitFlag(ctx, id, "flag{c}")
	if pe := kind(t, err, provider.ErrForbidden); pe.Message != "the CTF is paused" {
		t.Fatalf("paused: %+v", pe)
	}
	srv.Lock(func(s *ctfdtest.Server) { s.Paused = false })

	// No tries left: 403 "incorrect" is not a verdict.
	srv.Update(mustAtoi(t, id), func(c *ctfdtest.Challenge) { c.MaxAttempts = 1 })
	if res, err := a.SubmitFlag(ctx, id, "flag{d}"); err != nil || res.Status != provider.SubmitIncorrect {
		t.Fatalf("last try: %+v %v", res, err)
	}
	_, err = a.SubmitFlag(ctx, id, "flag{r3v}")
	kind(t, err, provider.ErrForbidden)

	_, err = a.SubmitFlag(ctx, "999", "flag{e}")
	kind(t, err, provider.ErrNotFound)
	_, err = a.SubmitFlag(ctx, "abc", "flag{e}")
	kind(t, err, provider.ErrBadResponse)

	srv.Lock(func(s *ctfdtest.Server) { s.Fail["/api/v1/challenges/attempt"] = 502 })
	_, err = a.SubmitFlag(ctx, id, "flag{f}")
	kind(t, err, provider.ErrUnreachable)

	bad := tokenAdapter(t, srv, func(c *provider.Config) { c.Credentials.Token = "wrong" })
	srv.Lock(func(s *ctfdtest.Server) { delete(s.Fail, "/api/v1/challenges/attempt") })
	_, err = bad.SubmitFlag(ctx, id, "flag{g}")
	kind(t, err, provider.ErrAuth)

	anon, err := ctfd.NewAdapter(provider.Config{Network: loopbackOK, BaseURL: srv.URL, AuthMode: domain.AuthModeNone, VerifyTLS: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = anon.SubmitFlag(ctx, id, "flag{h}")
	kind(t, err, provider.ErrUnsupported)
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
