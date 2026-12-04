package flags

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Register mounts the flag endpoints of the JSON API (humans only; agents
// propose through /me/flags) and the interrupted-submission sweep.
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Human.Get("/flags", h.list)                                   // listFlags
	rt.Human.Get("/challenges/{challengeId}/flags", h.listChallenge) // listChallengeFlags
	rt.Human.Post("/challenges/{challengeId}/flags", h.create)       // createFlag
	rt.Human.Post("/flags/{flagId}/submit", h.submit)                // submitFlag
	rt.Human.Post("/flags/{flagId}/dismiss", h.dismiss)              // dismissFlag
	rt.Human.Post("/flags/{flagId}/verdict", h.verdict)              // setFlagVerdict
	d.Background.Add("flag-sweep", sweepLoop(d))
}

type handler struct {
	d *app.Deps
}

// WriteError maps the errors of the flag operations to problems.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpapi.NotFound(w, r)
	case errors.Is(err, ErrChecked):
		httpapi.Conflict(w, r, httpapi.ProblemFlagChecked,
			"The flag already has a verdict; Centrum never sends a judged value again.")
	case errors.Is(err, ErrSubmitting):
		httpapi.Conflict(w, r, httpapi.ProblemFlagSubmitting, "A submission of this flag is in progress.")
	case errors.Is(err, ErrNotSubmittable):
		httpapi.Conflict(w, r, httpapi.ProblemNotSubmittable,
			"Centrum cannot submit flags for this challenge; try the flag on the CTF and record the verdict by hand.")
	case errors.Is(err, ErrProviderManaged):
		httpapi.Conflict(w, r, httpapi.ProblemProviderManaged,
			"The competition provider checks flags of this challenge; submit the flag instead.")
	case errors.Is(err, ErrStatusChanged):
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The flag changed in the meantime; reload it.")
	default:
		httpapi.Internal(w, r, err)
	}
}

// flag loads the {flagId} flag of one of the caller's teams (404 otherwise).
func (h *handler) flag(w http.ResponseWriter, r *http.Request) (Row, bool) {
	id, ok := httpapi.PathUUID(w, r, "flagId")
	if !ok {
		return Row{}, false
	}
	row, err := Detail(r.Context(), h.d.Queries, id)
	if errors.Is(err, ErrNotFound) {
		httpapi.NotFound(w, r)
		return row, false
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return row, false
	}
	if !h.d.Authz.Team(w, r, row.Flag.TeamID) {
		return row, false
	}
	return row, true
}

