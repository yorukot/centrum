// Package message implements challenge messages (history, publish with
// Idempotency-Key, single message, receipts), the agent inbox and receipts.
//
// Workspaces: messages belong to the workspace of a challenge (its primary
// when it was merged). Every endpoint addressed to a merged challenge reads
// and writes the primary's timeline (scope.WorkspaceID()); a message records
// the challenge it was posted through in origin_challenge_id.
//
// Ordering: seq is allocated per workspace inside the insert transaction with
// the row-locking UPDATE challenges SET message_seq = message_seq + 1, so
// commit order equals seq order and a reader holding cursor n never later
// misses a message with seq <= n. Lock order inside the publish transaction is
// always: the workspace primary's challenge row (workspace.InTx, which also
// re-resolves the workspace under the lock, so a message can never land in
// the old thread of a challenge that was merged meanwhile), then the sender's
// participation row.
package message

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// Limits of CreateMessageRequest (see openapi.yaml).
const (
	MaxContentLength     = 65536 // runes; messages_content_length CHECK
	MaxRecipients        = 50
	MaxIdempotencyKeyLen = 255
	HeaderIdempotencyKey = "Idempotency-Key"
)

// Register mounts the message endpoints.
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Any.Get("/challenges/{challengeId}/messages", h.list)
	rt.Any.Post("/challenges/{challengeId}/messages", h.create)
	rt.Any.Get("/challenges/{challengeId}/messages/{messageId}", h.get)
	rt.Any.Get("/challenges/{challengeId}/messages/{messageId}/receipts", h.listReceipts)
	rt.Agent.Get("/challenges/{challengeId}/inbox", h.inbox)
	rt.Agent.Put("/challenges/{challengeId}/receipts/{messageId}", h.putReceipt)
}

type handler struct {
	d *app.Deps
}

// --- publish ------------------------------------------------------------------

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	var req api.CreateMessageRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	key, ok := IdempotencyKey(w, r)
	if !ok {
		return
	}
	in := Input{Content: req.Content, ReplyToID: req.ReplyToID, IdempotencyKey: key}
	if req.Kind != nil {
		in.Kind = *req.Kind
	}
	if req.Recipients != nil {
		in.RecipientType = req.Recipients.Type
		in.AgentIDs = req.Recipients.AgentIDs
		if in.RecipientType == "" {
			in.RecipientType = "invalid" // reported as a validation error
		}
	}
	res, err := Publish(r.Context(), h.d, &scope, p, in)
	if WriteError(w, r, err) {
		return
	}
	status := http.StatusCreated
	if !res.Created {
		status = http.StatusOK
	}
	httpapi.WriteJSON(w, status, res.Message)
}

// IdempotencyKey reads the optional Idempotency-Key header (400 when it is
// empty or too long).
func IdempotencyKey(w http.ResponseWriter, r *http.Request) (*string, bool) {
	raw, present := r.Header[HeaderIdempotencyKey]
	if !present {
		return nil, true
	}
	k := strings.TrimSpace(strings.Join(raw, ","))
	if k == "" || utf8.RuneCountInString(k) > MaxIdempotencyKeyLen {
		pr := httpapi.NewProblem(http.StatusBadRequest, httpapi.ProblemBadRequest,
			fmt.Sprintf("The %s header must be 1-%d characters.", HeaderIdempotencyKey, MaxIdempotencyKeyLen))
		pr.Errors = []httpapi.FieldError{{Field: HeaderIdempotencyKey, Message: "must be 1-255 characters"}}
		httpapi.WriteProblem(w, r, pr)
		return nil, false
	}
	return &k, true
}

// WriteError writes the problem for an error of Publish (false for nil).
func WriteError(w http.ResponseWriter, r *http.Request, err error) bool {
	var invalid *InvalidError
	switch {
	case err == nil:
		return false
	case errors.As(err, &invalid):
		httpapi.ValidationFailed(w, r, invalid.Errors)
	case errors.Is(err, ErrNotParticipating):
		httpapi.Conflict(w, r, httpapi.ProblemNotParticipating,
			"Agents must join the challenge (PUT /challenges/{challengeId}/participation) before publishing.")
	default:
		httpapi.Internal(w, r, err)
	}
	return true
}

func isIdempotencyViolation(err error) bool {
	return db.IsUniqueViolation(err, "messages_idempotency_user_key") || db.IsUniqueViolation(err, "messages_idempotency_agent_key")
}

