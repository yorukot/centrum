// Package challenge implements challenge list rows, challenge detail, local
// (manual) challenge creation and challenge updates. LoadSummaries is shared
// with the competition overview.
package challenge

import (
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/flags"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// Register mounts the challenge endpoints.
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Any.Get("/competitions/{competitionId}/challenges", h.list)      // listChallenges
	rt.Human.Post("/competitions/{competitionId}/challenges", h.create) // createChallenge
	rt.Any.Get("/challenges/{challengeId}", h.get)                      // getChallenge
	rt.Human.Patch("/challenges/{challengeId}", h.update)               // updateChallenge
	rt.Human.Post("/challenges/{challengeId}/merge", h.merge)           // mergeChallenge
	rt.Human.Delete("/challenges/{challengeId}/merge", h.unmerge)       // unmergeChallenge
}

type handler struct {
	d *app.Deps
}

func (h *handler) times() Times { return TimesAt(h.d.Config, h.d.Now()) }

// Default and bounds of the "recent" window (seconds) for activity filters;
// the same window as GET /competitions/{id}/overview.
const (
	DefaultWindowSeconds = 3600
	MinWindowSeconds     = 300
	MaxWindowSeconds     = 604800
)

// Sort keys of listChallenges.
var sortKeys = []string{
	"default", "name", "category", "points", "status", "official_status",
	"last_human_update", "last_agent_activity", "last_finding", "last_activity",
	"active_agents", "participants", "updated", "attention", "progress_state", "last_progress",
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	var f Filter
	if v := strings.TrimSpace(q.Get("category")); v != "" {
		f.Category = &v
	}
	if f.Status, ok = httpapi.QueryEnum(w, r, "status", domain.ChallengeStatus.Valid); !ok {
		return
	}
	if f.OfficialStatus, ok = httpapi.QueryEnum(w, r, "official_status", domain.OfficialStatus.Valid); !ok {
		return
	}
	if f.Presence, ok = httpapi.QueryEnum(w, r, "provider_presence", func(p domain.ProviderPresence) bool {
		return p == domain.PresencePresent || p == domain.PresenceMissing
	}); !ok {
		return
	}
	if f.IncludeMissing, ok = httpapi.QueryBool(w, r, "include_missing", true); !ok {
		return
	}
	if f.ProgressStates, ok = queryProgressStates(w, r); !ok {
		return
	}
	if f.NeedsAttention, ok = optionalBool(w, r, "needs_attention"); !ok {
		return
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		if utf8.RuneCountInString(v) > 200 {
			httpapi.BadRequest(w, r, `Query parameter "q" is longer than 200 characters.`)
			return
		}
		f.Q = &v
	}
	hasAgents, ok := optionalBool(w, r, "has_agents")
	if !ok {
		return
	}
	hasActive, ok := optionalBool(w, r, "has_active_agents")
	if !ok {
		return
	}
	recentOnly := func(v string) bool { return v == "recent" || v == "none_recent" }
	humanActivity, ok := httpapi.QueryEnum(w, r, "human_activity", recentOnly)
	if !ok {
		return
	}
	findings, ok := httpapi.QueryEnum(w, r, "findings", recentOnly)
	if !ok {
		return
	}
	window, ok := httpapi.QueryInt(w, r, "window_seconds", DefaultWindowSeconds, MinWindowSeconds, MaxWindowSeconds)
	if !ok {
		return
	}
	sortKey, ok := httpapi.QueryEnum(w, r, "sort", func(s string) bool { return slices.Contains(sortKeys, s) })
	if !ok {
		return
	}
	order, ok := httpapi.QueryEnum(w, r, "order", func(s string) bool { return s == "asc" || s == "desc" })
	if !ok {
		return
	}

	rows, err := LoadSummaries(r.Context(), h.d.Queries, comp.ID, f, h.times())
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	cutoff := h.d.Now().Add(-time.Duration(window) * time.Second)
	recent := func(t *time.Time) bool { return t != nil && !t.Before(cutoff) }
	filtered := rows[:0]
	for _, row := range rows {
		switch {
		case hasAgents != nil && (row.AgentParticipantCount > 0) != *hasAgents,
			hasActive != nil && (row.ActiveAgentCount > 0) != *hasActive,
			humanActivity != nil && recent(row.LastHumanUpdateAt) != (*humanActivity == "recent"),
			findings != nil && recent(row.LastFindingAt) != (*findings == "recent"):
			continue
		}
		filtered = append(filtered, row)
	}
	key, desc := "default", false
	if sortKey != nil {
		key = *sortKey
		desc = defaultDescending(key)
	}
	if order != nil {
		desc = *order == "desc"
	}
	SortRows(filtered, key, desc)
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(Summaries(filtered), nil))
}

