// Package server assembles the HTTP handler: global middleware, the /api/v1
// router, the route groups, and every domain package's Register function.
//
// A domain adds its routes in its own package's Register function, which is
// called below (docs/src/content/docs/server/structure.md, "Packages").
package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/agent"
	"github.com/yorukot/centrum/backend/internal/agentapi"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/attachment"
	"github.com/yorukot/centrum/backend/internal/auth"
	"github.com/yorukot/centrum/backend/internal/challenge"
	"github.com/yorukot/centrum/backend/internal/competition"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/flags"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/integration"
	"github.com/yorukot/centrum/backend/internal/message"
	"github.com/yorukot/centrum/backend/internal/participation"
	"github.com/yorukot/centrum/backend/internal/prompt"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/supervisor"
	"github.com/yorukot/centrum/backend/internal/team"
	"github.com/yorukot/centrum/backend/internal/web"
)

// APIPrefix is the prefix of every public endpoint.
const APIPrefix = "/api/v1"

// NewHandler builds the complete HTTP handler. Background services are
// registered on d.Background but not started.
func NewHandler(d *app.Deps) http.Handler {
	r := chi.NewRouter()
	https := strings.HasPrefix(strings.ToLower(d.Config.PublicURL), "https://")
	r.Use(httpapi.RequestID, httpapi.Logger(d.Logger), httpapi.Recoverer, httpapi.SecurityHeaders(https))
	// Every path outside /api/ is the web app (internal/web).
	r.NotFound(web.Handler(web.Build(), http.HandlerFunc(httpapi.RouteNotFound)).ServeHTTP)
	r.MethodNotAllowed(httpapi.MethodNotAllowed)

	authn := auth.NewService(d)
	r.Route(APIPrefix, func(r chi.Router) {
		// FillJSON: avatar_url on every user object (see internal/avatar).
		r.Use(httpapi.Authenticate(authn, d.Config.CookieSecure), httpapi.CSRF, httpapi.FillJSON(d.Avatars.Fill))
		r.NotFound(httpapi.RouteNotFound)
		r.MethodNotAllowed(httpapi.MethodNotAllowed)
		rt := httpapi.NewRouters(r)

		registerSystem(rt, d)

		// Foundation (implemented).
		auth.Register(rt, d)
		team.Register(rt, d)
		activity.Register(rt, d.Queries, d.Authz)
		realtime.Register(rt, d.Broker, d.Queries)

		// Competitions domain (backend-competitions agent).
		competition.Register(rt, d)
		integration.Register(rt, d)
		challenge.Register(rt, d)
		attachment.Register(rt, d)

		// Collaboration domain (backend-collab agent).
		agent.Register(rt, d)
		participation.Register(rt, d)
		message.Register(rt, d)
		// Agent layer (/me/..., agents only) on top of the collaboration domain,
		// and supervisors (/supervisors/... for humans, /me/fleet/... in agentapi).
		agentapi.Register(rt, d)
		supervisor.Register(rt, d)

		// Team prompt library.
		prompt.Register(rt, d)

		// Flags: human review and submission (agents propose via /me/flags).
		flags.Register(rt, d)
	})
	return r
}

func registerSystem(rt httpapi.Routers, d *app.Deps) {
	rt.Public.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := d.Pool.Ping(ctx); err != nil {
			httpapi.WriteError(w, r, http.StatusServiceUnavailable, httpapi.ProblemUnavailable, "The database is unavailable.")
			return
		}
		httpapi.WriteJSON(w, http.StatusOK, api.Health{Status: "ok"})
	})
	rt.Public.Get("/info", func(w http.ResponseWriter, r *http.Request) {
		workspaceExists, err := d.Queries.AuthWorkspaceExists(r.Context())
		if err != nil {
			httpapi.Internal(w, r, err)
			return
		}
		httpapi.WriteJSON(w, http.StatusOK, api.ServerInfo{
			SetupRequired:              !workspaceExists,
			Version:                    config.Version,
			PublicURL:                  d.Config.PublicURL,
			AllowSignup:                d.Config.AllowSignup,
			StaleAfterSeconds:          int(d.Config.StaleAfter.Seconds()),
			StallAfterSeconds:          int(d.Config.StallAfter.Seconds()),
			UnansweredRequestSeconds:   int(d.Config.UnansweredRequestAfter.Seconds()),
			DefaultSyncIntervalSeconds: int(d.Config.SyncInterval.Seconds()),
			MaxUploadBytes:             d.Config.MaxUploadBytes,
		})
	})
}
