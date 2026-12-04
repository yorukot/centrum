// Package ctfdtest is an in-process fake CTFd (httptest) that mimics the
// responses of a real CTFd 3.8 for the endpoints Centrum uses: the challenge
// list (locked challenges as anonymised "hidden" placeholders, tags as
// objects), challenge details (signed file URLs), /teams/me (404 in user
// mode, 403 without a team), /users/me, the /me/solves endpoints, /files,
// the HTML form login with a CSRF nonce, token auth that only works with
// Content-Type: application/json, 429 with Retry-After, redirects to /login,
// HTML error pages, and flag attempts (POST /api/v1/challenges/attempt; with
// session auth only with the session's nonce in the CSRF-Token header, which
// HTML pages show in their init script).
//
// Tests mutate the state through the exported methods (they lock).
package ctfdtest

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Challenge is one fake CTFd challenge.
type Challenge struct {
	ID             int
	Name           string
	Category       string
	Description    string
	ConnectionInfo string
	Value          int
	Tags           []string
	Files          []File
	// State is "visible" (default) or "hidden" (not listed, detail 404).
	State string
	// Prerequisites are challenge IDs that must be solved first; until then
	// the challenge is listed as an anonymised "hidden" placeholder.
	Prerequisites []int
	// Flag is the correct flag (exact match); empty accepts nothing.
	Flag string
	// MaxAttempts > 0 refuses attempts after that many wrong ones (403
	// "incorrect", "You have 0 tries remaining", like CTFd).
	MaxAttempts int
}

// Attempt is one flag submission received by the fake.
type Attempt struct {
	ChallengeID int
	Submission  string
	Status      string // the answered data.status
}

// File is a challenge file served at /files/<Location>.
type File struct {
	Location string // "<random>/<name>"
	Content  []byte
}

// Server is the fake CTFd.
type Server struct {
	*httptest.Server

	mu sync.Mutex
	// Mode is "teams" (default) or "users".
	Mode string
	// Token is the valid API token ("" disables token auth).
	Token string
	// Username/Password are the valid form-login credentials.
	Username, Password string
	UserID             int
	TeamID             int
	TeamName           string
	// HasTeam is false for a teams-mode account that has not joined a team.
	HasTeam bool
	// Place is the scoreboard place ("1st"); empty means null.
	Place string
	// NotStarted makes challenge endpoints answer 403 "has not started yet".
	NotStarted bool
	// RateLimitNext answers the next N API requests with 429 and RetryAfter.
	RateLimitNext int
	RetryAfter    string
	// Fail maps a request path to a status answered with an HTML error page.
	Fail map[string]int
	// Delay delays every API response (timeouts).
	Delay time.Duration
	// Paused answers flag attempts with 403 "paused".
	Paused bool
	// RateLimitAttempts answers the next N flag attempts with 429
	// "ratelimited" (after authentication, like CTFd).
	RateLimitAttempts int

	challenges map[int]*Challenge
	solves     map[int]time.Time
	sessions   map[string]*session
	requests   []string
	attempts   []Attempt
	fails      map[int]int
	nextID     int
}

type session struct {
	nonce  string
	authed bool
}

// New starts a fake CTFd in teams mode with token "test-token" and the
// credentials player1 / player-pass.
func New() *Server {
	s := &Server{
		Mode: "teams", Token: "test-token", Username: "player1", Password: "player-pass",
		UserID: 2, TeamID: 1, TeamName: "centrum-team", HasTeam: true, RetryAfter: "1",
		Fail:       map[string]int{},
		challenges: map[int]*Challenge{}, solves: map[int]time.Time{}, sessions: map[string]*session{},
		fails: map[int]int{}, nextID: 1,
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// --- state mutation -----------------------------------------------------------------

// Lock runs fn with the server state locked (for direct field changes).
func (s *Server) Lock(fn func(s *Server)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s)
}

// AddChallenge adds c (ID assigned when zero) and returns its ID.
func (s *Server) AddChallenge(c Challenge) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.ID == 0 {
		c.ID = s.nextID
	}
	if c.ID >= s.nextID {
		s.nextID = c.ID + 1
	}
	if c.State == "" {
		c.State = "visible"
	}
	cp := c
	s.challenges[c.ID] = &cp
	return c.ID
}