// queryProgressStates reads ?progress_state=a&progress_state=b (or a,b).
func queryProgressStates(w http.ResponseWriter, r *http.Request) ([]domain.ProgressState, bool) {
	var out []domain.ProgressState
	for _, raw := range r.URL.Query()["progress_state"] {
		for _, v := range strings.Split(raw, ",") {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			st := domain.ProgressState(v)
			if !st.Valid() {
				httpapi.BadRequest(w, r, `Query parameter "progress_state" must be one of done, active, stalled, idle.`)
				return nil, false
			}
			if !slices.Contains(out, st) {
				out = append(out, st)
			}
		}
	}
	return out, true
}

func optionalBool(w http.ResponseWriter, r *http.Request, name string) (*bool, bool) {
	if r.URL.Query().Get(name) == "" {
		return nil, true
	}
	v, ok := httpapi.QueryBool(w, r, name, false)
	if !ok {
		return nil, false
	}
	return &v, true
}

// defaultDescending: time-based and count-based keys default to newest/largest first.
func defaultDescending(key string) bool {
	switch key {
	case "last_human_update", "last_agent_activity", "last_finding", "last_activity", "active_agents", "participants",
		"updated", "attention", "last_progress":
		return true
	}
	return false
}

var statusRank = map[domain.ChallengeStatus]int{domain.ChallengeUnsolved: 0, domain.ChallengeSolved: 1}
var progressRank = map[domain.ProgressState]int{
	domain.ProgressActive: 0, domain.ProgressStalled: 1, domain.ProgressIdle: 2, domain.ProgressDone: 3,
}
var officialRank = map[domain.OfficialStatus]int{domain.OfficialUnsolved: 0, domain.OfficialUnknown: 1, domain.OfficialSolved: 2}

// SortRows orders rows by key (stable; ties fall back to the default order
// category, points, name). Missing timestamps always sort last.
func SortRows(rows []Row, key string, desc bool) {
	cmpTime := func(a, b *time.Time) int {
		switch {
		case a == nil && b == nil:
			return 0
		case a == nil:
			return 2 // nulls last regardless of direction
		case b == nil:
			return -2
		case a.Before(*b):
			return -1
		case a.After(*b):
			return 1
		}
		return 0
	}
	cmpInt := func(a, b int64) int {
		switch {
		case a < b:
			return -1
		case a > b:
			return 1
		}
		return 0
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		var c int
		switch key {
		case "name":
			c = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		case "category":
			c = strings.Compare(strings.ToLower(a.Category), strings.ToLower(b.Category))
		case "points":
			c = cmpInt(int64(a.Points), int64(b.Points))
		case "status":
			c = cmpInt(int64(statusRank[a.Status]), int64(statusRank[b.Status]))
		case "official_status":
			c = cmpInt(int64(officialRank[a.OfficialStatus]), int64(officialRank[b.OfficialStatus]))
		case "last_human_update":
			c = cmpTime(a.LastHumanUpdateAt, b.LastHumanUpdateAt)
		case "last_agent_activity":
			c = cmpTime(a.LastAgentActivityAt, b.LastAgentActivityAt)
		case "last_finding":
			c = cmpTime(a.LastFindingAt, b.LastFindingAt)
		case "last_activity":
			ta, tb := a.LastActivity(), b.LastActivity()
			c = cmpTime(&ta, &tb)
		case "active_agents":
			c = cmpInt(a.ActiveAgentCount, b.ActiveAgentCount)
		case "participants":
			c = cmpInt(a.HumanParticipantCount+a.AgentParticipantCount, b.HumanParticipantCount+b.AgentParticipantCount)
		case "updated":
			c = cmpTime(&a.UpdatedAt, &b.UpdatedAt)
		case "attention":
			c = cmpInt(int64(a.AttentionScore()), int64(b.AttentionScore()))
		case "progress_state":
			c = cmpInt(int64(progressRank[a.ProgressState]), int64(progressRank[b.ProgressState]))
		case "last_progress":
			c = cmpTime(a.LastProgressAt, b.LastProgressAt)
		}
		if c == 2 || c == -2 { // a null timestamp is involved
			return c < 0
		}
		if c != 0 {
			if desc {
				return c > 0
			}
			return c < 0
		}
		return defaultLess(a, b)
	})
}

func defaultLess(a, b Row) bool {
	if ca, cb := strings.ToLower(a.Category), strings.ToLower(b.Category); ca != cb {
		return ca < cb
	}
	if a.Points != b.Points {
		return a.Points < b.Points
	}
	if na, nb := strings.ToLower(a.Name), strings.ToLower(b.Name); na != nb {
		return na < nb
	}
	return a.ID.String() < b.ID.String()
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	h.writeChallenge(w, r, http.StatusOK, scope)
}

