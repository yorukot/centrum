package agentapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/message"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/supervisor"
	"github.com/yorukot/centrum/backend/internal/tunnel"
)

// The supervisor layer: /me/fleet/... for supervisors' tokens only (workers
// get 403 supervisor-only from the route group). Parameters come in the
// query or a JSON body; {workerRef} is a worker's ID or name
// (supervisor.FindWorker). The logic is in package supervisor.

func registerFleet(rt chi.Router, h *handler) {
	rt.Get("/me/fleet", h.fleet)                                          // getMyFleet
	rt.Post("/me/fleet/checkin", h.fleetCheckin)                          // fleetCheckIn
	rt.Get("/me/fleet/challenges", h.fleetChallenges)                     // listMyFleetChallenges
	rt.Get("/me/fleet/messages", h.fleetMessages)                         // listMyFleetMessages
	rt.Post("/me/fleet/messages", h.fleetReport)                          // postMyFleetMessage
	rt.Post("/me/fleet/workers", h.fleetAdd)                              // addMyFleetWorkers
	rt.Get("/me/fleet/workers/{workerRef}/agents-md", h.fleetWorkerFiles) // getMyFleetWorkerAgentsMd
	rt.Put("/me/fleet/workers/{workerRef}/health", h.fleetHealth)         // setMyFleetWorkerHealth
	rt.Put("/me/fleet/workers/{workerRef}/assignment", h.fleetMove)       // moveMyFleetWorker
	rt.Post("/me/fleet/workers/{workerRef}/archive", h.fleetArchive)      // archiveMyFleetWorker
	rt.Get("/me/fleet/tunnels/{tunnelId}", h.fleetTunnel)                 // getMyFleetTunnel
}

// self loads the calling supervisor.
func (h *handler) self(w http.ResponseWriter, r *http.Request) (store.Agent, bool) {
	a, err := h.d.Queries.AuthzGetAgent(r.Context(), httpapi.MustPrincipal(r).AgentID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return a, false
	}
	return a, true
}

// worker resolves {workerRef} among the caller's workers (404 otherwise).
func (h *handler) worker(w http.ResponseWriter, r *http.Request) (store.Agent, store.Agent, bool) {
	sup, ok := h.self(w, r)
	if !ok {
		return sup, store.Agent{}, false
	}
	wk, err := supervisor.FindWorker(r.Context(), h.d.Queries, sup.ID, chi.URLParam(r, "workerRef"))
	if supervisor.WriteError(w, r, err) {
		return sup, wk, false
	}
	return sup, wk, true
}

// writeWorker answers with the worker as it is now.
func (h *handler) writeWorker(w http.ResponseWriter, r *http.Request, sup store.Agent, id uuid.UUID) {
	out, err := supervisor.Worker(r.Context(), h.d, h.d.Queries, sup, id)
	if supervisor.WriteError(w, r, err) {
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, out)
}

// optionalBody decodes an optional JSON body into dst (any other content
// type: parameters are in the query only).
func optionalBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if !isJSON(r) || r.ContentLength == 0 {
		return true
	}
	return httpapi.DecodeOptionalJSON(w, r, dst)
}

func (h *handler) fleet(w http.ResponseWriter, r *http.Request) {
	sup, ok := h.self(w, r)
	if !ok {
		return
	}
	f, err := supervisor.Snapshot(r.Context(), h.d, h.d.Queries, sup)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	respond(w, r, http.StatusOK, f, func() string { return RenderFleet(f, now) })
}