// Update changes challenge id with fn.
func (s *Server) Update(id int, fn func(c *Challenge)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.challenges[id]; ok {
		fn(c)
	}
}

// Delete removes a challenge.
func (s *Server) Delete(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.challenges, id)
	delete(s.solves, id)
}

// Solve records a solve of challenge id by the account.
func (s *Server) Solve(id int, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.solves[id] = at.UTC()
}

// Unsolve removes a solve.
func (s *Server) Unsolve(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.solves, id)
}

// Requests returns the request log ("METHOD /path") and clears it.
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.requests
	s.requests = nil
	return out
}

// Attempts returns the flag attempts received so far.
func (s *Server) Attempts() []Attempt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Attempt(nil), s.attempts...)
}

// ExpireSessions logs every form-login session out.
func (s *Server) ExpireSessions() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = map[string]*session{}
}

// NewSessionCookie returns an authenticated session cookie value (session mode).
func (s *Server) NewSessionCookie() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := randHex()
	s.sessions[id] = &session{nonce: randHex(), authed: true}
	return id
}

// Score is the account's score (sum of solved challenge values).
func (s *Server) Score() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scoreLocked()
}

func (s *Server) scoreLocked() int {
	total := 0
	for id := range s.solves {
		if c, ok := s.challenges[id]; ok {
			total += c.Value
		}
	}
	return total
}

func randHex() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// --- HTTP ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeHTML(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprint(w, body)
}

const forbiddenMsg = "You don't have the permission to access the requested resource. It is either read-protected or not readable by the server."

func isJSONRequest(r *http.Request) bool {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return mt == "application/json"
}

// principal resolves token or session auth. It writes the response and returns
// ok=false when the request must stop (invalid token).
func (s *Server) principal(w http.ResponseWriter, r *http.Request) (authed bool, sess *session, ok bool) {
	if auth := r.Header.Get("Authorization"); auth != "" && isJSONRequest(r) {
		typ, tok, _ := strings.Cut(auth, " ")
		if typ != "Token" || s.Token == "" || tok != s.Token {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "Your access token is invalid"})
			return false, nil, false
		}
		return true, nil, true
	}
	if c, err := r.Cookie("session"); err == nil {
		if se, found := s.sessions[c.Value]; found {
			return se.authed, se, true
		}
	}
	return false, nil, true
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, r.Method+" "+r.URL.Path)
	delay := s.Delay
	s.mu.Unlock()
	if delay > 0 && strings.HasPrefix(r.URL.Path, "/api/") {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if status, ok := s.Fail[r.URL.Path]; ok {
		writeHTML(w, status, "<!DOCTYPE html><html><head><title>Error</title></head><body><h1>Internal Server Error</h1></body></html>")
		return
	}
	switch {
	case r.URL.Path == "/login":
		s.serveLogin(w, r)
		return
	case strings.HasPrefix(r.URL.Path, "/files/"):
		s.serveFile(w, r)
		return
	case !strings.HasPrefix(r.URL.Path, "/api/v1/"):
		s.servePage(w, r)
		return
	}

	if s.RateLimitNext > 0 {
		s.RateLimitNext--
		w.Header().Set("Retry-After", s.RetryAfter)
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"message": "Too Many Requests"})
		return
	}
	authed, sess, ok := s.principal(w, r)
	if !ok {
		return
	}
	// CTFd's CSRF check: state-changing requests authenticated by the
	// session (not a token) need the session nonce.
	if r.Method != http.MethodGet && sess != nil && r.Header.Get("CSRF-Token") != sess.nonce {
		writeHTML(w, http.StatusForbidden, "<!DOCTYPE html><html><body><h1>Forbidden</h1></body></html>")
		return
	}
	if !authed {
		if isJSONRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"message": forbiddenMsg})
			return
		}
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.Path+"?"), http.StatusFound)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	switch {
	case path == "/users/me":
		var teamID any
		if s.Mode == "teams" && s.HasTeam {
			teamID = s.TeamID
		}
		writeJSON(w, 200, map[string]any{"success": true, "data": map[string]any{
			"id": s.UserID, "name": s.Username, "email": s.Username + "@ctfd.test", "team_id": teamID,
			"place": s.placeValue(), "score": s.scoreLocked(), "fields": []any{},
		}})
	case path == "/teams/me" || path == "/teams/me/solves":
		if s.Mode != "teams" {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "The requested URL was not found on the server."})
			return
		}
		if !s.HasTeam {
			writeJSON(w, http.StatusForbidden, map[string]any{"message": forbiddenMsg})
			return
		}
		if path == "/teams/me" {
			writeJSON(w, 200, map[string]any{"success": true, "data": map[string]any{
				"id": s.TeamID, "name": s.TeamName, "captain_id": s.UserID, "members": []int{s.UserID},
				"place": s.placeValue(), "score": s.scoreLocked(), "fields": []any{},
			}})
			return
		}
		s.writeSolves(w)
	case path == "/users/me/solves":
		s.writeSolves(w)
	case path == "/challenges/attempt" && r.Method == http.MethodPost:
		if s.challengeGate(w) {
			return
		}
		s.serveAttempt(w, r)
	case path == "/challenges":
		if s.challengeGate(w) {
			return
		}
		s.writeList(w)
	case strings.HasPrefix(path, "/challenges/"):
		if s.challengeGate(w) {
			return
		}
		id, err := strconv.Atoi(strings.TrimPrefix(path, "/challenges/"))
		c, found := s.challenges[id]
		if err != nil || !found || c.State == "hidden" {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "The requested URL was not found on the server."})
			return
		}
		if !s.unlocked(c) {
			writeJSON(w, 200, map[string]any{"success": true, "data": map[string]any{
				"id": c.ID, "type": "hidden", "name": "???", "value": 0, "solves": nil, "solved_by_me": false,
				"category": "???", "tags": []any{}, "template": "", "script": "",
			}})
			return
		}
		s.writeDetail(w, c)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "The requested URL was not found on the server."})
	}
}

