package message

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// AfterLast is the `after` value that resumes from the stored inbox cursor.
const AfterLast = "last"

// inbox implements GET /challenges/{challengeId}/inbox (agents only):
// broadcasts, messages addressed to the agent and the agent's own messages
// with seq > after, ascending, from the challenge's workspace. Every returned
// message the agent did not send gets a receipt (retrieved_at set once). The
// stored inbox_cursor only moves forward, to the highest seq returned, and
// only when the page started at or before it (so after=last never skips a
// message, even after a poll with a cursor of another seq space). Nothing is
// ever removed, so retrying with the same `after` is safe. Polling is
// presence, never meaningful activity. The page reports the workspace ID and
// epoch its seqs belong to; the read runs under the workspace read lock, so a
// concurrent merge either precedes or follows it entirely.
func (h *handler) inbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r) // observes presence (last_seen_at) only
	if !ok {
		return
	}
	limit, ok := httpapi.QueryLimit(w, r, httpapi.DefaultLimit, httpapi.MaxLimit)
	if !ok {
		return
	}
	agentID := p.AgentID
	var requested int64
	raw := r.URL.Query().Get("after")
	switch raw {
	case "", AfterLast:
	default:
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			pr := httpapi.NewProblem(http.StatusBadRequest, httpapi.ProblemBadRequest,
				`Query parameter "after" must be a non-negative integer or "last".`)
			pr.Errors = []httpapi.FieldError{{Field: "after", Message: `must be a non-negative integer or "last"`}}
			httpapi.WriteProblem(w, r, pr)
			return
		}
		requested = n
	}

	var rows []Row
	var after, latest, next int64
	var hasMore bool
	err := workspace.InTx(ctx, h.d, &scope, workspace.Read, func(q *store.Queries) error {
		wsID := scope.WorkspaceID()
		after = requested
		if raw == AfterLast {
			cur, err := q.MessageGetInboxCursor(ctx, store.MessageGetInboxCursorParams{ChallengeID: wsID, AgentID: &agentID})
			if err != nil && !db.IsNoRows(err) {
				return err
			}
			after = cur
		}
		latest = scope.Workspace.MessageSeq
		res, err := q.MessageInbox(ctx, store.MessageInboxParams{
			ChallengeID: wsID, After: after, AgentID: agentID, RowLimit: int32(min(limit+1, math.MaxInt32)),
		})
		if err != nil {
			return err
		}
		hasMore = len(res) > limit
		if hasMore {
			res = res[:limit]
		}
		rows = make([]Row, 0, len(res))
		var retrieved []uuid.UUID
		for _, x := range res {
			rows = append(rows, Row(x))
			if x.Message.SenderAgentID == nil || *x.Message.SenderAgentID != agentID {
				retrieved = append(retrieved, x.Message.ID)
			}
		}
		next = min(after, latest)
		if len(rows) == 0 {
			return nil
		}
		next = rows[len(rows)-1].Message.Seq
		if len(retrieved) > 0 {
			if err := q.MessageRecordRetrieved(ctx, store.MessageRecordRetrievedParams{
				MessageIds: retrieved, AgentID: agentID, Now: h.d.Now(),
			}); err != nil {
				return err
			}
		}
		return q.MessageAdvanceInboxCursor(ctx, store.MessageAdvanceInboxCursorParams{
			Cursor: next, After: after, ChallengeID: wsID, AgentID: &agentID,
		})
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items, err := Hydrate(ctx, h.d.Queries, rows, &agentID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, api.InboxPage{
		Items: items, NextCursor: next, HasMore: hasMore, LatestSeq: max(latest, next),
		WorkspaceChallengeID: scope.WorkspaceID(), WorkspaceEpoch: scope.Workspace.WorkspaceEpoch,
	})
}

// putReceipt implements PUT /challenges/{challengeId}/receipts/{messageId}
// (agents only): acknowledges a message in the caller's inbox. Idempotent;
// the first acknowledged_at is kept.
func (h *handler) putReceipt(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	id, ok := httpapi.PathUUID(w, r, "messageId")
	if !ok {
		return
	}
	var req api.PutReceiptRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	if !req.Acknowledged {
		httpapi.InvalidField(w, r, "acknowledged", "must be true (acknowledgements cannot be withdrawn)")
		return
	}
	agentID := p.AgentID
	errForbidden := errors.New("forbidden")
	var detail string
	var rec store.MessageReceipt
	err := workspace.InTx(ctx, h.d, &scope, workspace.Read, func(q *store.Queries) error {
		vis, err := q.MessageInboxVisibility(ctx, store.MessageInboxVisibilityParams{
			AgentID: agentID, ChallengeID: scope.WorkspaceID(), ID: id,
		})
		if err != nil {
			return err
		}
		switch {
		case vis.SenderAgentID != nil && *vis.SenderAgentID == agentID:
			detail = "You sent this message; only messages from others can be acknowledged."
			return errForbidden
		case domain.RecipientType(vis.RecipientType) != domain.RecipientsAll && !vis.IsRecipient:
			detail = "This message is addressed to other agents and is not in your inbox."
			return errForbidden
		}
		rec, err = q.MessageAcknowledge(ctx, store.MessageAcknowledgeParams{MessageID: id, AgentID: agentID, Now: h.d.Now()})
		return err
	})
	switch {
	case db.IsNoRows(err):
		httpapi.NotFound(w, r)
		return
	case errors.Is(err, errForbidden):
		httpapi.Forbidden(w, r, detail)
		return
	case err != nil:
		httpapi.Internal(w, r, err)
		return
	}
	ref, err := h.d.Queries.MessageAgentRef(ctx, agentID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	retrieved := rec.RetrievedAt
	httpapi.WriteJSON(w, http.StatusOK, api.Receipt{
		MessageID:      id,
		Agent:          api.AgentRef{ID: ref.ID, Name: ref.Name, Owner: api.UserRef{ID: ref.OwnerUserID, DisplayName: ref.OwnerName}},
		RetrievedAt:    &retrieved,
		AcknowledgedAt: rec.AcknowledgedAt,
	})
}
