// Package supervisor implements supervisors: agents (kind supervisor) that
// launch and watch workers in tmux on their user's machine, never solving
// themselves (docs/src/content/docs/agents/supervisor.md). Centrum still
// runs nothing: the supervisor, which the user starts, runs the workers.
//
// The human side is here (web only): POST /supervisors creates a supervisor
// with its workers, POST /supervisors/{agentId}/workers adds workers, and
// /supervisors/{agentId}/messages is the thread between the supervisor and
// its owner (instructions and reports). The supervisor's own endpoints,
// /me/fleet/..., are in package agentapi and use the functions exported
// here: Snapshot, Checkin, AddWorkers, FindWorker, Worker, Post, List.
//
// A supervisor's workers are ordinary agents with supervisor_id set, owned by
// the supervisor's owner. Their folders are computed (Windows, FleetWorker.dir)
// and their tmux windows are the helper's. Locks: challenge rows, then
// worker rows, then the supervisor row.
package supervisor

import (
	"errors"
	"math"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/agent"
	"github.com/yorukot/centrum/backend/internal/agent/agentsmd"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/assignment"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/message"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Field limits shared with package agent (see CreateSupervisorRequest).
const (
	maxNameLength        = 100
	maxDescriptionLength = 2000
)

// Register mounts the human endpoints (web only).
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Human.Post("/supervisors", h.create)                         // createSupervisor
	rt.Human.Post("/supervisors/{agentId}/workers", h.addWorkers)   // addSupervisorWorkers
	rt.Human.Get("/supervisors/{agentId}/messages", h.listMessages) // listSupervisorMessages
	rt.Human.Post("/supervisors/{agentId}/messages", h.postMessage) // postSupervisorMessage
}

type handler struct {
	d *app.Deps
}

// WriteError writes the problem for an error of this package's functions
// (false for nil).
func WriteError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrFleetFull):
		httpapi.WriteError(w, r, http.StatusUnprocessableEntity, httpapi.ProblemFleetFull,
			"A supervisor runs at most 50 active workers; archive some first.")
	case errors.Is(err, ErrArchived), errors.Is(err, assignment.ErrArchived):
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The agent is archived.")
	case errors.Is(err, ErrNotSupervisor), errors.Is(err, ErrNotFound):
		httpapi.NotFound(w, r)
	case errors.Is(err, assignment.ErrUnknownChallenge):
		httpapi.InvalidField(w, r, "challenge_id", "is not a challenge of this team")
	case errors.Is(err, ErrContent):
		httpapi.InvalidField(w, r, "content", "must be 1-65536 characters")
	case errors.Is(err, ErrNameTaken):
		httpapi.Conflict(w, r, httpapi.ProblemNameTaken, "An active agent of this team already uses this name.")
	default:
		httpapi.Internal(w, r, err)
	}
	return true
}

// supervisorOf loads the {agentId} agent: 404 unless it is a supervisor.
func (h *handler) supervisorOf(w http.ResponseWriter, r *http.Request) (store.Agent, bool) {
	a, ok := h.d.Authz.Agent(w, r)
	if !ok {
		return a, false
	}
	if domain.AgentKind(a.Kind) != domain.AgentSupervisor {
		httpapi.NotFound(w, r)
		return a, false
	}
	return a, true
}

// isOwner: only the supervisor's owner may instruct it or add workers, as it
// acts on the owner's machine (403 for everyone else, team admins included).
func isOwner(w http.ResponseWriter, r *http.Request, a store.Agent, action string) bool {
	if httpapi.MustPrincipal(r).UserID == a.OwnerUserID {
		return true
	}
	httpapi.Forbidden(w, r, "Only the supervisor's owner can "+action+".")
	return false
}

// trimmed trims s; empty becomes nil.
func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