func (h *handler) fleetCheckin(w http.ResponseWriter, r *http.Request) {
	c, err := supervisor.Checkin(r.Context(), h.d, httpapi.MustPrincipal(r).AgentID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	respond(w, r, http.StatusOK, c, func() string { return RenderFleetCheckin(c, c.CheckedInAt) })
}

func (h *handler) fleetChallenges(w http.ResponseWriter, r *http.Request) {
	sup, ok := h.self(w, r)
	if !ok {
		return
	}
	all, ok := httpapi.QueryBool(w, r, "include_solved", false)
	if !ok {
		return
	}
	list, err := supervisor.Challenges(r.Context(), h.d.Queries, sup, all)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	respond(w, r, http.StatusOK, list, func() string { return RenderFleetChallenges(list, all) })
}

func (h *handler) fleetMessages(w http.ResponseWriter, r *http.Request) {
	page, ok := supervisor.ParsePage(w, r)
	if !ok {
		return
	}
	out, err := supervisor.List(r.Context(), h.d.Queries, httpapi.MustPrincipal(r).AgentID, page)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	respond(w, r, http.StatusOK, out, func() string { return RenderThread(out, now) })
}

func (h *handler) fleetReport(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	var req api.PostSupervisorMessageRequest
	if isJSON(r) {
		if !httpapi.DecodeJSON(w, r, &req) {
			return
		}
	} else {
		var ok bool
		if req.Content, ok = readText(w, r, "content"); !ok {
			return
		}
	}
	key, ok := message.IdempotencyKey(w, r)
	if !ok {
		return
	}
	m, created, err := supervisor.Post(r.Context(), h.d, p.AgentID, nil, "", req.Content, key)
	if supervisor.WriteError(w, r, err) {
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	respond(w, r, status, m, func() string { return RenderReportPosted(m) })
}

func (h *handler) fleetAdd(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sup, ok := h.self(w, r)
	if !ok {
		return
	}
	var req api.AddWorkersRequest
	if !optionalBody(w, r, &req) {
		return
	}
	q := r.URL.Query()
	var v httpapi.Validator
	if req.ChallengeID == uuid.Nil && q.Get("challenge_id") != "" {
		id, err := uuid.Parse(strings.TrimSpace(q.Get("challenge_id")))
		v.Check(err == nil, "challenge_id", "must be a UUID")
		req.ChallengeID = id
	}
	if req.Count == nil && q.Get("count") != "" {
		n, err := strconv.Atoi(strings.TrimSpace(q.Get("count")))
		v.Check(err == nil, "count", "must be an integer")
		req.Count = &n
	}
	if !req.Harness.Set && q.Has("harness") {
		req.Harness = api.Some(q.Get("harness"))
	}
	if !req.Model.Set && q.Has("model") {
		req.Model = api.Some(q.Get("model"))
	}
	if req.NamePrefix == nil && q.Has("name_prefix") {
		s := q.Get("name_prefix")
		req.NamePrefix = &s
	}
	def, err := supervisor.Defaults(ctx, h.d.Queries, sup.ID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	batch, spec := supervisor.AddRequest(&v, req, def)
	if v.Failed(w, r) {
		return
	}
	added, err := supervisor.AddWorkers(ctx, h.d, sup.ID, []supervisor.Batch{batch}, spec,
		supervisor.Adder{Actor: activity.Agent(sup.ID), Own: true})
	if supervisor.WriteError(w, r, err) {
		return
	}
	added.Publish(ctx, h.d)
	items, err := supervisor.Workers(ctx, h.d, h.d.Queries, sup, added.IDs)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusCreated, api.FleetWorkerList{Items: items})
}

func (h *handler) fleetWorkerFiles(w http.ResponseWriter, r *http.Request) {
	sup, wk, ok := h.worker(w, r)
	if !ok {
		return
	}
	out, err := supervisor.WorkerFiles(r.Context(), h.d, sup, wk)
	if errors.Is(err, supervisor.ErrUnassigned) {
		httpapi.Conflict(w, r, httpapi.ProblemConflict, wk.Name+" has no challenge, so no folder: move it to one first.")
		return
	}
	if supervisor.WriteError(w, r, err) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpapi.WriteJSON(w, http.StatusOK, out)
}

// fleetTunnel answers a tunnel assigned to the caller, with its secret
// config; any other tunnel is 404.
func (h *handler) fleetTunnel(w http.ResponseWriter, r *http.Request) {
	id, ok := httpapi.PathUUID(w, r, "tunnelId")
	if !ok {
		return
	}
	row, err := h.d.Queries.TunnelGetForSupervisor(r.Context(), store.TunnelGetForSupervisorParams{
		ID: id, SupervisorID: httpapi.MustPrincipal(r).AgentID,
	})
	if db.IsNoRows(err) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	cfg, err := tunnel.OpenConfig(h.d.Secrets, row.Tunnel.ID, row.Tunnel.EncryptedConfig)
	if err != nil {
		httpapi.Conflict(w, r, httpapi.ProblemConflict, tunnel.ErrConfigUnreadable.Error())
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, api.FleetTunnelConfig{
		FleetTunnel: supervisor.TunnelOf(row.Tunnel, row.CompetitionName),
		Config:      tunnel.ToAPI(domain.TunnelKind(row.Tunnel.Kind), cfg),
	})
}

func (h *handler) fleetHealth(w http.ResponseWriter, r *http.Request) {
	sup, wk, ok := h.worker(w, r)
	if !ok {
		return
	}
	var req api.SetWorkerHealthRequest
	if !optionalBody(w, r, &req) {
		return
	}
	q := r.URL.Query()
	if req.State == "" {
		req.State = domain.HealthState(strings.TrimSpace(q.Get("state")))
	}
	if req.Note == nil && q.Has("note") {
		s := q.Get("note")
		req.Note = &s
	}
	var v httpapi.Validator
	v.Check(req.State.Valid(), "state", "must be one of starting, running, waiting, stuck, crashed, stopped")
	if req.Note != nil {
		v.Check(supervisor.ValidNote(*req.Note), "note", "must be at most 500 characters")
	}
	if v.Failed(w, r) {
		return
	}
	if supervisor.WriteError(w, r, supervisor.SetHealth(r.Context(), h.d, wk.ID, req.State, req.Note)) {
		return
	}
	h.writeWorker(w, r, sup, wk.ID)
}

func (h *handler) fleetMove(w http.ResponseWriter, r *http.Request) {
	sup, wk, ok := h.worker(w, r)
	if !ok {
		return
	}
	var req api.AssignAgentRequest
	if !optionalBody(w, r, &req) {
		return
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("challenge_id")); req.ChallengeID == uuid.Nil && raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpapi.InvalidField(w, r, "challenge_id", "must be a UUID")
			return
		}
		req.ChallengeID = id
	}
	if req.ChallengeID == uuid.Nil {
		httpapi.InvalidField(w, r, "challenge_id", "is required")
		return
	}
	if supervisor.WriteError(w, r, supervisor.Move(r.Context(), h.d, sup, wk, req.ChallengeID)) {
		return
	}
	h.writeWorker(w, r, sup, wk.ID)
}

func (h *handler) fleetArchive(w http.ResponseWriter, r *http.Request) {
	sup, wk, ok := h.worker(w, r)
	if !ok {
		return
	}
	if supervisor.WriteError(w, r, supervisor.ArchiveWorker(r.Context(), h.d, sup, wk.ID)) {
		return
	}
	h.writeWorker(w, r, sup, wk.ID)
}
