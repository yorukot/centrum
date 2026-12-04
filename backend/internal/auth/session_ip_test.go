package auth_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// TestSessionIPFromTrustedProxy records sessions.ip through the real handler.
// The test client's requests come from 192.0.2.1 (httptest's RemoteAddr).
func TestSessionIPFromTrustedProxy(t *testing.T) {
	ip := func(t *testing.T, trusted string, xff string) string {
		t.Helper()
		env := testutil.New(t, testutil.WithConfig(func(c *config.Config) {
			p, err := config.ParseTrustedProxies(trusted)
			if err != nil {
				t.Fatal(err)
			}
			c.TrustedProxies = p
		}))
		u := env.CreateUser("ip")
		c := env.Anonymous()
		if xff != "" {
			c = c.WithHeader("X-Forwarded-For", xff)
		}
		c.Post("/auth/login", map[string]any{"email": u.Email, "password": u.Password}).Expect(http.StatusOK)
		var got string
		if err := env.Pool.QueryRow(context.Background(), `SELECT ip FROM sessions WHERE user_id = $1`, u.ID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := ip(t, "192.0.2.1, private", "198.51.100.1, 203.0.113.9, 10.0.0.2"); got != "203.0.113.9" {
		t.Errorf("trusted peer: ip %q, want the right-most untrusted entry", got)
	}
	if got := ip(t, "private", "203.0.113.9"); got != "192.0.2.1" {
		t.Errorf("untrusted peer: ip %q, want the peer", got)
	}
}