type cursor struct {
	At time.Time `json:"at"`
	ID uuid.UUID `json:"id"`
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	teamID, ok := h.d.Authz.ListingTeam(w, r)
	if !ok {
		return
	}
	var statuses []string
	for _, raw := range r.URL.Query()["status"] {
		for _, s := range strings.Split(raw, ",") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if !domain.FlagStatus(s).Valid() {
				httpapi.BadRequest(w, r, `Query parameter "status" must be one of pending, submitting, correct, incorrect, already_solved, rate_limited, error, dismissed.`)
				return
			}
			statuses = append(statuses, s)
		}
	}
	competitionID, ok := httpapi.QueryUUID(w, r, "competition_id")
	if !ok {
		return
	}
	challengeID, ok := httpapi.QueryUUID(w, r, "challenge_id")
	if !ok {
		return
	}
	if competitionID != nil {
		c, err := h.d.Queries.AuthzGetCompetition(ctx, *competitionID)
		if err != nil || c.TeamID != teamID {
			httpapi.NotFound(w, r)
			return
		}
	}
	if challengeID != nil {
		scope, err := httpapi.LoadChallengeScope(ctx, h.d.Queries, *challengeID)
		if err != nil || scope.TeamID() != teamID {
			httpapi.NotFound(w, r)
			return
		}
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
	params := store.FlagListTeamParams{TeamID: teamID, CompetitionID: competitionID, ChallengeID: challengeID,
		Statuses: statuses, RowLimit: int32(limit + 1)}
	if present {
		params.CursorAt, params.CursorID = &cur.At, &cur.ID
	}
	rows, err := h.d.Queries.FlagListTeam(ctx, params)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	details, err := Details(ctx, h.d.Queries, ids)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	counts, err := h.d.Queries.FlagCountTeam(ctx, store.FlagCountTeamParams{
		TeamID: teamID, CompetitionID: competitionID, ChallengeID: challengeID,
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	out := api.FlagList{Items: make([]api.Flag, 0, len(details)), Counts: Counts(counts)}
	for _, d := range details {
		out.Items = append(out.Items, ToAPI(d))
	}
	if hasMore {
		last := rows[len(rows)-1]
		out.NextCursor = httpapi.NextCursor(true, cursor{At: last.CreatedAt, ID: last.ID})
	}
	httpapi.WriteJSON(w, http.StatusOK, out)
}

func (h *handler) listChallenge(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	rows, err := WorkspaceFlags(r.Context(), h.d.Queries, scope.WorkspaceID(), WorkspaceListLimit)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	out := api.FlagList{Items: make([]api.Flag, 0, len(rows))}
	for _, row := range rows {
		out.Items = append(out.Items, ToAPI(row))
		out.Counts.Add(status(row), 1)
	}
	httpapi.WriteJSON(w, http.StatusOK, out)
}

// WorkspaceFlags lists the flags of a workspace's challenges, newest first.
func WorkspaceFlags(ctx context.Context, q *store.Queries, workspaceID uuid.UUID, limit int) ([]Row, error) {
	list, err := q.FlagListWorkspace(ctx, store.FlagListWorkspaceParams{WorkspaceID: workspaceID, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(list))
	for _, f := range list {
		ids = append(ids, f.ID)
	}
	return Details(ctx, q, ids)
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	var req api.CreateFlagRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	value, msg := NormalizeValue(req.Value)
	if msg != "" {
		v.Add("value", msg)
	}
	note, msg := NormalizeNote(req.Note)
	if msg != "" {
		v.Add("note", msg)
	}
	if v.Failed(w, r) {
		return
	}
	res, err := Propose(ctx, h.d, &scope, p, ProposeInput{Value: value, Note: note})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	row := res.Row
	submit := req.Submit == nil || *req.Submit
	if submit && CanSubmit(row) && status(row).Submittable() {
		row, err = Submit(ctx, h.d, row, p.UserID)
		if err != nil && !errors.Is(err, ErrChecked) && !errors.Is(err, ErrSubmitting) && !errors.Is(err, ErrStatusChanged) {
			WriteError(w, r, err)
			return
		}
		// A concurrent submission or verdict: return the flag as it is now.
	}
	code := http.StatusOK
	if res.Created {
		code = http.StatusCreated
	}
	httpapi.WriteJSON(w, code, api.FlagCreated{Flag: ToAPI(row), Duplicate: !res.Created})
}

func (h *handler) submit(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	row, ok := h.flag(w, r)
	if !ok {
		return
	}
	row, err := Submit(r.Context(), h.d, row, p.UserID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, ToAPI(row))
}

func (h *handler) dismiss(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	row, ok := h.flag(w, r)
	if !ok {
		return
	}
	var req api.DismissFlagRequest
	if !httpapi.DecodeOptionalJSON(w, r, &req) {
		return
	}
	message, msg := NormalizeMessage(req.Message)
	if msg != "" {
		httpapi.InvalidField(w, r, "message", msg)
		return
	}
	row, err := Dismiss(r.Context(), h.d, row, p.UserID, message)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, ToAPI(row))
}

func (h *handler) verdict(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	row, ok := h.flag(w, r)
	if !ok {
		return
	}
	var req api.FlagVerdictRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	v.Check(req.Verdict.Valid(), "verdict", "must be correct or incorrect")
	message, msg := NormalizeMessage(req.Message)
	if msg != "" {
		v.Add("message", msg)
	}
	if v.Failed(w, r) {
		return
	}
	row, err := SetVerdict(r.Context(), h.d, row, p.UserID, req.Verdict, message)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, ToAPI(row))
}
