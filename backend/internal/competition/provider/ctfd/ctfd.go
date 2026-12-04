// Package ctfd is the CTFd adapter.
//
// Authentication modes (competition_integrations.auth_mode):
//
//   - token:    "Authorization: Token <token>" (CTFd only honours it together
//     with "Content-Type: application/json", which every request sends).
//   - session:  the participant's "session" cookie, pasted from the browser.
//   - password: best-effort form login (GET /login, scrape the CSRF nonce,
//     POST the form, keep the cookie jar); re-login once on 401/redirect.
//   - none:     anonymous access to public instances (no solve status).
//
// Endpoints: /api/v1/challenges (list: no descriptions; locked challenges
// appear as type "hidden" placeholders), /api/v1/challenges/:id (details,
// files with signed ?token= URLs), /api/v1/teams/me with fallback to
// /api/v1/users/me in user mode, and the matching /me/solves. 429 responses
// honour Retry-After (short waits inline, long ones are returned), 5xx and
// network errors are retried briefly, redirects to /login and non-JSON (HTML)
// responses become typed errors.
package ctfd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/domain"
)

func init() { provider.Register(domain.ProviderCTFd, New) }

// Account modes.
const (
	ModeTeams = "teams"
	ModeUsers = "users"
	ModeAuto  = "auto"
)

// Adapter talks to one CTFd instance. It is safe for concurrent use.
type Adapter struct {
	cfg        provider.Config
	base       *url.URL
	api        *http.Client
	noRedirect *http.Client
	limiter    *rate.Limiter
	userAgent  string

	loginMu  sync.Mutex
	loggedIn bool

	mode   atomic.Value // string: detected account mode ("teams"/"users")
	noTeam atomic.Bool  // teams mode but the account has no team
}

// New builds a CTFd adapter.
func New(cfg provider.Config) (provider.CompetitionProvider, error) {
	return NewAdapter(cfg)
}

// NewAdapter is New returning the concrete type (tests).
func NewAdapter(cfg provider.Config) (*Adapter, error) {
	base, err := ParseBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	switch cfg.AuthMode {
	case domain.AuthModeNone, "":
		cfg.AuthMode = domain.AuthModeNone
	case domain.AuthModeToken:
		if cfg.Credentials.Token == "" {
			return nil, provider.Errorf(provider.ErrAuth, "auth mode token needs a token")
		}
	case domain.AuthModeSession:
		if cfg.Credentials.SessionCookie == "" {
			return nil, provider.Errorf(provider.ErrAuth, "auth mode session needs a session cookie")
		}
	case domain.AuthModePassword:
		if cfg.Credentials.Username == "" || cfg.Credentials.Password == "" {
			return nil, provider.Errorf(provider.ErrAuth, "auth mode password needs a username and a password")
		}
	default:
		return nil, provider.Errorf(provider.ErrUnsupported, "unknown auth mode %q", cfg.AuthMode)
	}
	switch cfg.UserMode {
	case "", ModeAuto:
		cfg.UserMode = ModeAuto
	case ModeTeams, ModeUsers:
	default:
		return nil, provider.Errorf(provider.ErrUnsupported, "unknown user mode %q", cfg.UserMode)
	}
	api, noRedirect, jar, err := newHTTPClients(cfg, base)
	if err != nil {
		return nil, err
	}
	if cfg.AuthMode == domain.AuthModeSession {
		jar.SetCookies(base, sessionCookies(cfg.Credentials.SessionCookie))
	}
	rps := cfg.RequestsPerSecond
	if rps <= 0 {
		rps = 10
	}
	ua := cfg.UserAgent
	if ua == "" {
		ua = "Centrum/" + config.Version + " (+competition sync)"
	}
	a := &Adapter{
		cfg: cfg, base: base, api: api, noRedirect: noRedirect,
		limiter: rate.NewLimiter(rate.Limit(rps), int(rps)+1), userAgent: ua,
	}
	return a, nil
}

// ParseBaseURL validates and normalises a CTFd base URL (http/https, no query
// or fragment, no trailing slash).
func ParseBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, provider.Errorf(provider.ErrBadResponse, "the base URL must be an absolute http(s) URL")
	}
	if u.User != nil {
		return nil, provider.Errorf(provider.ErrBadResponse, "the base URL must not contain credentials")
	}
	u.RawQuery, u.Fragment, u.RawFragment = "", "", ""
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u, nil
}

// sessionCookies accepts a bare cookie value or "name=value; other=value".
func sessionCookies(raw string) []*http.Cookie {
	raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "Cookie:"))
	if !strings.Contains(raw, "=") {
		return []*http.Cookie{{Name: "session", Value: raw}}
	}
	cookies, err := http.ParseCookie(raw)
	if err != nil || len(cookies) == 0 {
		return []*http.Cookie{{Name: "session", Value: raw}}
	}
	return cookies
}

