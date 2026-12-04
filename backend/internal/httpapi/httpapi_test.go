package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
)

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) Problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type %q, want application/problem+json (body %s)", ct, rec.Body)
	}
	var p Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDecodeJSON(t *testing.T) {
	type req struct {
		Name string `json:"name"`
		N    int    `json:"n"`
	}
	cases := []struct {
		name, body string
		optional   bool
		status     int
		slug       string
	}{
		{"ok", `{"name":"x","n":1}`, false, 0, ""},
		{"empty required", ``, false, 400, ProblemBadRequest},
		{"empty optional", `  `, true, 0, ""},
		{"unknown field", `{"name":"x","admin":true}`, false, 400, ProblemBadRequest},
		{"wrong type", `{"n":"one"}`, false, 400, ProblemBadRequest},
		{"malformed", `{"name":`, false, 400, ProblemBadRequest},
		{"trailing value", `{"name":"x"} {}`, false, 400, ProblemBadRequest},
		{"trailing garbage", `{"name":"x"} x`, false, 400, ProblemBadRequest},
		{"too large", `{"name":"` + strings.Repeat("a", MaxJSONBodyBytes) + `"}`, false, 413, ProblemPayloadTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(tc.body))
			var dst req
			var ok bool
			if tc.optional {
				ok = DecodeOptionalJSON(rec, r, &dst)
			} else {
				ok = DecodeJSON(rec, r, &dst)
			}
			if tc.status == 0 {
				if !ok {
					t.Fatalf("unexpected failure: %s", rec.Body)
				}
				return
			}
			if ok || rec.Code != tc.status {
				t.Fatalf("ok=%v status=%d, want failure %d", ok, rec.Code, tc.status)
			}
			if p := decodeProblem(t, rec); p.Slug() != tc.slug || p.Status != tc.status {
				t.Fatalf("problem %+v", p)
			}
		})
	}
}

func TestCSRF(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	h := CSRF(ok)
	run := func(method, body, contentType string, web bool, auth AuthMethod) int {
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, "/x", strings.NewReader(body))
		} else {
			r = httptest.NewRequest(method, "/x", nil)
		}
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		if web {
			r.Header.Set(HeaderClient, ClientWeb)
		}
		if auth != AuthNone {
			p := &Principal{Kind: PrincipalHuman}
			if auth == AuthBearer {
				p = &Principal{Kind: PrincipalAgent}
			}
			r = r.WithContext(WithPrincipal(r.Context(), p, auth))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	cases := []struct {
		name                string
		method, body, ctype string
		web                 bool
		auth                AuthMethod
		want                int
	}{
		{"GET needs nothing", http.MethodGet, "", "", false, AuthCookie, http.StatusTeapot},
		{"cookie POST without header", http.MethodPost, `{}`, "application/json", false, AuthCookie, http.StatusForbidden},
		{"cookie POST with header", http.MethodPost, `{}`, "application/json", true, AuthCookie, http.StatusTeapot},
		{"anonymous POST without header (login CSRF)", http.MethodPost, `{}`, "application/json", false, AuthNone, http.StatusForbidden},
		{"cookie POST text/plain", http.MethodPost, `{}`, "text/plain", true, AuthCookie, http.StatusForbidden},
		{"cookie POST form-urlencoded", http.MethodPost, `a=b`, "application/x-www-form-urlencoded", true, AuthCookie, http.StatusForbidden},
		{"cookie POST multipart", http.MethodPost, `--x--`, "multipart/form-data; boundary=x", true, AuthCookie, http.StatusTeapot},
		{"cookie POST json with charset", http.MethodPost, `{}`, "application/json; charset=utf-8", true, AuthCookie, http.StatusTeapot},
		{"cookie DELETE bodyless", http.MethodDelete, "", "", true, AuthCookie, http.StatusTeapot},
		{"cookie DELETE bodyless without header", http.MethodDelete, "", "", false, AuthCookie, http.StatusForbidden},
		{"bearer POST without header", http.MethodPost, `{}`, "text/plain", false, AuthBearer, http.StatusTeapot},
	}
	for _, tc := range cases {
		if got := run(tc.method, tc.body, tc.ctype, tc.web, tc.auth); got != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, got, tc.want)
		}
	}
}

type fakeAuth struct{}

func (fakeAuth) AuthenticateSession(_ context.Context, token string) (*Principal, error) {
	switch token {
	case "good":
		return &Principal{Kind: PrincipalHuman, UserID: uuid.New(), Memberships: map[uuid.UUID]domain.TeamRole{}}, nil
	case "boom":
		return nil, errors.New("db down")
	}
	return nil, ErrUnauthenticated
}