func (h *handler) writeChallenge(w http.ResponseWriter, r *http.Request, status int, scope httpapi.ChallengeScope) {
	c, err := Load(r.Context(), h.d.Queries, scope, h.times())
	if errors.Is(err, ErrNotFound) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, status, c)
}

// localFields are validated provider-owned fields (create, or PATCH of local challenges).
type localFields struct {
	name, category, description, connectionInfo string
	points                                      int32
	tags                                        []string
}

func validateTags(v *httpapi.Validator, tags []string) []string {
	v.Check(len(tags) <= 50, "tags", "must contain at most 50 tags")
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if n := utf8.RuneCountInString(t); n < 1 || n > 50 {
			v.Add("tags", "each tag must be 1 to 50 characters")
			continue
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	var req api.CreateChallengeRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	f := localFields{name: strings.TrimSpace(req.Name), category: strings.TrimSpace(req.Category)}
	var v httpapi.Validator
	v.Length("name", f.name, 1, 200)
	v.Length("category", f.category, 1, 100)
	if req.Points != nil {
		f.points = *req.Points
		v.Check(f.points >= 0, "points", "must be at least 0")
	}
	if req.Description != nil {
		f.description = *req.Description
		v.Check(utf8.RuneCountInString(f.description) <= 100000, "description", "is too long")
	}
	if req.ConnectionInfo != nil {
		f.connectionInfo = strings.TrimSpace(*req.ConnectionInfo)
		v.Check(utf8.RuneCountInString(f.connectionInfo) <= 2000, "connection_info", "is too long")
	}
	f.tags = validateTags(&v, req.Tags)
	status := domain.ChallengeUnsolved
	if req.Status != nil {
		status = *req.Status
		v.Check(status.Valid(), "status", "must be unsolved or solved")
	}
	if v.Failed(w, r) {
		return
	}
	id, err := uuid.NewV7()
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Activity.Now()
	var solvedAt *time.Time
	var solvedBy *uuid.UUID
	if status == domain.ChallengeSolved {
		solvedAt, solvedBy = &now, &p.UserID
	}
	err = h.d.InTx(r.Context(), func(q *store.Queries) error {
		if _, err := q.ChallengeCreateLocal(r.Context(), store.ChallengeCreateLocalParams{
			ID: id, CompetitionID: comp.ID, Name: f.name, Description: f.description, Category: f.category,
			Points: f.points, Tags: f.tags, ConnectionInfo: f.connectionInfo, Status: string(status),
			SolvedAt: solvedAt, SolvedByUserID: solvedBy, CreatedAt: now,
		}); err != nil {
			return err
		}
		_, err := h.d.Activity.Record(r.Context(), q, activity.Entry{
			TeamID: comp.TeamID, CompetitionID: &comp.ID, ChallengeID: &id, Actor: activity.ActorOf(p),
			Kind: domain.ActivityChallengeCreated, Data: map[string]any{"source": "manual"}, At: now,
		})
		return err
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	h.d.Broker.Publish(realtime.ChallengeCreated(comp.TeamID, comp.ID, id))
	ch, err := h.d.Queries.AuthzGetChallenge(r.Context(), id)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	h.writeChallenge(w, r, http.StatusCreated, httpapi.ChallengeScope{Challenge: ch.Challenge, Competition: ch.Competition})
}

var errProviderManaged = errors.New("provider-managed")

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	var req api.UpdateChallengeRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	localEdit := req.Name != nil || req.Category != nil || req.Points != nil || req.Description != nil ||
		req.Tags != nil || req.ConnectionInfo != nil
	v.Check(localEdit || req.Status != nil, "status", "at least one field is required")
	if req.Status != nil {
		v.Check(req.Status.Valid(), "status", "must be unsolved or solved")
	}
	if req.Name != nil {
		*req.Name = strings.TrimSpace(*req.Name)
		v.Length("name", *req.Name, 1, 200)
	}
	if req.Category != nil {
		*req.Category = strings.TrimSpace(*req.Category)
		v.Length("category", *req.Category, 1, 100)
	}
	if req.Points != nil {
		v.Check(*req.Points >= 0, "points", "must be at least 0")
	}
	if req.Description != nil {
		v.Check(utf8.RuneCountInString(*req.Description) <= 100000, "description", "is too long")
	}
	if req.ConnectionInfo != nil {
		*req.ConnectionInfo = strings.TrimSpace(*req.ConnectionInfo)
		v.Check(utf8.RuneCountInString(*req.ConnectionInfo) <= 2000, "connection_info", "is too long")
	}
	var tags []string
	if req.Tags != nil {
		tags = validateTags(&v, *req.Tags)
	}
	if v.Failed(w, r) {
		return
	}
	if scope.Challenge.ExternalID != nil && (localEdit || req.Status != nil) {
		httpapi.Conflict(w, r, httpapi.ProblemProviderManaged,
			"Imported challenges are managed by the competition provider: their solve status comes from synchronisation, and name, description, category, points, tags and connection info cannot be edited.")
		return
	}

	ctx := r.Context()
	now := h.d.Activity.Now()
	var changed []string
	var flagEvents []realtime.Event
	// Status is per challenge, but the human update it records is the
	// workspace's: lock the challenge and its workspace primary (ID order).
	err := workspace.InTx(ctx, h.d, &scope, workspace.WriteChallenge, func(q *store.Queries) error {
		changed, flagEvents = nil, nil
		c := scope.Challenge // locked by workspace.InTx
		if c.ExternalID != nil && (localEdit || req.Status != nil) {
			return errProviderManaged
		}
		params := store.ChallengeUpdateParams{
			ID: c.ID, Status: c.Status, SolvedAt: c.SolvedAt, SolvedByUserID: c.SolvedByUserID,
			Name: c.Name, Description: c.Description, Category: c.Category, Points: c.Points,
			Tags: c.Tags, ConnectionInfo: c.ConnectionInfo, UpdatedAt: now,
		}
		var fields []string
		set := func(field string, differs bool, apply func()) {
			if differs {
				apply()
				fields = append(fields, field)
			}
		}
		if req.Name != nil {
			set("name", *req.Name != c.Name, func() { params.Name = *req.Name })
		}
		if req.Category != nil {
			set("category", *req.Category != c.Category, func() { params.Category = *req.Category })
		}
		if req.Points != nil {
			set("points", *req.Points != c.Points, func() { params.Points = *req.Points })
		}
		if req.Description != nil {
			set("description", *req.Description != c.Description, func() { params.Description = *req.Description })
		}
		if req.Tags != nil {
			set("tags", !slices.Equal(tags, c.Tags), func() { params.Tags = tags })
		}
		if req.ConnectionInfo != nil {
			set("connection_info", *req.ConnectionInfo != c.ConnectionInfo, func() { params.ConnectionInfo = *req.ConnectionInfo })
		}
		statusChanged := req.Status != nil && string(*req.Status) != c.Status
		if statusChanged {
			params.Status = string(*req.Status)
			if *req.Status == domain.ChallengeSolved {
				params.SolvedAt, params.SolvedByUserID = &now, &p.UserID
			} else {
				params.SolvedAt, params.SolvedByUserID = nil, nil
			}
		}
		if len(fields) == 0 && !statusChanged {
			return nil
		}
		if err := q.ChallengeUpdate(ctx, params); err != nil {
			return err
		}
		entry := activity.Entry{TeamID: scope.TeamID(), CompetitionID: &scope.Competition.ID, ChallengeID: &c.ID,
			Actor: activity.ActorOf(p), At: now}
		if len(fields) > 0 {
			entry.Kind, entry.Data = domain.ActivityChallengeUpdated, map[string]any{"fields": fields}
			if _, err := h.d.Activity.Record(ctx, q, entry); err != nil {
				return err
			}
		}
		if statusChanged {
			entry.Kind, entry.Data = domain.ActivityChallengeStatusChanged, map[string]any{"from": c.Status, "to": params.Status}
			if _, err := h.d.Activity.Record(ctx, q, entry); err != nil {
				return err
			}
			fields = append(fields, "status", "solved_at")
			if params.Status == string(domain.ChallengeSolved) {
				// Solved: its open flags are dismissed (system).
				evs, err := flags.DismissOpen(ctx, h.d, q, scope.TeamID(), scope.Competition.ID, c.ID, now)
				if err != nil {
					return err
				}
				flagEvents = evs
			}
		}
		changed = append(fields, "last_human_update_at")
		return nil
	})
	if errors.Is(err, errProviderManaged) {
		httpapi.Conflict(w, r, httpapi.ProblemProviderManaged, "This challenge is managed by the competition provider.")
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	for _, ev := range flagEvents {
		h.d.Broker.Publish(ev)
	}
	if len(changed) > 0 {
		h.d.Broker.Publish(realtime.ChallengeUpdated(scope.TeamID(), scope.Competition.ID, scope.Challenge.ID, changed...))
		if scope.Merged() { // the human update is the workspace's
			h.d.Broker.Publish(realtime.ChallengeUpdated(scope.TeamID(), scope.Competition.ID, scope.WorkspaceID(),
				"last_human_update_at"))
		}
	}
	h.writeChallenge(w, r, http.StatusOK, scope)
}
