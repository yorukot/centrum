// Package competition implements competitions: create/list/get/update/archive,
// the overview and category aggregates, and the manual sync trigger and sync
// status endpoints. Provider adapters live in competition/provider/*, the sync
// engine and scheduler in competition/sync (package compsync).
package competition

import (
	"github.com/yorukot/centrum/backend/internal/app"
	compsync "github.com/yorukot/centrum/backend/internal/competition/sync"
	"github.com/yorukot/centrum/backend/internal/httpapi"

	// Provider adapters register themselves with provider.Register in init().
	_ "github.com/yorukot/centrum/backend/internal/competition/provider/ctfd"
	_ "github.com/yorukot/centrum/backend/internal/competition/provider/manual"
)

// Register mounts the competition endpoints and registers the sync scheduler
// as a background service (started by cmd/server, not by tests).
func Register(rt httpapi.Routers, d *app.Deps) {
	engine := compsync.New(d)
	d.Background.Add("competition-sync", engine.Run)
	h := &handler{d: d, engine: engine}

	rt.Any.Get("/competitions", h.list)                                  // listCompetitions
	rt.Human.Post("/competitions", h.create)                             // createCompetition
	rt.Any.Get("/competitions/{competitionId}", h.get)                   // getCompetition
	rt.Human.Patch("/competitions/{competitionId}", h.update)            // updateCompetition
	rt.Human.Delete("/competitions/{competitionId}", h.archive)          // archiveCompetition (admin)
	rt.Any.Get("/competitions/{competitionId}/sync", h.syncStatus)       // getCompetitionSync
	rt.Human.Post("/competitions/{competitionId}/sync", h.triggerSync)   // triggerCompetitionSync
	rt.Any.Get("/competitions/{competitionId}/overview", h.overview)     // getCompetitionOverview
	rt.Any.Get("/competitions/{competitionId}/categories", h.categories) // listCompetitionCategories
}

type handler struct {
	d      *app.Deps
	engine *compsync.Engine
}