func (fakeAuth) AuthenticateAgentToken(_ context.Context, token string) (*Principal, error) {
	if token == "ctm_good" {
		return &Principal{Kind: PrincipalAgent, AgentID: uuid.New()}, nil
	}
	return nil, ErrUnauthenticated
}

func TestAuthenticateAndRouteGroups(t *testing.T) {
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := PrincipalFrom(r.Context())
		kind := "anonymous"
		if p != nil {
			kind = string(p.Kind)
		}
		_, _ = w.Write([]byte(kind))
	})
	auth := Authenticate(fakeAuth{}, false)
	do := func(h http.Handler, cookie, authz string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
		}
		if authz != "" {
			r.Header.Set("Authorization", authz)
		}
		rec := httptest.NewRecorder()
		auth(h).ServeHTTP(rec, r)
		return rec
	}

	if rec := do(echo, "good", ""); rec.Body.String() != "human" {
		t.Fatalf("cookie: %s", rec.Body)
	}
	rec := do(echo, "stale", "")
	if rec.Body.String() != "anonymous" || !strings.Contains(rec.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("stale cookie should be cleared and continue anonymously: %q %q", rec.Body, rec.Header().Get("Set-Cookie"))
	}
	if rec := do(echo, "boom", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("session store error: %d", rec.Code)
	}
	if rec := do(echo, "", "Bearer ctm_good"); rec.Body.String() != "agent" {
		t.Fatalf("bearer: %s", rec.Body)
	}
	if rec := do(echo, "good", "Bearer ctm_bad"); rec.Code != http.StatusUnauthorized || decodeProblem(t, rec).Slug() != ProblemInvalidToken {
		t.Fatalf("a bad bearer must not fall back to the cookie: %d %s", rec.Code, rec.Body)
	}
	if rec := do(echo, "", "Token abc"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("non-bearer scheme: %d", rec.Code)
	}

	groups := []struct {
		name                   string
		mw                     func(http.Handler) http.Handler
		anon, human, agentCode int
		agentSlug, humanSlug   string
	}{
		{"any", RequireAuth, 401, 200, 200, "", ""},
		{"human", RequireHuman, 401, 200, 403, ProblemAgentForbidden, ""},
		{"agent", RequireAgent, 401, 403, 200, "", ProblemAgentOnly},
	}
	for _, g := range groups {
		h := g.mw(echo)
		if rec := do(h, "", ""); rec.Code != g.anon {
			t.Errorf("%s anonymous: %d", g.name, rec.Code)
		}
		rec := do(h, "good", "")
		if rec.Code != g.human || (g.humanSlug != "" && decodeProblem(t, rec).Slug() != g.humanSlug) {
			t.Errorf("%s human: %d %s", g.name, rec.Code, rec.Body)
		}
		rec = do(h, "", "Bearer ctm_good")
		if rec.Code != g.agentCode || (g.agentSlug != "" && decodeProblem(t, rec).Slug() != g.agentSlug) {
			t.Errorf("%s agent: %d %s", g.name, rec.Code, rec.Body)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	type cur struct {
		ID  uuid.UUID `json:"id"`
		Seq int64     `json:"seq"`
	}
	in := cur{ID: uuid.New(), Seq: 42}
	s := EncodeCursor(in)
	if strings.ContainsAny(s, "+/=") {
		t.Fatalf("cursor is not URL-safe: %q", s)
	}
	var out cur
	if err := DecodeCursor(s, &out); err != nil || out != in {
		t.Fatalf("round trip: %+v %v", out, err)
	}
	if err := DecodeCursor("!!!", &out); err == nil {
		t.Fatal("garbage cursor accepted")
	}
	if NextCursor(false, in) != nil || NextCursor(true, in) == nil {
		t.Fatal("NextCursor")
	}
}

func TestValidatorAndProblems(t *testing.T) {
	var v Validator
	v.Length("name", "", 1, 10)
	v.Length("name2", "ééé", 1, 3) // runes, not bytes
	v.Check(false, "x", "bad")
	if !v.HasErrors() || len(v.Errors()) != 2 {
		t.Fatalf("errors: %+v", v.Errors())
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/things?x=1", nil)
	r = r.WithContext(context.WithValue(r.Context(), requestIDKey, "req-1"))
	if !v.Failed(rec, r) {
		t.Fatal("Failed returned false")
	}
	p := decodeProblem(t, rec)
	if rec.Code != 422 || p.Type != ProblemTypePrefix+ProblemValidation || p.Instance != "/api/v1/things" || p.RequestID != "req-1" || len(p.Errors) != 2 {
		t.Fatalf("problem: %d %+v", rec.Code, p)
	}
}