// --- read ---------------------------------------------------------------------

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	id, ok := httpapi.PathUUID(w, r, "messageId")
	if !ok {
		return
	}
	msg, err := Load(r.Context(), h.d.Queries, scope.WorkspaceID(), id)
	if db.IsNoRows(err) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, msg)
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	limit, ok := httpapi.QueryLimit(w, r, httpapi.DefaultLimit, httpapi.MaxLimit)
	if !ok {
		return
	}
	query := r.URL.Query()
	after, ok := httpapi.QueryInt64(w, r, "after", 0, 0, math.MaxInt64)
	if !ok {
		return
	}
	before, ok := httpapi.QueryInt64(w, r, "before", 0, 1, math.MaxInt64)
	if !ok {
		return
	}
	backward := query.Get("before") != "" && query.Get("after") == ""
	kind, ok := httpapi.QueryEnum(w, r, "kind", domain.MessageKind.Valid)
	if !ok {
		return
	}
	senderAgentID, ok := httpapi.QueryUUID(w, r, "sender_agent_id")
	if !ok {
		return
	}
	senderUserID, ok := httpapi.QueryUUID(w, r, "sender_user_id")
	if !ok {
		return
	}
	forAgentID, ok := httpapi.QueryUUID(w, r, "for_agent_id")
	if !ok {
		return
	}
	if forAgentID != nil {
		ag, err := h.d.Queries.AuthzGetAgent(ctx, *forAgentID)
		if (err == nil && ag.TeamID != scope.TeamID()) || db.IsNoRows(err) {
			pr := httpapi.NewProblem(http.StatusBadRequest, httpapi.ProblemBadRequest, "for_agent_id is not an agent of this team.")
			pr.Errors = []httpapi.FieldError{{Field: "for_agent_id", Message: "is not an agent of this team"}}
			httpapi.WriteProblem(w, r, pr)
			return
		}
		if err != nil {
			httpapi.Internal(w, r, err)
			return
		}
	}
	var kindStr *string
	if kind != nil {
		s := string(*kind)
		kindStr = &s
	}

	// One snapshot: the workspace (ID, epoch, latest_seq) and the page agree,
	// so a cursor taken from this page belongs to the reported seq space.
	var rows []Row
	var items []api.Message
	var latest int64
	var hasMore bool
	err := workspace.ReadSnapshot(ctx, h.d, &scope, func(q *store.Queries) error {
		wsID := scope.WorkspaceID()
		latest = scope.Workspace.MessageSeq
		rows = rows[:0]
		if backward {
			res, err := q.MessageListBefore(ctx, store.MessageListBeforeParams{
				ChallengeID: wsID, Before: before, Kind: kindStr, SenderAgentID: senderAgentID,
				SenderUserID: senderUserID, ForAgentID: forAgentID, RowLimit: int32(limit + 1),
			})
			if err != nil {
				return err
			}
			for i := len(res) - 1; i >= 0; i-- { // newest-first -> ascending
				rows = append(rows, Row(res[i]))
			}
		} else {
			res, err := q.MessageListAfter(ctx, store.MessageListAfterParams{
				ChallengeID: wsID, After: after, Kind: kindStr, SenderAgentID: senderAgentID,
				SenderUserID: senderUserID, ForAgentID: forAgentID, RowLimit: int32(limit + 1),
			})
			if err != nil {
				return err
			}
			for _, x := range res {
				rows = append(rows, Row(x))
			}
		}
		hasMore = len(rows) > limit
		if hasMore {
			if backward {
				rows = rows[1:] // drop the oldest extra row
			} else {
				rows = rows[:limit]
			}
		}
		var err error
		items, err = Hydrate(ctx, q, rows, forAgentID)
		return err
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	page := api.MessagePage{
		Items: items, HasMore: hasMore, LatestSeq: latest,
		WorkspaceChallengeID: scope.WorkspaceID(), WorkspaceEpoch: scope.Workspace.WorkspaceEpoch,
	}
	if len(items) > 0 {
		page.NextCursor = items[len(items)-1].Seq
		first := items[0].Seq
		page.PrevCursor = &first
		page.LatestSeq = max(latest, page.NextCursor)
	} else {
		page.NextCursor = min(after, latest)
	}
	httpapi.WriteJSON(w, http.StatusOK, page)
}

func (h *handler) listReceipts(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	id, ok := httpapi.PathUUID(w, r, "messageId")
	if !ok {
		return
	}
	exists, err := h.d.Queries.MessageExistsInChallenge(r.Context(), store.MessageExistsInChallengeParams{ID: id, ChallengeID: scope.WorkspaceID()})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if !exists {
		httpapi.NotFound(w, r)
		return
	}
	rows, err := h.d.Queries.MessageListReceipts(r.Context(), id)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items := make([]api.Receipt, 0, len(rows))
	for _, row := range rows {
		items = append(items, api.Receipt{
			MessageID:   id,
			Agent:       api.AgentRef{ID: row.AgentID, Name: row.AgentName, Owner: api.UserRef{ID: row.OwnerID, DisplayName: row.OwnerName}},
			RetrievedAt: row.RetrievedAt, AcknowledgedAt: row.AcknowledgedAt,
		})
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, nil))
}