// AddRequest resolves an AddWorkersRequest against the defaults (absent
// harness, model and name_prefix take them; null harness or model clears
// them). Field errors go to v.
func AddRequest(v *httpapi.Validator, req api.AddWorkersRequest, def Spec) Batch {
	v.Check(req.ChallengeID != uuid.Nil, "challenge_id", "is required")
	count := 1
	if req.Count != nil {
		count = *req.Count
	}
	v.Check(count >= 1 && count <= domain.MaxWorkersPerSupervisor, "count", "must be between 1 and 50")
	spec := def
	if req.Harness.Set {
		spec.Harness = trimmed(req.Harness.Ptr())
	}
	if req.Model.Set {
		spec.Model = trimmed(req.Model.Ptr())
	}
	if req.NamePrefix != nil {
		spec.Prefix = strings.TrimSpace(*req.NamePrefix)
		v.Check(ValidPrefix(spec.Prefix), "name_prefix", "must be 1-80 characters of A-Za-z0-9._- not starting with . _ or -")
	}
	if spec.Harness != nil {
		v.Length("harness", *spec.Harness, 0, MaxHarnessLength)
	}
	if spec.Model != nil {
		v.Length("model", *spec.Model, 0, MaxHarnessLength)
	}
	return Batch{ChallengeID: req.ChallengeID, Count: count, Spec: spec}
}