// --- wire shapes ------------------------------------------------------------------

type challengeJSON struct {
	ID             json.Number       `json:"id"`
	Type           string            `json:"type"`
	Name           string            `json:"name"`
	Value          *json.Number      `json:"value"`
	Category       string            `json:"category"`
	Tags           json.RawMessage   `json:"tags"`
	Solves         *int              `json:"solves"`
	SolvedByMe     *bool             `json:"solved_by_me"`
	Description    *string           `json:"description"`
	ConnectionInfo *string           `json:"connection_info"`
	Attribution    *string           `json:"attribution"`
	Files          []string          `json:"files"`
	State          string            `json:"state"`
	MaxAttempts    *int              `json:"max_attempts"`
	Attempts       *int              `json:"attempts"`
	Function       string            `json:"function"`
	Position       *int              `json:"position"`
	Hints          []json.RawMessage `json:"hints"`
}

type accountJSON struct {
	ID        json.Number       `json:"id"`
	Name      string            `json:"name"`
	TeamID    *json.Number      `json:"team_id"`
	Score     *json.Number      `json:"score"`
	Place     *string           `json:"place"`
	Members   []json.RawMessage `json:"members"`
	BracketID *json.Number      `json:"bracket_id"`
}

type solveJSON struct {
	ChallengeID *json.Number `json:"challenge_id"`
	Challenge   *struct {
		ID json.Number `json:"id"`
	} `json:"challenge"`
	Date string `json:"date"`
	Type string `json:"type"`
}

