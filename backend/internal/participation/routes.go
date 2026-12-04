// Package participation implements agent participation (join, resume,
// update status/objective, leave), heartbeats, the participants list with
// computed freshness, and an agent's participations across challenges.
// Humans have no participation endpoints (403 agent-only): they become
// participants automatically when they publish a message or upload an
// artifact (Join with EnsureOnly, called by those packages).
//
// Participations belong to the workspace of a challenge (its primary when it
// was merged): every endpoint addressed to a merged challenge operates on the
// workspace's participations; writes run in workspace.InTx.
//
// Presence rules (docs/src/content/docs/server/progress.md,
// "Activity and presence"):
// joins, status/objective changes and leaving are meaningful activity and go
// through activity.Recorder inside the transaction; heartbeats and every other
// read only touch last_seen_at.
package participation

import (
	"errors"
	"net/http"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// Register mounts the participation endpoints.
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Any.Get("/challenges/{challengeId}/participants", h.list)
	rt.Agent.Put("/challenges/{challengeId}/participation", h.join)
	rt.Agent.Patch("/challenges/{challengeId}/participation", h.update)
	rt.Agent.Delete("/challenges/{challengeId}/participation", h.leave)
	rt.Agent.Post("/challenges/{challengeId}/heartbeat", h.heartbeat)
	rt.Any.Get("/agents/{agentId}/challenges", h.listForAgent)
}

type handler struct {
	d *app.Deps
}

func validateInput(v *httpapi.Validator, status *domain.ReportedStatus, objective api.Optional[string]) {
	if status != nil {
		v.Check(status.Valid(), "status", "must be one of working, idle, blocked, finished")
	}
	if objective.Set && !objective.Null {
		v.Length("objective", objective.Value, 0, MaxObjectiveLength)
	}
}

func (h *handler) join(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	var req api.JoinParticipationRequest
	if !httpapi.DecodeOptionalJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	validateInput(&v, req.Status, req.Objective)
	if v.Failed(w, r) {
		return
	}
	var res Result
	err := workspace.InTx(r.Context(), h.d, &scope, workspace.Write, func(q *store.Queries) error {
		var err error
		res, err = Join(r.Context(), h.d, q, scope, p, JoinOptions{Status: req.Status, Objective: req.Objective})
		return err
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	status := http.StatusOK
	if res.Created {
		status = http.StatusCreated
	}
	h.respond(w, r, status, res)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	var req api.UpdateParticipationRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	if req.Status == nil && !req.Objective.Set {
		v.Add("status", "at least one of status or objective is required")
	}
	validateInput(&v, req.Status, req.Objective)
	if v.Failed(w, r) {
		return
	}
	var res Result
	err := workspace.InTx(r.Context(), h.d, &scope, workspace.Write, func(q *store.Queries) error {
		var err error
		res, err = Update(r.Context(), h.d, q, scope, p, req.Status, req.Objective)
		return err
	})
	if errors.Is(err, ErrNotParticipating) {
		httpapi.Conflict(w, r, httpapi.ProblemNotParticipating,
			"Join the challenge first (PUT /challenges/{challengeId}/participation).")
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	h.respond(w, r, http.StatusOK, res)
}

func (h *handler) leave(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	var res Result
	err := workspace.InTx(r.Context(), h.d, &scope, workspace.Write, func(q *store.Queries) error {
		var err error
		res, err = Leave(r.Context(), h.d, q, scope, p)
		return err
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if res.Changed {
		Publish(r.Context(), h.d, res.Participant.ID)
	}
	httpapi.NoContent(w)
}

// respond publishes participation.updated when something changed and writes
// the reloaded participant (with the presence timestamps set by the recorder).
func (h *handler) respond(w http.ResponseWriter, r *http.Request, status int, res Result) {
	if res.Changed {
		Publish(r.Context(), h.d, res.Participant.ID)
	}
	out, _, err := Load(r.Context(), h.d, h.d.Queries, res.Participant.ID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, status, out)
}

func (h *handler) heartbeat(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.d.Authz.Challenge(w, r); !ok { // observes agent presence (throttled)
		return
	}
	httpapi.NoContent(w)
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	includeLeft, ok := httpapi.QueryBool(w, r, "include_left", false)
	if !ok {
		return
	}
	kind, ok := httpapi.QueryEnum(w, r, "kind", domain.ParticipantKind.Valid)
	if !ok {
		return
	}
	var kindStr *string
	if kind != nil {
		s := string(*kind)
		kindStr = &s
	}
	rows, err := h.d.Queries.ParticipationListForChallenge(r.Context(), store.ParticipationListForChallengeParams{
		ChallengeID: scope.WorkspaceID(), IncludeLeft: includeLeft, Kind: kindStr,
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	items := make([]api.Participant, 0, len(rows))
	for _, row := range rows {
		items = append(items, ToAPI(row.ChallengeParticipant, row.UserName, row.AgentName, row.AgentOwnerID,
			row.AgentOwnerName, now, h.d.Config.StaleAfter))
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, nil))
}

func (h *handler) listForAgent(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	agent, ok := h.d.Authz.Agent(w, r)
	if !ok {
		return
	}
	if p.IsAgent() && agent.ID != p.AgentID {
		httpapi.Forbidden(w, r, "Agent tokens may only list their own agent's challenges.")
		return
	}
	includeLeft, ok := httpapi.QueryBool(w, r, "include_left", false)
	if !ok {
		return
	}
	rows, err := h.d.Queries.ParticipationListForAgent(r.Context(), store.ParticipationListForAgentParams{
		AgentID: &agent.ID, IncludeLeft: includeLeft,
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	items := make([]api.AgentParticipation, 0, len(rows))
	for _, row := range rows {
		items = append(items, api.AgentParticipation{
			Participant: ToAPI(row.ChallengeParticipant, nil, &row.AgentName, &row.AgentOwnerID, &row.AgentOwnerName,
				now, h.d.Config.StaleAfter),
			Challenge: api.ChallengeRef{
				ID: row.ChallengeIDRef, CompetitionID: row.ChallengeCompetitionID, Name: row.ChallengeName,
				Category: row.ChallengeCategory, Points: row.ChallengePoints,
				Status: domain.ChallengeStatus(row.ChallengeStatus), OfficialStatus: domain.OfficialStatus(row.ChallengeOfficialStatus),
			},
			Competition: api.CompetitionRef{
				ID: row.ChallengeCompetitionID, Name: row.CompetitionName, ProviderKind: domain.ProviderKind(row.CompetitionProviderKind),
			},
		})
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, nil))
}