// create implements POST /supervisors.
func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	var req api.CreateSupervisorRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	httpapi.DefaultTeamID(r, &req.TeamID)
	if req.TeamID == uuid.Nil {
		httpapi.InvalidField(w, r, "team_id", "is required")
		return
	}
	if !h.d.Authz.Team(w, r, req.TeamID) {
		return
	}
	n := New{
		TeamID: req.TeamID, Name: strings.TrimSpace(req.Name), Harness: trimmed(req.Harness), Model: trimmed(req.Model),
		OwnerID: p.UserID,
	}
	if req.Description != nil {
		n.Description = strings.TrimSpace(*req.Description)
	}
	var v httpapi.Validator
	v.Length("name", n.Name, 1, maxNameLength)
	for field, s := range map[string]*string{"harness": n.Harness, "model": n.Model} {
		if s != nil {
			v.Length(field, *s, 0, MaxHarnessLength)
		}
	}
	v.Length("description", n.Description, 0, maxDescriptionLength)
	v.Check(req.ChallengeIDs != nil, "challenge_ids", "is required")
	v.Check(len(req.ChallengeIDs) <= MaxCreateChallenges, "challenge_ids", "at most 32 challenges")
	v.Check(req.Workers != nil, "workers", "is required")
	v.Check(len(req.Workers) <= MaxWorkerGroups, "workers", "at most 10 groups")
	v.Check(len(req.ChallengeIDs) == 0 || len(req.Workers) > 0, "workers", "needs a group when challenges are given")
	// Each group is a batch without its challenge yet.
	groups := make([]Batch, 0, len(req.Workers))
	perChallenge := 0
	for _, g := range req.Workers {
		spec := Spec{Harness: trimmed(g.Harness), Model: trimmed(g.Model), Prefix: strings.TrimSpace(g.NamePrefix)}
		for field, s := range map[string]*string{"workers.harness": spec.Harness, "workers.model": spec.Model} {
			if s != nil {
				v.Length(field, *s, 0, MaxHarnessLength)
			}
		}
		v.Check(ValidPrefix(spec.Prefix), "workers.name_prefix", "must be 1-80 characters of A-Za-z0-9._- not starting with . _ or -")
		v.Check(g.Count >= 1 && g.Count <= domain.MaxWorkersPerSupervisor, "workers.count", "must be between 1 and 50")
		groups = append(groups, Batch{Count: g.Count, Spec: spec})
		perChallenge += g.Count
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range req.ChallengeIDs {
		switch {
		case id == uuid.Nil:
			v.Add("challenge_ids", "is required")
		case seen[id]:
			v.Add("challenge_ids", "lists a challenge twice")
		}
		seen[id] = true
		for _, b := range groups {
			b.ChallengeID = id
			n.Batches = append(n.Batches, b)
		}
	}
	total := len(req.ChallengeIDs) * perChallenge
	if v.Failed(w, r) {
		return
	}
	if total > domain.MaxWorkersPerSupervisor {
		WriteError(w, r, ErrFleetFull)
		return
	}
	created, err := Create(ctx, h.d, n)
	if errors.Is(err, assignment.ErrUnknownChallenge) {
		httpapi.InvalidField(w, r, "challenge_ids", "is not a challenge of this team")
		return
	}
	if WriteError(w, r, err) {
		return
	}
	created.Workers.Publish(ctx, h.d)
	agent.PublishUpdated(ctx, h.d, created.SupervisorID)

	sup, err := agent.Get(ctx, h.d, created.SupervisorID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	row, err := h.d.Queries.AuthzGetAgent(ctx, created.SupervisorID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	creds := agent.Env(h.d, row, created.Secret)
	md, prompt, err := agent.RenderAgentsMd(ctx, h.d, created.SupervisorID, agentsmd.NewSetup(creds), false)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	t := created.Token
	out := api.SupervisorCreated{
		Supervisor: sup,
		Token: api.AgentTokenCreated{
			Token: api.AgentToken{
				ID: t.ID, AgentID: t.AgentID, Name: t.Name, TokenPrefix: t.TokenPrefix,
				CreatedBy: &api.UserRef{ID: p.UserID, DisplayName: p.DisplayName}, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt,
			},
			Secret: created.Secret, AgentsMd: md, EnvFile: agentsmd.EnvFile(creds), DefaultPrompt: prompt,
		},
		Workers: make([]api.Agent, 0, len(created.Workers.IDs)),
	}
	for _, id := range created.Workers.IDs {
		a, err := agent.Get(ctx, h.d, id)
		if err != nil {
			httpapi.Internal(w, r, err)
			return
		}
		out.Workers = append(out.Workers, a)
	}
	httpapi.WriteJSON(w, http.StatusCreated, out)
}

// addWorkers implements POST /supervisors/{agentId}/workers (the
// supervisor's owner only).
func (h *handler) addWorkers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	sup, ok := h.supervisorOf(w, r)
	if !ok || !isOwner(w, r, sup, "add workers to this supervisor") {
		return
	}
	var req api.AddWorkersRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	def, err := Defaults(ctx, h.d.Queries, sup.ID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	var v httpapi.Validator
	batch := AddRequest(&v, req, def)
	if v.Failed(w, r) {
		return
	}
	added, err := AddWorkers(ctx, h.d, sup.ID, []Batch{batch},
		Adder{Actor: activity.Human(p.UserID), TokenBy: &p.UserID})
	if WriteError(w, r, err) {
		return
	}
	added.Publish(ctx, h.d)
	items := make([]api.Agent, 0, len(added.IDs))
	for _, id := range added.IDs {
		a, err := agent.Get(ctx, h.d, id)
		if err != nil {
			httpapi.Internal(w, r, err)
			return
		}
		items = append(items, a)
	}
	httpapi.WriteJSON(w, http.StatusCreated, api.NewList(items, nil))
}

// ParsePage reads after, before and limit (as listMessages).
func ParsePage(w http.ResponseWriter, r *http.Request) (Page, bool) {
	limit, ok := httpapi.QueryInt(w, r, "limit", 50, 1, 200)
	if !ok {
		return Page{}, false
	}
	after, ok := httpapi.QueryInt64(w, r, "after", 0, 0, math.MaxInt64)
	if !ok {
		return Page{}, false
	}
	before, ok := httpapi.QueryInt64(w, r, "before", 0, 1, math.MaxInt64)
	if !ok {
		return Page{}, false
	}
	q := r.URL.Query()
	return Page{After: after, Before: before, Backward: q.Get("before") != "" && q.Get("after") == "", Limit: limit}, true
}

// listMessages implements GET /supervisors/{agentId}/messages (any team member).
func (h *handler) listMessages(w http.ResponseWriter, r *http.Request) {
	sup, ok := h.supervisorOf(w, r)
	if !ok {
		return
	}
	page, ok := ParsePage(w, r)
	if !ok {
		return
	}
	out, err := List(r.Context(), h.d.Queries, sup.ID, page)
	if WriteError(w, r, err) {
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, out)
}

// postMessage implements POST /supervisors/{agentId}/messages (the
// supervisor's owner only).
func (h *handler) postMessage(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	sup, ok := h.supervisorOf(w, r)
	if !ok || !isOwner(w, r, sup, "instruct this supervisor") {
		return
	}
	var req api.PostSupervisorMessageRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	key, ok := message.IdempotencyKey(w, r)
	if !ok {
		return
	}
	m, created, err := Post(r.Context(), h.d, sup.ID, &p.UserID, p.DisplayName, req.Content, key)
	if WriteError(w, r, err) {
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	httpapi.WriteJSON(w, status, m)
}
