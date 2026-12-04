// Package prompt implements the team prompt library: Markdown prompts shared
// by a team (docs/src/content/docs/product/prompts.md). Each user may pick one
// prompt of the team as their own default (user_default_prompts; is_default
// in responses is computed for the caller): every AGENTS.md of the agents
// they own ends with it (internal/agent).
//
// Humans only (agents get 403 agent-forbidden through rt.Human). Any team
// member may create, edit and delete any prompt of the team; prompts of other
// teams answer 404. Deleting archives the prompt (soft delete): it disappears
// from every endpoint and stops being anyone's default. Every change of the
// prompt publishes prompt.updated {prompt_id}; a change of the caller's
// default alone publishes nothing (defaults are personal and the broker only
// delivers to whole teams).
// Prompts record no activities: activities are listed per challenge only.
package prompt

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Limits (see the prompts operations in openapi.yaml).
const (
	MaxTitleLength  = 200       // characters
	MaxContentBytes = 64 * 1024 // UTF-8 bytes
	ExcerptLength   = 200       // characters
)

// Register mounts the prompt library endpoints.
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Human.Get("/prompts", h.list)
	rt.Human.Post("/prompts", h.create)
	rt.Human.Get("/prompts/{promptId}", h.get)
	rt.Human.Patch("/prompts/{promptId}", h.update)
	rt.Human.Delete("/prompts/{promptId}", h.delete)
}

type handler struct {
	d *app.Deps
}

