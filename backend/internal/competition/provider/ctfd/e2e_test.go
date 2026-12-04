package ctfd_test

// End-to-end tests against a real CTFd seeded by scripts/dev-ctfd.sh:
//
//	eval "$(scripts/dev-ctfd.sh env)"
//	cd backend && CENTRUM_CTFD_E2E_URL=$CENTRUM_CTFD_URL go test -count=1 -run E2E -v ./internal/competition/provider/ctfd/
//
// The mutating steps (release a hidden challenge, change points and the
// description, solve a challenge) need CENTRUM_CTFD_ADMIN_TOKEN and restore
// the instance afterwards. Pre-existing solves are tolerated.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd"
	"github.com/yorukot/centrum/backend/internal/domain"
)

// E2E is the real-CTFd environment (skips when not configured).
type E2E struct {
	URL, Token, AdminToken, Username, Password string
}

func e2eEnv(t *testing.T) E2E {
	t.Helper()
	e := E2E{
		URL: strings.TrimRight(os.Getenv("CENTRUM_CTFD_E2E_URL"), "/"), Token: os.Getenv("CENTRUM_CTFD_TOKEN"),
		AdminToken: os.Getenv("CENTRUM_CTFD_ADMIN_TOKEN"), Username: os.Getenv("CENTRUM_CTFD_USERNAME"),
		Password: os.Getenv("CENTRUM_CTFD_PASSWORD"),
	}
	if e.URL == "" {
		t.Skip("CENTRUM_CTFD_E2E_URL is not set; see scripts/dev-ctfd.sh")
	}
	if e.Token == "" {
		t.Skip("CENTRUM_CTFD_TOKEN is not set; see scripts/dev-ctfd.sh")
	}
	return e
}

// api calls the CTFd API with a token (admin helpers).
func (e E2E) api(t *testing.T, token, method, path string, body any) map[string]any {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.URL+"/api/v1"+path, rdr)
	req.Header.Set("Authorization", "Token "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode >= 300 {
		t.Fatalf("%s %s: HTTP %d %v", method, path, resp.StatusCode, out)
	}
	return out
}