// servePage answers HTML pages; like CTFd's themes, the init script carries
// the session's CSRF nonce.
// /challenges needs a logged-in session (otherwise a redirect to /login).
func (s *Server) servePage(w http.ResponseWriter, r *http.Request) {
	nonce, authed := "", false
	if c, err := r.Cookie("session"); err == nil {
		if se, found := s.sessions[c.Value]; found {
			nonce, authed = se.nonce, se.authed
		}
	}
	if r.URL.Path == "/challenges" && !authed {
		http.Redirect(w, r, "/login?next=%2Fchallenges%3F", http.StatusFound)
		return
	}
	writeHTML(w, http.StatusOK, `<!DOCTYPE html><html><head><title>Fake CTFd</title>
<script>var init = {'urlRoot': "", 'csrfNonce': "`+nonce+`"};</script></head><body>index</body></html>`)
}

// serveAttempt implements POST /api/v1/challenges/attempt like CTFd 3.x.
func (s *Server) serveAttempt(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChallengeID json.Number `json:"challenge_id"`
		Submission  *string     `json:"submission"`
	}
	if !isJSONRequest(r) || json.NewDecoder(r.Body).Decode(&in) != nil || in.Submission == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "errors": map[string][]string{"": {"Invalid request"}}})
		return
	}
	id, err := strconv.Atoi(in.ChallengeID.String())
	c, found := s.challenges[id]
	if err != nil || !found || c.State == "hidden" {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "The requested URL was not found on the server."})
		return
	}
	if !s.unlocked(c) {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": forbiddenMsg})
		return
	}
	answer := func(code int, status, message string) {
		s.attempts = append(s.attempts, Attempt{ChallengeID: id, Submission: *in.Submission, Status: status})
		writeJSON(w, code, map[string]any{"success": true, "data": map[string]any{"status": status, "message": message}})
	}
	_, solved := s.solves[id]
	switch {
	case s.Paused:
		answer(http.StatusForbidden, "paused", "Fake CTF is paused")
	case s.RateLimitAttempts > 0:
		s.RateLimitAttempts--
		w.Header().Set("Retry-After", s.RetryAfter)
		answer(http.StatusTooManyRequests, "ratelimited", "You're submitting flags too fast. Slow down.")
	case solved:
		answer(http.StatusOK, "already_solved", "You already solved this")
	case c.MaxAttempts > 0 && s.fails[id] >= c.MaxAttempts:
		answer(http.StatusForbidden, "incorrect", "You have 0 tries remaining")
	case c.Flag != "" && strings.TrimSpace(*in.Submission) == c.Flag:
		s.solves[id] = time.Now().UTC()
		answer(http.StatusOK, "correct", "Correct")
	default:
		s.fails[id]++
		answer(http.StatusOK, "incorrect", "Incorrect")
	}
}

