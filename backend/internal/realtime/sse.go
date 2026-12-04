package realtime

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// DefaultHeartbeat is the interval of ": ping" comments.
const DefaultHeartbeat = 25 * time.Second

// Handler serves GET /events.
type Handler struct {
	Broker    *Broker
	Queries   *store.Queries
	Heartbeat time.Duration
}

// Register mounts GET /events (human sessions only). realtime is part of
// app.Deps, so unlike domain packages it takes explicit dependencies.
func Register(rt httpapi.Routers, b *Broker, q *store.Queries) {
	h := &Handler{Broker: b, Queries: q, Heartbeat: DefaultHeartbeat}
	rt.Human.Get("/events", h.ServeHTTP)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	teamID := p.Workspace() // team_id is optional: the workspace by default
	if raw := r.URL.Query().Get("team_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpapi.BadRequest(w, r, `Query parameter "team_id" must be a UUID.`)
			return
		}
		teamID = id
	}
	if teamID == uuid.Nil || !p.InTeam(teamID) {
		httpapi.NotFound(w, r)
		return
	}

	rc := http.NewResponseController(w)
	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream")
	hdr.Set("Cache-Control", "no-cache, no-store")
	hdr.Set("Connection", "keep-alive")
	hdr.Set("X-Accel-Buffering", "no")

	sub := h.Broker.Subscribe(teamID)
	defer sub.Close()

	w.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(w, "retry: 3000\n: connected\n\n"); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		httpapi.LoggerFrom(r.Context()).Warn("sse: response does not support flushing", slog.Any("error", err))
		return
	}

	interval := h.Heartbeat
	if interval <= 0 {
		interval = DefaultHeartbeat
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.Events():
			if !ok {
				return // dropped (slow consumer) or broker closed: the client reconnects
			}
			data, err := json.Marshal(ev)
			if err != nil {
				httpapi.LoggerFrom(ctx).Error("sse: marshal event", slog.Any("error", err), slog.String("type", string(ev.Type)))
				continue
			}
			if _, err := fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", ev.ID, ev.Type, data); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		case <-ticker.C:
			// Stop streaming after logout or session expiry, and to users
			// removed from the team since they connected.
			if h.Queries != nil {
				active, err := h.Queries.AuthSessionActive(ctx, p.SessionID)
				if err == nil && !active {
					return
				}
				member, err := h.Queries.AuthzIsTeamMember(ctx, store.AuthzIsTeamMemberParams{TeamID: teamID, UserID: p.UserID})
				if err == nil && !member {
					return
				}
			}
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}