func (e E2E) adapter(t *testing.T, mode domain.IntegrationAuthMode, creds provider.Credentials) provider.CompetitionProvider {
	t.Helper()
	p, err := provider.New(domain.ProviderCTFd, provider.Config{Network: loopbackOK, BaseURL: e.URL, AuthMode: mode, Credentials: creds, VerifyTLS: true})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func fetch(t *testing.T, p provider.CompetitionProvider) (provider.Snapshot, map[string]provider.ChallengeDetails) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	snap, err := provider.Fetch(ctx, p, provider.FetchOptions{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	by := map[string]provider.ChallengeDetails{}
	for _, c := range snap.Challenges {
		by[c.Name] = c
	}
	return snap, by
}

func TestE2ETokenMode(t *testing.T) {
	e := e2eEnv(t)
	p := e.adapter(t, domain.AuthModeToken, provider.Credentials{Token: e.Token})
	info, err := p.GetCompetition(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.AccountMode != ctfd.ModeTeams || info.AccountName == "" || info.Score == nil {
		t.Fatalf("competition info = %+v", info)
	}
	if team := os.Getenv("CENTRUM_CTFD_TEAM"); team != "" && info.AccountName != team {
		t.Errorf("account name = %q, want %q", info.AccountName, team)
	}

	snap, by := fetch(t, p)
	if _, ok := by["secret-crypto"]; ok {
		t.Error("hidden challenge listed")
	}
	web, ok := by["web-warmup"]
	if !ok || web.Category != "web" || web.Points != 100 || web.ConnectionInfo == "" || !strings.Contains(web.Description, "warm") ||
		len(web.Files) != 1 || web.Files[0].Name != "readme.txt" || strings.Contains(web.Files[0].ExternalID, "token=") {
		t.Fatalf("web-warmup = %+v", web)
	}
	heap := by["heap-of-trouble"]
	if heap.Points != 450 || !strings.Contains(strings.Join(heap.Tags, ","), "glibc") || heap.ConnectionInfo != "nc pwn.ctfd.test 1337" {
		t.Fatalf("heap-of-trouble = %+v", heap)
	}
	if _, ok := by["rev-me"]; !ok {
		t.Fatal("rev-me missing")
	}
	if !snap.SolvesKnown {
		t.Fatal("solves unknown in token mode")
	}
	_, webSolved := snap.Solves[web.ExternalID]
	if _, unlocked := by["locked-misc"]; unlocked != webSolved || (!unlocked && snap.Locked != 1) {
		t.Errorf("locked-misc: unlocked=%v, web-warmup solved=%v, locked=%d", unlocked, webSolved, snap.Locked)
	}

	// Files download with the token; the signed query string is not needed.
	rc, _, err := p.OpenFile(context.Background(), provider.FileRef{URL: web.Files[0].ExternalID, ExternalID: web.Files[0].ExternalID})
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if len(b) == 0 {
		t.Fatal("empty file")
	}

	// Invalid token.
	bad := e.adapter(t, domain.AuthModeToken, provider.Credentials{Token: "ctfd_invalid"})
	if _, err := bad.GetCompetition(context.Background()); provider.KindOf(err) != provider.ErrAuth {
		t.Fatalf("invalid token: %v", err)
	}
	// Anonymous access to a private instance.
	anon := e.adapter(t, domain.AuthModeNone, provider.Credentials{})
	if _, err := anon.GetCompetition(context.Background()); provider.KindOf(err) != provider.ErrForbidden {
		t.Fatalf("anonymous: %v", err)
	}
}

func TestE2EPasswordAndSessionModes(t *testing.T) {
	e := e2eEnv(t)
	if e.Username == "" || e.Password == "" {
		t.Skip("CENTRUM_CTFD_USERNAME/PASSWORD are not set")
	}
	p := e.adapter(t, domain.AuthModePassword, provider.Credentials{Username: e.Username, Password: e.Password})
	_, by := fetch(t, p)
	if _, ok := by["web-warmup"]; !ok {
		t.Fatalf("password mode challenges = %v", by)
	}
	wrong := e.adapter(t, domain.AuthModePassword, provider.Credentials{Username: e.Username, Password: "wrong-password"})
	if _, err := wrong.GetCompetition(context.Background()); provider.KindOf(err) != provider.ErrAuth {
		t.Fatalf("wrong password: %v", err)
	}

	// Session mode with a cookie from a browser-like login.
	cookie := loginCookie(t, e)
	s := e.adapter(t, domain.AuthModeSession, provider.Credentials{SessionCookie: cookie})
	info, err := s.GetCompetition(context.Background())
	if err != nil || info.AccountMode != ctfd.ModeTeams {
		t.Fatalf("session mode: %+v %v", info, err)
	}
	expired := e.adapter(t, domain.AuthModeSession, provider.Credentials{SessionCookie: "invalid-session"})
	if _, err := expired.GetCompetition(context.Background()); provider.KindOf(err) != provider.ErrAuth && provider.KindOf(err) != provider.ErrForbidden {
		t.Fatalf("invalid session: %v", err)
	}
}

var nonceRe = regexp.MustCompile(`name="nonce"(?:[^>]*?)value="([^"]+)"`)

func loginCookie(t *testing.T, e E2E) string {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(e.URL + "/login")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	m := nonceRe.FindSubmatch(page)
	if m == nil {
		t.Fatal("no login nonce")
	}
	resp, err = c.PostForm(e.URL+"/login", url.Values{"name": {e.Username}, "password": {e.Password}, "nonce": {string(m[1])}, "_submit": {"Submit"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	u, _ := url.Parse(e.URL)
	for _, ck := range jar.Cookies(u) {
		if ck.Name == "session" {
			return ck.Value
		}
	}
	t.Fatal("no session cookie after login")
	return ""
}

func TestE2EProviderChanges(t *testing.T) {
	e := e2eEnv(t)
	if e.AdminToken == "" {
		t.Skip("CENTRUM_CTFD_ADMIN_TOKEN is not set")
	}
	ids := map[string]int{}
	for _, c := range e.api(t, e.AdminToken, http.MethodGet, "/challenges?view=admin", nil)["data"].([]any) {
		m := c.(map[string]any)
		ids[m["name"].(string)] = int(m["id"].(float64))
	}
	web, secret := ids["web-warmup"], ids["secret-crypto"]
	if web == 0 || secret == 0 {
		t.Fatalf("seed challenges not found: %v", ids)
	}
	detail := e.api(t, e.AdminToken, http.MethodGet, fmt.Sprintf("/challenges/%d", web), nil)["data"].(map[string]any)
	origValue, origDesc := detail["value"], detail["description"]
	solvedBefore := false
	for _, s := range e.api(t, e.Token, http.MethodGet, "/teams/me/solves", nil)["data"].([]any) {
		if int(s.(map[string]any)["challenge_id"].(float64)) == web {
			solvedBefore = true
		}
	}

	t.Cleanup(func() {
		e.api(t, e.AdminToken, http.MethodPatch, fmt.Sprintf("/challenges/%d", secret), map[string]any{"state": "hidden"})
		e.api(t, e.AdminToken, http.MethodPatch, fmt.Sprintf("/challenges/%d", web), map[string]any{"value": origValue, "description": origDesc})
		if !solvedBefore {
			for _, s := range e.api(t, e.AdminToken, http.MethodGet, fmt.Sprintf("/submissions?challenge_id=%d&type=correct", web), nil)["data"].([]any) {
				e.api(t, e.AdminToken, http.MethodDelete, fmt.Sprintf("/submissions/%d", int(s.(map[string]any)["id"].(float64))), nil)
			}
		}
	})

	p := e.adapter(t, domain.AuthModeToken, provider.Credentials{Token: e.Token})
	e.api(t, e.AdminToken, http.MethodPatch, fmt.Sprintf("/challenges/%d", secret), map[string]any{"state": "visible"})
	e.api(t, e.AdminToken, http.MethodPatch, fmt.Sprintf("/challenges/%d", web), map[string]any{"value": 125, "description": "Changed by the e2e test."})
	if !solvedBefore {
		res := e.api(t, e.Token, http.MethodPost, "/challenges/attempt", map[string]any{"challenge_id": web, "submission": "flag{web-warmup}"})
		if st := res["data"].(map[string]any)["status"]; st != "correct" {
			t.Fatalf("flag submission: %v", res)
		}
	}
	snap, by := fetch(t, p)
	if c, ok := by["secret-crypto"]; !ok || c.Points != 200 {
		t.Fatalf("released challenge = %+v", c)
	}
	w := by["web-warmup"]
	if w.Points != 125 || w.Description != "Changed by the e2e test." {
		t.Fatalf("changed challenge = %+v", w)
	}
	at, solved := snap.Solves[w.ExternalID]
	if !solved || at == nil || time.Since(*at) > 24*time.Hour && !solvedBefore {
		t.Fatalf("solve = %v %v", solved, at)
	}
	if _, ok := by["locked-misc"]; !ok || snap.Locked != 0 {
		t.Fatalf("locked-misc not unlocked after solving its prerequisite (locked=%d)", snap.Locked)
	}
	info, err := p.GetCompetition(context.Background())
	if err != nil || info.Score == nil || *info.Score < 125 || info.Rank == nil {
		t.Fatalf("standing = %+v %v", info, err)
	}
}
