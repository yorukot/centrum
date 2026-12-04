package auth_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// sessionCookie returns the session cookie a response sets (nil: none).
func sessionCookie(res *testutil.Response) *http.Cookie {
	for _, c := range (&http.Response{Header: res.Header}).Cookies() {
		if c.Name == httpapi.SessionCookieName {
			return c
		}
	}
	return nil
}

// TestSessionCookieSlides: when a request extends the session (at most once
// per hour), the cookie is re-issued with the new expiry and the same
// attributes; other requests set no cookie.
func TestSessionCookieSlides(t *testing.T) {
	env := testutil.New(t, testutil.WithConfig(func(c *config.Config) { c.AllowSignup = true; c.CookieSecure = true }))
	var offset time.Duration
	env.Deps.Now = func() time.Time { return time.Now().UTC().Add(offset) }
	c := env.Anonymous()
	c.Post("/auth/register", map[string]any{"email": "slide@example.com", "password": "password123", "display_name": "S"}).
		Expect(http.StatusCreated)
	token := c.SessionCookie()

	if ck := sessionCookie(c.Get("/me").Expect(http.StatusOK)); ck != nil {
		t.Fatalf("a request that does not extend the session set the cookie: %v", ck)
	}

	offset = 2 * time.Hour
	ck := sessionCookie(c.Get("/me").Expect(http.StatusOK))
	if ck == nil {
		t.Fatal("extending the session did not re-issue the cookie")
	}
	want := time.Now().UTC().Add(offset + env.Deps.Config.SessionTTL)
	if ck.Value != token || !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" ||
		ck.Expires.Sub(want).Abs() > time.Minute {
		t.Fatalf("re-issued cookie %+v, want expiry about %s", ck, want)
	}
	var stored time.Time
	if err := env.Pool.QueryRow(context.Background(), `SELECT expires_at FROM sessions ORDER BY created_at DESC LIMIT 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if ck.Expires.Sub(stored).Abs() > time.Second {
		t.Fatalf("cookie expires %s, session row %s", ck.Expires, stored)
	}
	if ck := sessionCookie(c.Get("/me").Expect(http.StatusOK)); ck != nil {
		t.Fatalf("the next request set the cookie again: %v", ck)
	}
	// Logout still clears it.
	if ck := sessionCookie(c.Post("/auth/logout", nil).Expect(http.StatusNoContent)); ck == nil || ck.MaxAge >= 0 {
		t.Fatalf("logout cookie %+v", ck)
	}
}