// parseTags accepts ["a", "b"] and [{"value": "a"}, ...].
func parseTags(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		var s string
		if json.Unmarshal(it, &s) == nil {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
			continue
		}
		var obj struct {
			Value string `json:"value"`
		}
		if json.Unmarshal(it, &obj) == nil {
			if v := strings.TrimSpace(obj.Value); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

func numberToInt32(n *json.Number) int32 {
	if n == nil {
		return 0
	}
	if i, err := n.Int64(); err == nil {
		return clampInt32(i)
	}
	if f, err := n.Float64(); err == nil {
		if f < 0 {
			return clampInt32(int64(f - 0.5))
		}
		return clampInt32(int64(f + 0.5))
	}
	return 0
}

func clampInt32(i int64) int32 {
	const maxI, minI = 1<<31 - 1, -1 << 31
	if i > maxI {
		return maxI
	}
	if i < minI {
		return minI
	}
	return int32(i)
}

var placeRe = regexp.MustCompile(`\d+`)

// parsePlace turns "1st", "22nd" or 3 into a rank.
func parsePlace(p *string) *int32 {
	if p == nil {
		return nil
	}
	m := placeRe.FindString(*p)
	if m == "" {
		return nil
	}
	n, err := strconv.ParseInt(m, 10, 32)
	if err != nil || n <= 0 {
		return nil
	}
	r := int32(n)
	return &r
}

func (a *Adapter) toInfo(c challengeJSON) provider.ChallengeInfo {
	id := c.ID.String()
	info := provider.ChallengeInfo{
		ExternalID: id,
		Name:       strings.TrimSpace(c.Name),
		Category:   strings.TrimSpace(c.Category),
		Points:     numberToInt32(c.Value),
		Tags:       parseTags(c.Tags),
		SolveCount: c.Solves,
		Locked:     c.Type == "hidden",
		Metadata:   map[string]any{},
	}
	if info.Name == "" {
		info.Name = "Challenge " + id
	}
	if len([]rune(info.Name)) > 200 {
		info.Name = string([]rune(info.Name)[:200])
	}
	if info.Category == "" {
		info.Category = provider.DefaultCategory
	}
	if len([]rune(info.Category)) > 100 {
		info.Category = string([]rune(info.Category)[:100])
	}
	// solved_by_me is meaningless for anonymous access.
	if a.cfg.AuthMode != domain.AuthModeNone {
		info.Solved = c.SolvedByMe
	}
	if c.Type != "" {
		info.Metadata["type"] = c.Type
	}
	if c.Solves != nil {
		info.Metadata["solves"] = *c.Solves
	}
	if c.State != "" {
		info.Metadata["state"] = c.State
	}
	if c.Function != "" {
		info.Metadata["function"] = c.Function
	}
	if c.MaxAttempts != nil {
		info.Metadata["max_attempts"] = *c.MaxAttempts
	}
	if c.Attempts != nil {
		info.Metadata["attempts"] = *c.Attempts
	}
	if c.Attribution != nil && *c.Attribution != "" {
		info.Metadata["attribution"] = *c.Attribution
	}
	if c.Hints != nil {
		info.Metadata["hint_count"] = len(c.Hints)
	}
	return info
}

// --- provider.CompetitionProvider -------------------------------------------------------

// GetCompetition fetches the scored account (team, or user in user mode).
// For anonymous access it only checks that the instance answers like CTFd.
func (a *Adapter) GetCompetition(ctx context.Context) (provider.CompetitionInfo, error) {
	info := provider.CompetitionInfo{Metadata: map[string]any{"provider": "ctfd"}}
	if a.cfg.AuthMode == domain.AuthModeNone {
		err := a.getJSON(ctx, "/api/v1/challenges", nil)
		if pe := provider.AsError(err); pe != nil && pe.Kind == provider.ErrForbidden && !strings.Contains(pe.Message, "requires an account") {
			// Reachable CTFd that is not running right now ("has not started yet").
			info.Metadata["notice"] = pe.Message
			return info, nil
		}
		return info, err
	}

	var user accountJSON
	if err := a.getJSON(ctx, "/api/v1/users/me", &user); err != nil {
		return info, err
	}
	info.UserName = user.Name
	info.Metadata["user_id"] = user.ID.String()
	info.Metadata["user_name"] = user.Name

	configured := a.cfg.UserMode
	mode := ""
	if configured != ModeAuto {
		mode = configured
	}
	if mode == "" || mode == ModeTeams {
		// /teams/me answers 404 in user mode and 403 for an account without a
		// team in teams mode.
		var team accountJSON
		err := a.getJSON(ctx, "/api/v1/teams/me", &team)
		switch kind := provider.KindOf(err); {
		case err == nil && team.ID.String() != "":
			a.mode.Store(ModeTeams)
			a.noTeam.Store(false)
			info.AccountMode = ModeTeams
			info.AccountID = team.ID.String()
			info.AccountName = team.Name
			info.Score = scorePtr(team.Score)
			info.Rank = parsePlace(team.Place)
			info.Metadata["account_mode"] = ModeTeams
			info.Metadata["team_id"] = team.ID.String()
			info.Metadata["team_name"] = team.Name
			if team.Members != nil {
				info.Metadata["team_size"] = len(team.Members)
			}
			return info, nil
		case kind == provider.ErrForbidden:
			a.mode.Store(ModeTeams)
			a.noTeam.Store(true)
			info.AccountMode = ModeTeams
			info.Metadata["account_mode"] = ModeTeams
			info.Metadata["warning"] = "the CTFd account has not joined a team"
			return info, nil
		case err == nil || kind == provider.ErrNotFound:
			if mode == ModeTeams {
				return info, provider.Errorf(provider.ErrBadResponse, "CTFd does not run in teams mode; set the integration's user_mode to users or auto")
			}
		default:
			return info, err
		}
	}
	a.mode.Store(ModeUsers)
	a.noTeam.Store(false)
	info.AccountMode = ModeUsers
	info.AccountID = user.ID.String()
	info.AccountName = user.Name
	info.Score = scorePtr(user.Score)
	info.Rank = parsePlace(user.Place)
	info.Metadata["account_mode"] = ModeUsers
	return info, nil
}

func scorePtr(n *json.Number) *int32 {
	if n == nil {
		return nil
	}
	v := numberToInt32(n)
	return &v
}

// ListChallenges lists the visible challenges (locked ones as placeholders).
func (a *Adapter) ListChallenges(ctx context.Context) ([]provider.ChallengeInfo, error) {
	var rows []challengeJSON
	if err := a.getJSON(ctx, "/api/v1/challenges", &rows); err != nil {
		return nil, err
	}
	out := make([]provider.ChallengeInfo, 0, len(rows))
	for _, r := range rows {
		if r.ID.String() == "" {
			continue
		}
		out = append(out, a.toInfo(r))
	}
	return out, nil
}

// GetChallenge fetches one challenge with description, connection info and files.
func (a *Adapter) GetChallenge(ctx context.Context, externalID string) (provider.ChallengeDetails, error) {
	if _, err := strconv.ParseUint(externalID, 10, 64); err != nil {
		return provider.ChallengeDetails{}, provider.Errorf(provider.ErrNotFound, "invalid CTFd challenge ID")
	}
	var c challengeJSON
	if err := a.getJSON(ctx, "/api/v1/challenges/"+externalID, &c); err != nil {
		return provider.ChallengeDetails{}, err
	}
	if c.ID.String() == "" {
		c.ID = json.Number(externalID)
	}
	d := provider.ChallengeDetails{ChallengeInfo: a.toInfo(c)}
	if c.Description != nil {
		d.Description = *c.Description
	}
	if c.ConnectionInfo != nil {
		d.ConnectionInfo = strings.TrimSpace(*c.ConnectionInfo)
	}
	d.Files = make([]provider.FileRef, 0, len(c.Files))
	seen := map[string]bool{}
	for _, f := range c.Files {
		ref, ok := a.fileRef(f)
		if !ok || seen[ref.ExternalID] {
			continue
		}
		seen[ref.ExternalID] = true
		d.Files = append(d.Files, ref)
	}
	return d, nil
}

// fileRef turns a CTFd file URL ("/files/<random>/<name>?token=...") into a
// FileRef whose ExternalID is the path without the signed query string. Only
// relative URLs and URLs on the provider's origin are accepted (CTFd redirects
// to external storage itself).
func (a *Adapter) fileRef(raw string) (provider.FileRef, bool) {
	u, err := a.base.Parse(raw)
	if err != nil || u.Path == "" || !a.sameHost(u) {
		return provider.FileRef{}, false
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") && strings.HasPrefix(raw, "/") && a.base.Path != "" && !strings.HasPrefix(u.Path, a.base.Path+"/") {
		// Root-relative path of an instance served under a prefix.
		u.Path = a.base.Path + u.Path
	}
	name := path.Base(u.Path)
	if name == "." || name == "/" || name == "" {
		name = "file"
	}
	if len([]rune(name)) > 255 {
		name = string([]rune(name)[:255])
	}
	return provider.FileRef{ExternalID: u.Path, Name: name, URL: u.String(), Size: -1}, true
}

// ListSolvedChallenges returns the account's solves (team solves in teams mode).
func (a *Adapter) ListSolvedChallenges(ctx context.Context) ([]provider.SolveInfo, error) {
	if a.cfg.AuthMode == domain.AuthModeNone {
		return nil, provider.Errorf(provider.ErrUnsupported, "solve status needs an authenticated CTFd account")
	}
	mode, _ := a.mode.Load().(string)
	if mode == "" {
		if _, err := a.GetCompetition(ctx); err != nil {
			return nil, err
		}
		mode, _ = a.mode.Load().(string)
	}
	var rows []solveJSON
	var err error
	if mode == ModeTeams {
		if a.noTeam.Load() {
			return []provider.SolveInfo{}, nil
		}
		err = a.getJSON(ctx, "/api/v1/teams/me/solves", &rows)
	} else {
		err = a.getJSON(ctx, "/api/v1/users/me/solves", &rows)
	}
	if err != nil {
		return nil, err
	}
	out := make([]provider.SolveInfo, 0, len(rows))
	for _, r := range rows {
		if r.Type != "" && r.Type != "correct" {
			continue
		}
		id := ""
		switch {
		case r.ChallengeID != nil:
			id = r.ChallengeID.String()
		case r.Challenge != nil:
			id = r.Challenge.ID.String()
		}
		if id == "" {
			continue
		}
		s := provider.SolveInfo{ExternalID: id}
		if t, ok := parseTime(r.Date); ok {
			s.SolvedAt = &t
		}
		out = append(out, s)
	}
	return out, nil
}

func parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999", "2006-01-02 15:04:05.999999"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// OpenFile downloads a challenge file with the adapter's credentials.
func (a *Adapter) OpenFile(ctx context.Context, ref provider.FileRef) (io.ReadCloser, provider.FileMeta, error) {
	meta := provider.FileMeta{Size: -1}
	u, err := a.base.Parse(ref.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, meta, provider.Errorf(provider.ErrBadResponse, "invalid file URL")
	}
	if !a.sameHost(u) {
		// Redirects from the provider may lead elsewhere; the first request
		// always goes to the provider itself.
		return nil, meta, provider.Errorf(provider.ErrBadResponse, "the file URL is not on the provider's host")
	}
	if err := a.ensureLogin(ctx); err != nil {
		return nil, meta, err
	}
	if err := a.limiter.Wait(ctx); err != nil {
		return nil, meta, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, meta, provider.Errorf(provider.ErrBadResponse, "invalid file URL")
	}
	a.decorate(req, false)
	resp, err := a.api.Do(req)
	if err != nil {
		return nil, meta, transportError(ctx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if perr := a.statusError(resp, body); perr != nil {
			return nil, meta, perr
		}
		return nil, meta, provider.Errorf(provider.ErrBadResponse, "unexpected status %d", resp.StatusCode)
	}
	meta.Size = resp.ContentLength
	meta.ContentType = resp.Header.Get("Content-Type")
	return resp.Body, meta, nil
}

// String describes the adapter (logs).
func (a *Adapter) String() string {
	return fmt.Sprintf("ctfd(%s, auth=%s)", a.base.Redacted(), a.cfg.AuthMode)
}