type cursor struct {
	At time.Time `json:"at"`
	ID uuid.UUID `json:"id"`
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.d.Authz.ListingTeam(w, r)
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
	params := store.PromptListParams{TeamID: teamID, RowLimit: int32(limit + 1)}
	if present {
		params.CursorAt, params.CursorID = &cur.At, &cur.ID
	}
	rows, err := h.d.Queries.PromptList(r.Context(), params)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	def, err := h.userDefault(r, teamID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items := make([]api.PromptSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, api.PromptSummary{
			ID: row.ID, TeamID: row.TeamID, Title: row.Title, Excerpt: Excerpt(row.Head), IsDefault: row.ID == def,
			CreatedBy: userRef(row.CreatedByUserID, row.CreatedByName),
			UpdatedBy: userRef(row.UpdatedByUserID, row.UpdatedByName),
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	var next *string
	if hasMore {
		last := rows[len(rows)-1]
		next = httpapi.NextCursor(true, cursor{At: last.UpdatedAt, ID: last.ID})
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, next))
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	var req api.CreatePromptRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	httpapi.DefaultTeamID(r, &req.TeamID) // optional: the workspace
	req.Title = strings.TrimSpace(req.Title)
	var v httpapi.Validator
	v.Check(req.TeamID != uuid.Nil, "team_id", "is required")
	validateTitle(&v, req.Title)
	validateContent(&v, req.Content)
	if v.Failed(w, r) || !h.d.Authz.Team(w, r, req.TeamID) {
		return
	}
	id, err := uuid.NewV7()
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	err = h.d.InTx(r.Context(), func(q *store.Queries) error {
		now := h.d.Now()
		if err := q.PromptCreate(r.Context(), store.PromptCreateParams{
			ID: id, TeamID: req.TeamID, Title: req.Title, Content: req.Content, UserID: &p.UserID, Now: now,
		}); err != nil || !req.IsDefault {
			return err
		}
		return q.PromptSetUserDefault(r.Context(), store.PromptSetUserDefaultParams{
			UserID: p.UserID, TeamID: req.TeamID, PromptID: id, Now: now,
		})
	})
	if db.IsForeignKeyViolation(err, "") { // the team (or the user) was deleted meanwhile
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	h.d.Broker.Publish(realtime.PromptUpdated(req.TeamID, id))
	h.write(w, r, http.StatusCreated, id)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := httpapi.PathUUID(w, r, "promptId")
	if !ok {
		return
	}
	h.write(w, r, http.StatusOK, id)
}

var errNotFound = errors.New("prompt not found")

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	id, ok := httpapi.PathUUID(w, r, "promptId")
	if !ok {
		return
	}
	var req api.UpdatePromptRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	v.Check(req.Title != nil || req.Content != nil || req.IsDefault != nil, "title", "at least one field is required")
	if req.Title != nil {
		*req.Title = strings.TrimSpace(*req.Title)
		validateTitle(&v, *req.Title)
	}
	if req.Content != nil {
		validateContent(&v, *req.Content)
	}
	// Answer 404 before 422 for prompts the caller cannot see.
	teamID, found, err := h.teamOf(r, id)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if !found {
		httpapi.NotFound(w, r)
		return
	}
	if v.Failed(w, r) {
		return
	}
	edited := req.Title != nil || req.Content != nil
	err = h.d.InTx(r.Context(), func(q *store.Queries) error {
		if _, err := q.PromptLock(r.Context(), id); db.IsNoRows(err) { // serialises with archiving
			return errNotFound
		} else if err != nil {
			return err
		}
		now := h.d.Now()
		if edited {
			if err := q.PromptUpdate(r.Context(), store.PromptUpdateParams{
				ID: id, Title: req.Title, Content: req.Content, UserID: &p.UserID, Now: now,
			}); err != nil {
				return err
			}
		}
		switch {
		case req.IsDefault == nil:
			return nil
		case *req.IsDefault:
			return q.PromptSetUserDefault(r.Context(), store.PromptSetUserDefaultParams{
				UserID: p.UserID, TeamID: teamID, PromptID: id, Now: now,
			})
		default:
			return q.PromptClearUserDefault(r.Context(), store.PromptClearUserDefaultParams{UserID: p.UserID, PromptID: id})
		}
	})
	if errors.Is(err, errNotFound) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if edited { // a change of the caller's default alone is personal: no event
		h.d.Broker.Publish(realtime.PromptUpdated(teamID, id))
	}
	h.write(w, r, http.StatusOK, id)
}

func (h *handler) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := httpapi.PathUUID(w, r, "promptId")
	if !ok {
		return
	}
	teamID, found, err := h.teamOf(r, id)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if !found {
		httpapi.NotFound(w, r)
		return
	}
	err = h.d.InTx(r.Context(), func(q *store.Queries) error {
		if _, err := q.PromptLock(r.Context(), id); db.IsNoRows(err) {
			return errNotFound
		} else if err != nil {
			return err
		}
		if err := q.PromptArchive(r.Context(), store.PromptArchiveParams{ID: id, Now: h.d.Now()}); err != nil {
			return err
		}
		return q.PromptClearDefaultsOf(r.Context(), id)
	})
	if errors.Is(err, errNotFound) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	h.d.Broker.Publish(realtime.PromptUpdated(teamID, id))
	httpapi.NoContent(w)
}

// userDefault returns the caller's default prompt in teamID (uuid.Nil: none).
func (h *handler) userDefault(r *http.Request, teamID uuid.UUID) (uuid.UUID, error) {
	id, err := h.d.Queries.PromptUserDefaultID(r.Context(), store.PromptUserDefaultIDParams{
		UserID: httpapi.MustPrincipal(r).UserID, TeamID: teamID,
	})
	if db.IsNoRows(err) {
		return uuid.Nil, nil
	}
	return id, err
}

// teamOf returns the team of a live prompt the caller may see (found is false
// for unknown, archived and other teams' prompts alike).
func (h *handler) teamOf(r *http.Request, id uuid.UUID) (uuid.UUID, bool, error) {
	row, err := h.d.Queries.PromptGet(r.Context(), id)
	if db.IsNoRows(err) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	if !httpapi.MustPrincipal(r).InTeam(row.Prompt.TeamID) {
		return uuid.Nil, false, nil
	}
	return row.Prompt.TeamID, true, nil
}

// write answers with the prompt (404 when it is gone or in another team).
func (h *handler) write(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) {
	row, err := h.d.Queries.PromptGet(r.Context(), id)
	if db.IsNoRows(err) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	pr := row.Prompt
	if !httpapi.MustPrincipal(r).InTeam(pr.TeamID) {
		httpapi.NotFound(w, r)
		return
	}
	def, err := h.userDefault(r, pr.TeamID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, status, api.Prompt{
		ID: pr.ID, TeamID: pr.TeamID, Title: pr.Title, Content: pr.Content, IsDefault: pr.ID == def,
		CreatedBy: userRef(pr.CreatedByUserID, row.CreatedByName),
		UpdatedBy: userRef(pr.UpdatedByUserID, row.UpdatedByName),
		CreatedAt: pr.CreatedAt, UpdatedAt: pr.UpdatedAt,
	})
}

func validateTitle(v *httpapi.Validator, title string) {
	v.Length("title", title, 1, MaxTitleLength)
	v.Check(!strings.ContainsRune(title, 0), "title", "must not contain NUL characters")
}

func validateContent(v *httpapi.Validator, content string) {
	v.Check(len(content) <= MaxContentBytes, "content", "must be at most 65536 bytes")
	v.Check(!strings.ContainsRune(content, 0), "content", "must not contain NUL characters")
}

// userRef builds the author reference (nil when the user no longer exists).
func userRef(id *uuid.UUID, name *string) *api.UserRef {
	if id == nil || name == nil {
		return nil
	}
	return &api.UserRef{ID: *id, DisplayName: *name}
}

// Excerpt returns the start of content as one line: whitespace collapsed, at
// most ExcerptLength characters, with "…" when cut.
func Excerpt(content string) string {
	s := strings.Join(strings.FieldsFunc(content, unicode.IsSpace), " ")
	if utf8.RuneCountInString(s) <= ExcerptLength {
		return s
	}
	r := []rune(s)
	return strings.TrimRightFunc(string(r[:ExcerptLength-1]), unicode.IsSpace) + "…"
}
