package competition

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/challenge"
	compsync "github.com/yorukot/centrum/backend/internal/competition/sync"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// loadSyncStatus builds the SyncStatus of a competition with up to limit recent runs.
func (h *handler) loadSyncStatus(ctx context.Context, c store.Competition, limit int) (api.SyncStatus, error) {
	out := api.SyncStatus{
		CompetitionID: c.ID, ProviderKind: domain.ProviderKind(c.ProviderKind), SyncEnabled: c.SyncEnabled,
		SyncIntervalSeconds: c.SyncIntervalSeconds, LastSyncStartedAt: c.LastSyncStartedAt,
		LastSyncFinishedAt: c.LastSyncFinishedAt, LastSyncError: c.LastSyncError,
		LastSuccessfulSyncAt: c.LastSuccessfulSyncAt, NextSyncAt: c.NextSyncAt, RecentRuns: []api.SyncRun{},
	}
	if c.LastSyncStatus != nil {
		s := domain.SyncRunStatus(*c.LastSyncStatus)
		out.LastSyncStatus = &s
	}
	running, err := h.d.Queries.SyncGetRunningRun(ctx, c.ID)
	switch {
	case err == nil:
		run := compsync.ToAPIRun(running.CompetitionSyncRun, running.TriggeredByName)
		out.CurrentRun = &run
	case !db.IsNoRows(err):
		return out, err
	}
	rows, err := h.d.Queries.SyncListRuns(ctx, store.SyncListRunsParams{CompetitionID: c.ID, RowLimit: int32(limit)})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.RecentRuns = append(out.RecentRuns, compsync.ToAPIRun(r.CompetitionSyncRun, r.TriggeredByName))
	}
	return out, nil
}

func (h *handler) syncStatus(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	limit, ok := httpapi.QueryInt(w, r, "limit", 20, 1, 100)
	if !ok {
		return
	}
	st, err := h.loadSyncStatus(r.Context(), comp, limit)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, st)
}

func (h *handler) triggerSync(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	if domain.ProviderKind(comp.ProviderKind) == domain.ProviderManual {
		httpapi.Conflict(w, r, httpapi.ProblemNotSyncable, "Manual competitions have no provider to synchronise with.")
		return
	}
	if comp.ArchivedAt != nil {
		httpapi.Conflict(w, r, httpapi.ProblemNotSyncable, "Archived competitions are not synchronised; unarchive it first.")
		return
	}
	// The run outlives the request.
	run, err := h.engine.Start(context.WithoutCancel(r.Context()), comp.ID, domain.SyncTriggerManual, &p.UserID)
	switch {
	case errors.Is(err, compsync.ErrInProgress):
		httpapi.Conflict(w, r, httpapi.ProblemSyncInProgress, "A synchronisation of this competition is already running.")
		return
	case errors.Is(err, compsync.ErrNotSyncable):
		httpapi.Conflict(w, r, httpapi.ProblemNotSyncable, "This competition cannot be synchronised.")
		return
	case errors.Is(err, compsync.ErrShuttingDown):
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, httpapi.ProblemUnavailable, "The server is shutting down; try again shortly.")
		return
	case err != nil:
		httpapi.Internal(w, r, err)
		return
	}
	name := p.DisplayName
	httpapi.WriteJSON(w, http.StatusAccepted, compsync.ToAPIRun(run, &name))
}

// --- categories and overview ----------------------------------------------------------

func (h *handler) loadCategories(ctx context.Context, competitionID uuid.UUID) ([]api.CategoryStats, error) {
	stats, err := h.d.Queries.CompetitionCategoryStats(ctx, competitionID)
	if err != nil {
		return nil, err
	}
	agents, err := h.d.Queries.CompetitionCategoryActiveAgents(ctx, store.CompetitionCategoryActiveAgentsParams{
		CompetitionID: competitionID, SeenAfter: h.seenAfter(),
	})
	if err != nil {
		return nil, err
	}
	active := make(map[string]int64, len(agents))
	for _, a := range agents {
		active[a.Name] = a.ActiveAgentCount
	}
	out := make([]api.CategoryStats, 0, len(stats))
	for _, s := range stats {
		out = append(out, api.CategoryStats{
			Name: s.Name, ChallengeCount: s.ChallengeCount, OfficialSolvedCount: s.OfficialSolvedCount,
			InternalSolvedCount: s.InternalSolvedCount,
			ActiveAgentCount:    active[s.Name], PointsTotal: s.PointsTotal,
		})
	}
	return out, nil
}

