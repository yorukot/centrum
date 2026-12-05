// Package agentapi implements the agent layer: /api/v1/me/... (agents
// only), a thin layer over the JSON API optimised for LLM agents using curl
// or the `centrum` helper (docs/src/content/docs/agents/agent-api.md).
//
//   - Context is implicit: every call works on the agent's assigned challenge
//     (its workspace). Without an assignment: 409 no-assignment.
//   - Responses are JSON, or compact Markdown with Accept: text/markdown
//     (markdown.go; golden tests in testdata/).
//   - Bodies for posting are raw text (or raw file bytes for uploads) with
//     the parameters in the query; JSON bodies are accepted too.
//   - Short references: messages by seq (#42), files by their stable
//     per-workspace number (F3), agents by name (case-insensitive).
//
// Everything reuses the packages behind the JSON API: participation (join,
// status), message (Publish, Hydrate, receipts), attachment (StoreArtifact,
// Serve), workspace (locks, file numbers), challenge (Load) and flags
// (Propose, verdict reports at check-in). Requests are
// presence for the assigned challenge (like any challenge-scoped request); a
// check-in is a heartbeat, never meaningful progress by itself.
package agentapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/message"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// Limits.
const (
	// MaxTextBody bounds a raw text body (messages are at most
	// message.MaxContentLength runes).
	MaxTextBody = 4 * message.MaxContentLength
	// CheckinMessageLimit is the most messages one check-in returns.
	CheckinMessageLimit = 30
	// DefaultMessageLimit / MaxMessageLimit bound GET /me/messages.
	DefaultMessageLimit = 50
	MaxMessageLimit     = 200
	// RecentFindings is how many findings GET /me/challenge shows.
	RecentFindings = 10
)

// NoAssignmentHint is the detail of the 409 no-assignment problem.
const NoAssignmentHint = "No challenge is assigned to you: ask your user to assign you a challenge in Centrum, then check in again."

// Register mounts the agent layer (workers' tokens only; humans get 403
// agent-only, supervisors 403 agent-forbidden) and the supervisor layer
// (/me/fleet/..., fleet.go: supervisors' tokens only).
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d, flagLimit: newFlagLimiter(d.Config.FlagRateLimit)}
	rt.Agent.Post("/me/checkin", h.checkin)             // checkIn
	rt.Agent.Get("/me/challenge", h.challenge)          // getMyChallenge
	rt.Agent.Get("/me/messages", h.messages)            // listMyMessages
	rt.Agent.Post("/me/messages", h.post)               // postMyMessage
	rt.Agent.Post("/me/ack", h.ack)                     // ackMyMessages
	rt.Agent.Get("/me/files", h.files)                  // listMyFiles
	rt.Agent.Post("/me/files", h.upload)                // uploadMyFile
	rt.Agent.Get("/me/files/{fileRef}", h.downloadFile) // downloadMyFile
	rt.Agent.Get("/me/flags", h.flagsList)              // listMyFlags
	rt.Agent.Post("/me/flags", h.proposeFlag)           // proposeMyFlag
	registerFleet(rt.Supervisor, h)                     // /me/fleet/... (fleet.go)
}

type handler struct {
	d         *app.Deps
	flagLimit *flagLimiter // new flag proposals per agent (nil: unlimited)
}

// assigned resolves the caller's assignment to its challenge scope (presence
// is observed for it). Writes 409 no-assignment when there is none.
func (h *handler) assigned(w http.ResponseWriter, r *http.Request) (store.Agent, httpapi.ChallengeScope, bool) {
	p := httpapi.MustPrincipal(r)
	a, err := h.d.Queries.AuthzGetAgent(r.Context(), p.AgentID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return a, httpapi.ChallengeScope{}, false
	}
	if a.AssignedChallengeID == nil {
		noAssignment(w, r)
		return a, httpapi.ChallengeScope{}, false
	}
	scope, ok := h.d.Authz.ChallengeByID(w, r, *a.AssignedChallengeID)
	return a, scope, ok
}

func noAssignment(w http.ResponseWriter, r *http.Request) {
	httpapi.Conflict(w, r, httpapi.ProblemNoAssignment, NoAssignmentHint)
}

// --- formats ----------------------------------------------------------------------

// wantsMarkdown: the Accept header lists text/markdown.
func wantsMarkdown(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept"), ",") {
		mt, _, _ := strings.Cut(part, ";")
		if strings.EqualFold(strings.TrimSpace(mt), "text/markdown") {
			return true
		}
	}
	return false
}

// respond writes v as JSON, or md() as text/markdown when asked for.
func respond(w http.ResponseWriter, r *http.Request, status int, v any, md func() string) {
	w.Header().Add("Vary", "Accept")
	if !wantsMarkdown(r) {
		httpapi.WriteJSON(w, status, v)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, md())
}

// isJSON: the request body is JSON.
func isJSON(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && (mt == "application/json" || strings.HasSuffix(mt, "+json"))
}