func (s *Server) placeValue() any {
	if s.Place == "" {
		return nil
	}
	return s.Place
}

// challengeGate applies CTF time and team requirements; true when answered.
func (s *Server) challengeGate(w http.ResponseWriter) bool {
	if s.NotStarted {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Fake CTF has not started yet"})
		return true
	}
	if s.Mode == "teams" && !s.HasTeam {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": forbiddenMsg})
		return true
	}
	return false
}

func (s *Server) unlocked(c *Challenge) bool {
	for _, p := range c.Prerequisites {
		if _, ok := s.solves[p]; !ok {
			return false
		}
	}
	return true
}

func (s *Server) sortedIDs() []int {
	ids := make([]int, 0, len(s.challenges))
	for id := range s.challenges {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}

func (s *Server) writeList(w http.ResponseWriter) {
	data := []map[string]any{}
	for _, id := range s.sortedIDs() {
		c := s.challenges[id]
		if c.State == "hidden" {
			continue
		}
		if !s.unlocked(c) {
			data = append(data, map[string]any{"id": c.ID, "type": "hidden", "name": "???", "value": 0,
				"solves": nil, "solved_by_me": false, "category": "???", "tags": []any{}, "template": "", "script": ""})
			continue
		}
		tags := make([]map[string]string, 0, len(c.Tags))
		for _, t := range c.Tags {
			tags = append(tags, map[string]string{"value": t})
		}
		_, solved := s.solves[c.ID]
		data = append(data, map[string]any{
			"id": c.ID, "type": "standard", "name": c.Name, "value": c.Value, "position": 0,
			"solves": boolToInt(solved), "solved_by_me": solved, "category": c.Category, "tags": tags,
			"template": "/plugins/challenges/assets/view.html", "script": "/plugins/challenges/assets/view.js",
		})
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": data})
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Server) writeDetail(w http.ResponseWriter, c *Challenge) {
	files := make([]string, 0, len(c.Files))
	for _, f := range c.Files {
		// A fresh signed token on every request, like CTFd.
		files = append(files, "/files/"+f.Location+"?token="+randHex())
	}
	tags := c.Tags
	if tags == nil {
		tags = []string{}
	}
	_, solved := s.solves[c.ID]
	writeJSON(w, 200, map[string]any{"success": true, "data": map[string]any{
		"id": c.ID, "name": c.Name, "value": c.Value, "description": c.Description, "attribution": nil,
		"connection_info": c.ConnectionInfo, "next_id": nil, "category": c.Category, "state": c.State,
		"max_attempts": 0, "position": 0, "logic": "any", "function": "static", "type": "standard",
		"solves": boolToInt(solved), "solved_by_me": solved, "attempts": 0, "files": files, "tags": tags,
		"hints": []any{}, "rating": nil, "view": "<div>rendered</div>",
	}})
}

func (s *Server) writeSolves(w http.ResponseWriter) {
	ids := make([]int, 0, len(s.solves))
	for id := range s.solves {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	data := []map[string]any{}
	for i, id := range ids {
		c := s.challenges[id]
		name, value, cat := "", 0, ""
		if c != nil {
			name, value, cat = c.Name, c.Value, c.Category
		}
		data = append(data, map[string]any{
			"id": i + 1, "challenge_id": id, "type": "correct",
			"challenge": map[string]any{"id": id, "name": name, "value": value, "category": cat},
			"date":      s.solves[id].Format("2006-01-02T15:04:05.000000+00:00"),
			"user":      map[string]any{"id": s.UserID, "name": s.Username},
		})
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": data, "meta": map[string]any{"count": len(data)}})
}

func (s *Server) serveFile(w http.ResponseWriter, r *http.Request) {
	loc := strings.TrimPrefix(r.URL.Path, "/files/")
	var file *File
	for _, c := range s.challenges {
		for i := range c.Files {
			if c.Files[i].Location == loc {
				file = &c.Files[i]
			}
		}
	}
	if file == nil {
		writeHTML(w, http.StatusNotFound, "<h1>Not Found</h1>")
		return
	}
	authed, _, ok := s.principal(w, r)
	if !ok {
		return
	}
	if !authed && r.URL.Query().Get("token") == "" {
		writeHTML(w, http.StatusForbidden, "<h1>Forbidden</h1>")
		return
	}
	name := loc[strings.LastIndex(loc, "/")+1:]
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename="+name)
	w.Header().Set("Content-Length", strconv.Itoa(len(file.Content)))
	_, _ = w.Write(file.Content)
}

func (s *Server) serveLogin(w http.ResponseWriter, r *http.Request) {
	var sess *session
	if c, err := r.Cookie("session"); err == nil {
		sess = s.sessions[c.Value]
	}
	if r.Method == http.MethodGet {
		if sess == nil {
			id := randHex()
			sess = &session{nonce: randHex()}
			s.sessions[id] = sess
			http.SetCookie(w, &http.Cookie{Name: "session", Value: id, Path: "/", HttpOnly: true})
		}
		writeHTML(w, http.StatusOK, `<!DOCTYPE html><html><head><script>var init = {'urlRoot': "", 'csrfNonce': "`+sess.nonce+`"};</script></head>
<body><form method="post" accept-charset="utf-8">
<input class="form-control" id="name" name="name" required type="text" value="">
<input class="form-control" id="password" name="password" required type="password" value="">
<input id="nonce" name="nonce" type="hidden" value="`+sess.nonce+`">
<input class="btn btn-block btn-primary w-100" id="_submit" name="_submit" type="submit" value="Submit">
</form></body></html>`)
		return
	}
	if err := r.ParseForm(); err != nil || sess == nil || r.PostForm.Get("nonce") != sess.nonce {
		writeHTML(w, http.StatusForbidden, "<h1>Forbidden</h1><p>CSRF</p>")
		return
	}
	if r.PostForm.Get("name") != s.Username || r.PostForm.Get("password") != s.Password {
		writeHTML(w, http.StatusOK, `<html><body><div class="alert alert-danger">Your username or password is incorrect</div></body></html>`)
		return
	}
	// session.regenerate(): a new authenticated session.
	id := randHex()
	s.sessions[id] = &session{nonce: randHex(), authed: true}
	http.SetCookie(w, &http.Cookie{Name: "session", Value: id, Path: "/", HttpOnly: true})
	http.Redirect(w, r, "/challenges", http.StatusFound)
}

// SeedDefault adds the standard test challenges and returns their IDs by name:
// web-warmup (web 100, file readme.txt), heap-of-trouble (pwn 450, file
// chall.bin, connection info), rev-me (reverse 300), secret-crypto (crypto
// 200, hidden) and locked-misc (misc 150, requires web-warmup).
func (s *Server) SeedDefault() map[string]int {
	ids := map[string]int{}
	ids["web-warmup"] = s.AddChallenge(Challenge{Name: "web-warmup", Category: "web", Value: 100,
		Description: "Find the flag on the **warm-up** page.", ConnectionInfo: "http://web.ctfd.test:8080",
		Tags: []string{"easy"}, Files: []File{{Location: "d34deee0f98a0ecb/readme.txt", Content: []byte("Read me first.")}}})
	ids["heap-of-trouble"] = s.AddChallenge(Challenge{Name: "heap-of-trouble", Category: "pwn", Value: 450,
		Description: "Our note-taking service is *totally* safe.", ConnectionInfo: "nc pwn.ctfd.test 1337",
		Tags: []string{"heap", "glibc"}, Files: []File{{Location: "703e2ba7853efdc2/chall.bin", Content: []byte("\x7fELF fake binary")}}})
	ids["rev-me"] = s.AddChallenge(Challenge{Name: "rev-me", Category: "reverse", Value: 300, Description: "Reverse the custom VM."})
	ids["secret-crypto"] = s.AddChallenge(Challenge{Name: "secret-crypto", Category: "crypto", Value: 200, Description: "Released later.", State: "hidden"})
	ids["locked-misc"] = s.AddChallenge(Challenge{Name: "locked-misc", Category: "misc", Value: 150, Description: "Unlocked after web-warmup.",
		Prerequisites: []int{ids["web-warmup"]}})
	return ids
}
