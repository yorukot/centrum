package auth_test

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func TestLoginAndRegisterRateLimits(t *testing.T) {
	t.Run("per IP", func(t *testing.T) {
		env := testutil.New(t, testutil.WithConfig(func(c *config.Config) {
			c.AuthRateLimitIP, c.AuthRateLimitEmail = 3, 0
			c.TrustedProxies, _ = config.ParseTrustedProxies("192.0.2.1") // the test client's address
		}))
		u := env.CreateUser("u")
		wrong := map[string]any{"email": u.Email, "password": "wrong-password"}
		for range 3 {
			env.Anonymous().Post("/auth/login", wrong).ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidCredentials)
		}
		res := env.Anonymous().Post("/auth/login", map[string]any{"email": u.Email, "password": u.Password})
		res.ExpectProblem(http.StatusTooManyRequests, httpapi.ProblemRateLimited)
		if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err != nil || s < 1 || s > 60 {
			t.Fatalf("Retry-After %q", res.Header.Get("Retry-After"))
		}
		// Registration shares the per-IP budget.
		register(env.Anonymous(), "late", nil).ExpectProblem(http.StatusTooManyRequests, httpapi.ProblemRateLimited)
		// Another client (behind the trusted proxy) has its own budget.
		env.Anonymous().WithHeader("X-Forwarded-For", "203.0.113.50").
			Post("/auth/login", map[string]any{"email": u.Email, "password": u.Password}).Expect(http.StatusOK)
	})
	t.Run("per email", func(t *testing.T) {
		env := testutil.New(t, testutil.WithConfig(func(c *config.Config) {
			c.AuthRateLimitIP, c.AuthRateLimitEmail = 100, 2
		}))
		u, other := env.CreateUser("u"), env.CreateUser("other")
		for range 2 {
			env.Anonymous().Post("/auth/login", map[string]any{"email": u.Email, "password": "nope-nope"}).
				ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidCredentials)
		}
		// The email is normalised before it is counted.
		env.Anonymous().Post("/auth/login", map[string]any{"email": " " + u.Email, "password": u.Password}).
			ExpectProblem(http.StatusTooManyRequests, httpapi.ProblemRateLimited)
		env.Anonymous().Post("/auth/login", map[string]any{"email": other.Email, "password": other.Password}).Expect(http.StatusOK)
	})
	t.Run("disabled", func(t *testing.T) {
		env := testutil.New(t) // testutil turns both limits off
		u := env.CreateUser("u")
		for range 12 {
			env.Anonymous().Post("/auth/login", map[string]any{"email": u.Email, "password": "nope-nope"}).
				ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidCredentials)
		}
	})
}

// TestRegistrationDoesNotRevealEmails: the invite and the sign-up policy are
// checked before the email, so the answer is the same for a registered and an
// unknown address.
func TestRegistrationDoesNotRevealEmails(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	var used struct {
		Code string `json:"code"`
	}
	env.AsUser(fx.Owner).Post("/teams/"+fx.TeamID.String()+"/invites", map[string]any{"role": "member"}).Expect(http.StatusCreated).JSON(&used)
	register(env.Anonymous(), "first", map[string]any{"invite_code": used.Code}).Expect(http.StatusCreated)

	known := fx.Owner.Email
	for _, tc := range []struct {
		invite any
		status int
		slug   string
	}{
		{nil, http.StatusForbidden, httpapi.ProblemSignupDisabled},
		{"bogus", http.StatusNotFound, httpapi.ProblemNotFound},
		{used.Code, http.StatusGone, httpapi.ProblemInviteUsed},
	} {
		for _, email := range []string{known, "nobody-xyz@example.com"} {
			body := map[string]any{"email": email, "password": "whatever123", "display_name": "x"}
			if tc.invite != nil {
				body["invite_code"] = tc.invite
			}
			env.Anonymous().Post("/auth/register", body).ExpectProblem(tc.status, tc.slug)
		}
	}
}
