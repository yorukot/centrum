package activity

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Register mounts GET /challenges/{challengeId}/activities. The activity
// package is part of app.Deps, so it takes explicit dependencies instead of
// *app.Deps (which would be an import cycle).
func Register(rt httpapi.Routers, q *store.Queries, authz *httpapi.Authorizer) {
	h := &handler{q: q, authz: authz}
	rt.Any.Get("/challenges/{challengeId}/activities", h.listForChallenge)
}

type handler struct {
	q     *store.Queries
	authz *httpapi.Authorizer
}

type cursor struct {
	ID uuid.UUID `json:"id"`
}

func (h *handler) listForChallenge(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.authz.Challenge(w, r)
	if !ok {
		return
	}
	limit, ok := httpapi.QueryLimit(w, r, httpapi.DefaultLimit, httpapi.MaxLimit)
	if !ok {
		return
	}
	var cur cursor
	present, ok := httpapi.QueryCursor(w, r, &cur)
	if !ok {
		return
	}
	// The union over the workspace's members; each item keeps its challenge_id.
	params := store.ActivityListForChallengeParams{WorkspaceID: scope.WorkspaceID(), RowLimit: int32(limit + 1)}
	if present {
		params.BeforeID = &cur.ID
	}
	rows, err := h.q.ActivityListForChallenge(r.Context(), params)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	items := make([]api.Activity, 0, len(rows))
	for _, row := range rows {
		items = append(items, ToAPI(row))
	}
	var next *string
	if hasMore {
		next = httpapi.NextCursor(true, cursor{ID: rows[len(rows)-1].Activity.ID})
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, next))
}

// ToAPI converts a listed activity row to its wire type.
func ToAPI(row store.ActivityListForChallengeRow) api.Activity {
	a := row.Activity
	return api.Activity{
		ID:            a.ID,
		TeamID:        a.TeamID,
		CompetitionID: a.CompetitionID,
		ChallengeID:   a.ChallengeID,
		Actor: api.ActorFromColumns(a.ActorKind, a.ActorUserID, row.ActorUserName,
			a.ActorAgentID, row.ActorAgentName, row.ActorAgentOwnerID, row.ActorAgentOwnerName),
		Kind:      domain.ActivityKind(a.Kind),
		Data:      a.Data,
		CreatedAt: a.CreatedAt,
	}
}