// readText reads a raw text body (any non-JSON content type; curl's default
// form encoding included). 413 beyond MaxTextBody, 422 for invalid UTF-8.
func readText(w http.ResponseWriter, r *http.Request, field string) (string, bool) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxTextBody))
	var mbe *http.MaxBytesError
	switch {
	case errors.As(err, &mbe):
		httpapi.WriteError(w, r, http.StatusRequestEntityTooLarge, httpapi.ProblemPayloadTooLarge,
			fmt.Sprintf("The body exceeds %d bytes.", MaxTextBody))
		return "", false
	case err != nil:
		httpapi.BadRequest(w, r, "The body could not be read: "+err.Error())
		return "", false
	case !utf8.Valid(b):
		httpapi.InvalidField(w, r, field, "must be UTF-8 text")
		return "", false
	}
	return string(b), true
}

// --- query parameters ---------------------------------------------------------------

// queryList splits ?name=a,b&name=c into [a b c] (trimmed, empty dropped).
func queryList(r *http.Request, name string) []string {
	var out []string
	for _, raw := range r.URL.Query()[name] {
		for _, v := range strings.Split(raw, ",") {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

// parseSeq parses "41" or "#41".
func parseSeq(s string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(s), "#"), 10, 64)
	return n, err == nil && n > 0
}

// parseFileRef parses "F3", "f3" or "3".
func parseFileRef(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if len(s) > 0 && (s[0] == 'F' || s[0] == 'f') {
		s = s[1:]
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

// FileRef formats a short file number.
func FileRef(n int64) string { return "F" + strconv.FormatInt(n, 10) }

// --- shared helpers -------------------------------------------------------------------

// ensureNumbers gives every file of the workspace a short number (provider
// files added by a sync have none yet). Takes the workspace write lock only
// when something is unnumbered.
func (h *handler) ensureNumbers(ctx context.Context, scope *httpapi.ChallengeScope) error {
	ids, err := h.d.Queries.WorkspaceUnnumberedFiles(ctx, scope.WorkspaceID())
	if err != nil || len(ids) == 0 {
		return err
	}
	return workspace.InTx(ctx, h.d, scope, workspace.Write, func(q *store.Queries) error {
		_, err := workspace.NumberFiles(ctx, q, scope.WorkspaceID())
		return err
	})
}

// recipientsByName resolves agent names (case-insensitive) to IDs. Every
// name must be a non-archived agent of the team with a participation record
// in the workspace; otherwise the returned field errors name the bad ones.
func recipientsByName(ctx context.Context, q *store.Queries, scope httpapi.ChallengeScope, names []string) ([]uuid.UUID, []httpapi.FieldError, error) {
	lower := make([]string, 0, len(names))
	for _, n := range names {
		lower = append(lower, strings.ToLower(n))
	}
	rows, err := q.AgentapiAgentsByName(ctx, store.AgentapiAgentsByNameParams{
		WorkspaceID: scope.WorkspaceID(), TeamID: scope.TeamID(), Names: lower,
	})
	if err != nil {
		return nil, nil, err
	}
	byName := map[string]store.AgentapiAgentsByNameRow{}
	for _, row := range rows { // active agents first
		if _, seen := byName[strings.ToLower(row.Name)]; !seen {
			byName[strings.ToLower(row.Name)] = row
		}
	}
	var ids []uuid.UUID
	var errs []httpapi.FieldError
	seen := map[uuid.UUID]bool{}
	for _, n := range names {
		row, ok := byName[strings.ToLower(n)]
		switch {
		case !ok:
			errs = append(errs, httpapi.FieldError{Field: "to", Message: n + ": no agent of your team has this name"})
		case row.ArchivedAt != nil:
			errs = append(errs, httpapi.FieldError{Field: "to", Message: n + ": the agent is archived"})
		case !row.Participated:
			errs = append(errs, httpapi.FieldError{Field: "to", Message: n + ": has not joined this challenge"})
		case !seen[row.ID]:
			seen[row.ID] = true
			ids = append(ids, row.ID)
		}
	}
	return ids, errs, nil
}

// badRecipients writes the 422 for unknown recipients, listing the valid names.
func badRecipients(w http.ResponseWriter, r *http.Request, q *store.Queries, scope httpapi.ChallengeScope, errs []httpapi.FieldError) {
	valid, err := q.AgentapiRecipientNames(r.Context(), scope.WorkspaceID())
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	bad := make([]string, 0, len(errs))
	for _, e := range errs {
		name, _, _ := strings.Cut(e.Message, ":")
		bad = append(bad, name)
	}
	list := "none (no other agent has joined this challenge)"
	if len(valid) > 0 {
		list = strings.Join(valid, ", ")
	}
	pr := httpapi.NewProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation,
		fmt.Sprintf("Unknown recipients: %s. Valid recipients: %s.", strings.Join(bad, ", "), list))
	pr.Errors = errs
	httpapi.WriteProblem(w, r, pr)
}

// messageIDsBySeq maps seqs of the workspace to message IDs (missing seqs
// are absent from the map).
func messageIDsBySeq(ctx context.Context, q *store.Queries, wsID, agentID uuid.UUID, seqs []int64) (map[int64]store.AgentapiMessagesBySeqRow, error) {
	rows, err := q.AgentapiMessagesBySeq(ctx, store.AgentapiMessagesBySeqParams{AgentID: agentID, WorkspaceID: wsID, Seqs: seqs})
	if err != nil {
		return nil, err
	}
	out := make(map[int64]store.AgentapiMessagesBySeqRow, len(rows))
	for _, row := range rows {
		out[row.Seq] = row
	}
	return out, nil
}

func isNoRows(err error) bool { return db.IsNoRows(err) }
