package supervisor

import (
	"context"
	"errors"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
)

// MaxContentLength bounds a thread message, in characters.
const MaxContentLength = 65536

// ErrArchived: the supervisor (or the worker) is archived (409).
var ErrArchived = errors.New("supervisor: archived")

// ErrContent: the content is empty or too long (422 on content).
var ErrContent = errors.New("supervisor: content must be 1-65536 characters")

const idempotencyIndexUser, idempotencyIndexSupervisor = "supervisor_messages_idempotency_user_key",
	"supervisor_messages_idempotency_supervisor_key"

// msgRow is a thread message with its sender's name (every list query
// returns these columns).
type msgRow = store.SupervisorMessageListAfterRow

func messageOf(m msgRow) api.SupervisorMessage {
	out := api.SupervisorMessage{
		ID: m.ID, SupervisorID: m.SupervisorID, Seq: m.Seq, SenderKind: api.SupervisorSenderSupervisor,
		Content: m.Content, CreatedAt: m.CreatedAt,
	}
	if m.SenderUserID != nil {
		out.SenderKind = api.SupervisorSenderHuman
		out.Sender = &api.UserRef{ID: *m.SenderUserID, DisplayName: deref(m.SenderDisplayName)}
	}
	return out
}

// Post adds a message to sup's thread: an instruction from sender, or a
// report from the supervisor itself (sender nil). With an idempotency key a
// sender's retry returns its original message (created false). seq is taken
// under the supervisor's row lock, so it is gap-free and in commit order.
// Publishes supervisor.message.created for a new message.
func Post(ctx context.Context, d *app.Deps, supID uuid.UUID, sender *uuid.UUID, senderName string, content string,
	key *string) (api.SupervisorMessage, bool, error) {
	if n := utf8.RuneCountInString(content); n < 1 || n > MaxContentLength {
		return api.SupervisorMessage{}, false, ErrContent
	}
	if m, ok, err := byKey(ctx, d.Queries, supID, sender, key); ok || err != nil {
		return m, false, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return api.SupervisorMessage{}, false, err
	}
	var row store.SupervisorMessage
	var teamID uuid.UUID
	err = d.InTx(ctx, func(q *store.Queries) error {
		sup, err := q.AgentLock(ctx, supID)
		if err != nil {
			return err
		}
		if sup.ArchivedAt != nil {
			return ErrArchived
		}
		teamID = sup.TeamID
		seq, err := q.SupervisorMessageNextSeq(ctx, supID)
		if err != nil {
			return err
		}
		row, err = q.SupervisorMessageCreate(ctx, store.SupervisorMessageCreateParams{
			ID: id, TeamID: sup.TeamID, SupervisorID: supID, Seq: seq, SenderUserID: sender, Content: content,
			IdempotencyKey: key, Now: d.Now(),
		})
		return err
	})
	if db.IsUniqueViolation(err, idempotencyIndexUser) || db.IsUniqueViolation(err, idempotencyIndexSupervisor) {
		// A concurrent retry with the same key won.
		m, _, err := byKey(ctx, d.Queries, supID, sender, key)
		return m, false, err
	}
	if err != nil {
		return api.SupervisorMessage{}, false, err
	}
	var name *string
	if sender != nil {
		name = &senderName
	}
	m := messageOf(msgRow{
		ID: row.ID, TeamID: row.TeamID, SupervisorID: row.SupervisorID, Seq: row.Seq, SenderUserID: row.SenderUserID,
		Content: row.Content, IdempotencyKey: row.IdempotencyKey, CreatedAt: row.CreatedAt, SenderDisplayName: name,
	})
	d.Broker.Publish(realtime.SupervisorMessageCreated(teamID, m))
	return m, true, nil
}

func byKey(ctx context.Context, q *store.Queries, supID uuid.UUID, sender *uuid.UUID, key *string) (api.SupervisorMessage, bool, error) {
	if key == nil {
		return api.SupervisorMessage{}, false, nil
	}
	row, err := q.SupervisorMessageByKey(ctx, store.SupervisorMessageByKeyParams{
		SupervisorID: supID, IdempotencyKey: *key, SenderUserID: sender,
	})
	if db.IsNoRows(err) {
		return api.SupervisorMessage{}, false, nil
	}
	if err != nil {
		return api.SupervisorMessage{}, false, err
	}
	return messageOf(msgRow(row)), true, nil
}

// Page selects a page of a thread: the first Limit messages after After;
// with Backward, the last Limit before Before; neither (After 0, not
// Backward): the newest Limit.
type Page struct {
	After, Before int64
	Backward      bool
	Limit         int
}

// List reads a page of sup's thread, in ascending seq.
func List(ctx context.Context, q *store.Queries, supID uuid.UUID, p Page) (api.SupervisorMessagePage, error) {
	latest, err := q.SupervisorMessageLatestSeq(ctx, supID)
	if err != nil {
		return api.SupervisorMessagePage{}, err
	}
	backward, before := p.Backward, p.Before
	if !backward && p.After == 0 {
		backward, before = true, latest+1 // the newest page
	}
	var rows []msgRow
	if backward {
		res, err := q.SupervisorMessageListBefore(ctx, store.SupervisorMessageListBeforeParams{
			SupervisorID: supID, Before: before, RowLimit: int32(p.Limit + 1),
		})
		if err != nil {
			return api.SupervisorMessagePage{}, err
		}
		for i := len(res) - 1; i >= 0; i-- { // newest first -> ascending
			rows = append(rows, msgRow(res[i]))
		}
	} else {
		res, err := q.SupervisorMessageListAfter(ctx, store.SupervisorMessageListAfterParams{
			SupervisorID: supID, After: p.After, RowLimit: int32(p.Limit + 1),
		})
		if err != nil {
			return api.SupervisorMessagePage{}, err
		}
		rows = res
	}
	hasMore := len(rows) > p.Limit
	if hasMore {
		if backward {
			rows = rows[1:]
		} else {
			rows = rows[:p.Limit]
		}
	}
	page := api.SupervisorMessagePage{Items: make([]api.SupervisorMessage, 0, len(rows)), HasMore: hasMore, LatestSeq: latest}
	for _, row := range rows {
		page.Items = append(page.Items, messageOf(row))
	}
	if n := len(page.Items); n > 0 {
		page.NextCursor = page.Items[n-1].Seq
		first := page.Items[0].Seq
		page.PrevCursor = &first
		page.LatestSeq = max(latest, page.NextCursor)
	} else {
		page.NextCursor = min(p.After, latest)
	}
	return page, nil
}