func (h *handler) seenAfter() time.Time { return h.d.Now().Add(-h.d.Config.StaleAfter) }

func (h *handler) categories(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	cats, err := h.loadCategories(r.Context(), comp.ID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(cats, nil))
}

func (h *handler) overview(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	ov, err := h.buildOverview(r.Context(), comp, h.d.Now())
	if db.IsNoRows(err) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, ov)
}

func (h *handler) buildOverview(ctx context.Context, comp store.Competition, now time.Time) (api.CompetitionOverview, error) {
	var ov api.CompetitionOverview
	full, err := h.loadFull(ctx, comp.ID)
	if err != nil {
		return ov, err
	}
	t := challenge.TimesAt(h.d.Config, now)
	rows, err := challenge.LoadSummaries(ctx, h.d.Queries, comp.ID, challenge.Filter{IncludeMissing: true}, t)
	if err != nil {
		return ov, err
	}
	cats, err := h.loadCategories(ctx, comp.ID)
	if err != nil {
		return ov, err
	}
	agents, err := h.d.Queries.CompetitionAgentCounts(ctx, store.CompetitionAgentCountsParams{
		CompetitionID: comp.ID, SeenAfter: t.SeenAfter, HumanActiveAfter: t.StallBefore,
	})
	if err != nil {
		return ov, err
	}
	sync, err := h.loadSyncStatus(ctx, comp, 5)
	if err != nil {
		return ov, err
	}
	ov = api.CompetitionOverview{
		Competition: full, GeneratedAt: now, Categories: cats,
		ActiveAgentCount: agents.ActiveAgents, RecentlySeenAgentCount: agents.RecentlySeenAgents,
		ActiveHumanCount: agents.ActiveHumans, Sync: sync,
	}
	ov.Totals, ov.Progress, ov.Attention, ov.WorkingOn = Summarize(rows)
	return ov, nil
}

// Summarize computes the overview totals, progress counts and lists (see
// CompetitionOverview in openapi.yaml).
//
// Totals and progress counts count every challenge (progress counts present
// ones only). The lists hold one row per workspace (merged challenges are
// never listed separately): its primary's row when the primary is present
// and not done, otherwise its first present member that is not done (rows
// are in the default order). Progress and attention are the workspace's, so
// the representative carries them. attention: rows with attention reasons,
// most urgent first; working_on: active rows, most recent progress first.
func Summarize(rows []challenge.Row) (api.ChallengeTotals, api.ProgressCounts, []api.ChallengeSummary, []api.ChallengeSummary) {
	var totals api.ChallengeTotals
	var progress api.ProgressCounts
	rep := map[uuid.UUID]challenge.Row{}
	var order []uuid.UUID
	for _, r := range rows {
		totals.Challenges++
		if r.ProviderPresence != domain.PresencePresent {
			totals.Missing++
			continue
		}
		totals.Present++
		if r.OfficialStatus == domain.OfficialSolved {
			totals.OfficialSolved++
		}
		if r.Status == domain.ChallengeSolved {
			totals.InternalSolved++
		} else {
			totals.Unsolved++
		}
		switch r.ProgressState {
		case domain.ProgressDone:
			progress.Done++
			continue
		case domain.ProgressActive:
			progress.Active++
		case domain.ProgressStalled:
			progress.Stalled++
		default:
			progress.Idle++
		}
		ws := r.WorkspaceChallengeID
		cur, seen := rep[ws]
		if !seen {
			order = append(order, ws)
		}
		if !seen || (r.MergedIntoID == nil && cur.MergedIntoID != nil) {
			rep[ws] = r
		}
	}
	var attention, working []challenge.Row
	for _, ws := range order {
		r := rep[ws]
		if len(r.Attention) > 0 {
			attention = append(attention, r)
		}
		if r.ProgressState == domain.ProgressActive {
			working = append(working, r)
		}
	}
	challenge.SortRows(attention, "attention", true)
	challenge.SortRows(working, "last_progress", true)
	return totals, progress, challenge.Summaries(attention), challenge.Summaries(working)
}
