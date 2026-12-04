package agentapi

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/flags"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Flags in the agent layer: agents propose flags (POST /me/flags), never
// submit them; a human does, and the verdict arrives at the agent's next
// check-in (flag_* events, claimed once via flags.report_due).

// ChallengeFlagLimit is how many flags GET /me/challenge shows.
const ChallengeFlagLimit = 50

// flagLimiter bounds new flag proposals per agent: a token bucket of
// perWindow tokens refilled over flagWindow (CENTRUM_FLAG_RATE_LIMIT). In
// memory; a nil limiter allows everything.
type flagLimiter struct {
	mu      sync.Mutex
	limit   rate.Limit
	burst   int
	buckets map[uuid.UUID]*rate.Limiter
}

const flagWindow = 10 * time.Minute

func newFlagLimiter(perWindow int) *flagLimiter {
	if perWindow <= 0 {
		return nil
	}
	return &flagLimiter{limit: rate.Limit(float64(perWindow) / flagWindow.Seconds()), burst: perWindow,
		buckets: map[uuid.UUID]*rate.Limiter{}}
}

// take reserves a token for agent: (nil, wait) when the bucket is empty,
// otherwise a reservation the caller cancels when nothing was created.
func (l *flagLimiter) take(agent uuid.UUID, now time.Time) (*rate.Reservation, time.Duration) {
	if l == nil {
		return nil, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[agent]
	if b == nil {
		if len(l.buckets) >= 100_000 {
			clear(l.buckets) // agents are few; this only bounds memory
		}
		b = rate.NewLimiter(l.limit, l.burst)
		l.buckets[agent] = b
	}
	r := b.ReserveN(now, 1)
	if d := r.DelayFrom(now); d > 0 {
		r.CancelAt(now)
		return nil, d
	}
	return r, 0
}

// flagsList implements GET /me/flags: every flag of the workspace's
// challenges, newest first.
func (h *handler) flagsList(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	_, scope, ok := h.assigned(w, r)
	if !ok {
		return
	}
	rows, err := flags.WorkspaceFlags(r.Context(), h.d.Queries, scope.WorkspaceID(), flags.WorkspaceListLimit)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	out := api.MyFlagList{Items: myFlags(rows, p.AgentID)}
	now := h.d.Now()
	respond(w, r, http.StatusOK, out, func() string { return RenderFlags(out, scope.Challenge.Name, now) })
}

func myFlags(rows []flags.Row, me uuid.UUID) []api.MyFlag {
	out := make([]api.MyFlag, 0, len(rows))
	for _, row := range rows {
		out = append(out, flags.ToMy(row, me))
	}
	return out
}

// proposeFlag implements POST /me/flags: the raw body is the flag (or a
// MyProposeFlagRequest), note and challenge are query parameters.
func (h *handler) proposeFlag(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	_, scope, ok := h.assigned(w, r)
	if !ok {
		return
	}
	var req api.MyProposeFlagRequest
	if isJSON(r) {
		if !httpapi.DecodeJSON(w, r, &req) {
			return
		}
	} else if req.Value, ok = readText(w, r, "value"); !ok {
		return
	}
	q := r.URL.Query()
	if _, set := q["note"]; set && req.Note == nil {
		note := q.Get("note")
		req.Note = &note
	}
	if v := q.Get("challenge"); v != "" && req.Challenge == nil {
		req.Challenge = &v
	}
	var v httpapi.Validator
	value, msg := flags.NormalizeValue(req.Value)
	if msg != "" {
		v.Add("value", msg)
	}
	note, msg := flags.NormalizeNote(req.Note)
	if msg != "" {
		v.Add("note", msg)
	}
	if req.Challenge != nil {
		v.Check(utf8.RuneCountInString(*req.Challenge) <= 200, "challenge", "is too long (max 200 characters)")
	}
	if v.Failed(w, r) {
		return
	}
	target := scope
	if req.Challenge != nil && strings.TrimSpace(*req.Challenge) != "" {
		var found bool
		target, found = h.workspaceChallenge(w, r, scope, strings.TrimSpace(*req.Challenge))
		if !found {
			return
		}
	}

	// A duplicate returns the existing flag and costs nothing.
	if existing, err := h.d.Queries.FlagGetByValue(ctx, store.FlagGetByValueParams{ChallengeID: target.Challenge.ID, Value: value}); err == nil {
		row, err := flags.Detail(ctx, h.d.Queries, existing.ID)
		if err != nil {
			httpapi.Internal(w, r, err)
			return
		}
		h.writeProposal(w, r, row, false)
		return
	} else if !db.IsNoRows(err) {
		httpapi.Internal(w, r, err)
		return
	}
	now := time.Now()
	res, wait := h.flagLimit.take(p.AgentID, now)
	if wait > 0 {
		secs := int(math.Ceil(wait.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		httpapi.WriteError(w, r, http.StatusTooManyRequests, httpapi.ProblemRateLimited, fmt.Sprintf(
			"Too many new flags. Propose the next one in %d seconds; meanwhile keep working and check in.", secs))
		return
	}
	out, err := flags.Propose(ctx, h.d, &target, p, flags.ProposeInput{Value: value, Note: note, JoinAgent: true})
	if err != nil {
		if res != nil {
			res.CancelAt(now)
		}
		httpapi.Internal(w, r, err)
		return
	}
	if !out.Created && res != nil {
		res.CancelAt(now)
	}
	h.writeProposal(w, r, out.Row, out.Created)
}

func (h *handler) writeProposal(w http.ResponseWriter, r *http.Request, row flags.Row, created bool) {
	out := api.MyFlagProposal{MyFlag: flags.ToMy(row, httpapi.MustPrincipal(r).AgentID), Duplicate: !created}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	now := h.d.Now()
	respond(w, r, status, out, func() string { return RenderProposal(out, now) })
}

// workspaceChallenge resolves a challenge name (case-insensitive) among the
// workspace's challenges, preferring the assigned one; 422 lists the valid
// names otherwise.
func (h *handler) workspaceChallenge(w http.ResponseWriter, r *http.Request, scope httpapi.ChallengeScope, want string) (httpapi.ChallengeScope, bool) {
	ctx := r.Context()
	members, err := h.d.Queries.AgentapiWorkspaceMembers(ctx, scope.WorkspaceID())
	if err != nil {
		httpapi.Internal(w, r, err)
		return scope, false
	}
	type cand struct {
		id   uuid.UUID
		name string
	}
	all := []cand{{scope.WorkspaceID(), scope.Workspace.Name}}
	for _, m := range members {
		all = append(all, cand{m.ID, m.Name})
	}
	var matches []uuid.UUID
	for _, c := range all {
		if strings.EqualFold(c.name, want) {
			matches = append(matches, c.id)
		}
	}
	switch {
	case slices.Contains(matches, scope.Challenge.ID):
		return scope, true
	case len(matches) == 1:
		target, err := httpapi.LoadChallengeScope(ctx, h.d.Queries, matches[0])
		if err != nil {
			httpapi.Internal(w, r, err)
			return scope, false
		}
		return target, true
	}
	valid := make([]string, 0, len(all))
	for _, c := range all {
		valid = append(valid, name(c.name))
	}
	detail := fmt.Sprintf("No challenge of your workspace is named %q. Valid names: %s.", name(want), strings.Join(valid, ", "))
	if len(matches) > 1 {
		detail = fmt.Sprintf("Several challenges of your workspace are named %q; omit challenge to use your assigned one.", name(want))
	}
	pr := httpapi.NewProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation, detail)
	pr.Errors = []httpapi.FieldError{{Field: "challenge", Message: "is not a challenge of your workspace"}}
	httpapi.WriteProblem(w, r, pr)
	return scope, false
}

// challengeFlags fills MyChallenge.flags and flag_count.
func challengeFlags(ctx context.Context, q *store.Queries, wsID, me uuid.UUID) ([]api.MyFlag, int64, error) {
	rows, err := flags.WorkspaceFlags(ctx, q, wsID, ChallengeFlagLimit)
	if err != nil {
		return nil, 0, err
	}
	n, err := q.FlagCountWorkspace(ctx, wsID)
	if err != nil {
		return nil, 0, err
	}
	return myFlags(rows, me), n, nil
}

// flagEvents claims the verdicts due for the agent (each reported once) and
// turns them into check-in events, oldest change first. Runs in the
// check-in transaction, so a failed check-in reports them again.
func flagEvents(ctx context.Context, q *store.Queries, me uuid.UUID) ([]api.MyEvent, error) {
	due, err := q.FlagClaimReports(ctx, &me)
	if err != nil || len(due) == 0 {
		return nil, err
	}
	slices.SortFunc(due, func(a, b store.FlagClaimReportsRow) int {
		if c := a.UpdatedAt.Compare(b.UpdatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	ids := make([]uuid.UUID, 0, len(due))
	for _, d := range due {
		ids = append(ids, d.ID)
	}
	rows, err := flags.Details(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]api.MyEvent, 0, len(rows))
	for _, row := range rows {
		f := flags.ToMy(row, me)
		if ev, ok := FlagEvent(f, row.Flag.ChallengeID); ok {
			out = append(out, ev)
		}
	}
	return out, nil
}
