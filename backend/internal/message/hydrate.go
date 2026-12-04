package message

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Row is a message with its sender's names, the common shape of every
// message listing query (MessageGetRow, MessageListAfterRow, ... convert
// directly: message.Row(r)).
type Row struct {
	Message              store.Message
	SenderUserName       *string
	SenderAgentName      *string
	SenderAgentOwnerID   *uuid.UUID
	SenderAgentOwnerName *string
}

// Sender builds the sender actor of a row.
func (r Row) Sender() api.Actor {
	return api.ActorFromColumns(r.Message.SenderKind, r.Message.SenderUserID, r.SenderUserName,
		r.Message.SenderAgentID, r.SenderAgentName, r.SenderAgentOwnerID, r.SenderAgentOwnerName)
}

// Hydrate turns rows into api.Message values (same order), loading
// recipients, reply excerpts, attachments and receipt counts in batches.
// With forAgent set, each message's delivery to that agent is filled in.
func Hydrate(ctx context.Context, q *store.Queries, rows []Row, forAgent *uuid.UUID) ([]api.Message, error) {
	out := make([]api.Message, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	var replyIDs []uuid.UUID
	seenReply := map[uuid.UUID]bool{}
	for _, r := range rows {
		ids = append(ids, r.Message.ID)
		if id := r.Message.ReplyToID; id != nil && !seenReply[*id] {
			seenReply[*id] = true
			replyIDs = append(replyIDs, *id)
		}
	}

	recipients := map[uuid.UUID][]api.AgentRef{}
	recRows, err := q.MessageRecipientsFor(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("message: recipients: %w", err)
	}
	for _, rr := range recRows {
		recipients[rr.MessageID] = append(recipients[rr.MessageID], api.AgentRef{
			ID: rr.AgentID, Name: rr.AgentName, Owner: api.UserRef{ID: rr.OwnerID, DisplayName: rr.OwnerName},
		})
	}

	counts := map[uuid.UUID]api.ReceiptCounts{}
	countRows, err := q.MessageReceiptCounts(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("message: receipt counts: %w", err)
	}
	for _, c := range countRows {
		counts[c.MessageID] = api.ReceiptCounts{Retrieved: c.Retrieved, Acknowledged: c.Acknowledged}
	}

	attachments := map[uuid.UUID][]api.Attachment{}
	attRows, err := q.MessageAttachmentsFor(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("message: attachments: %w", err)
	}
	for _, a := range attRows {
		att := a.Attachment
		if att.MessageID == nil {
			continue
		}
		attachments[*att.MessageID] = append(attachments[*att.MessageID], api.Attachment{
			ID: att.ID, ChallengeID: att.ChallengeID, Kind: domain.AttachmentKind(att.Kind), Name: att.Name,
			Description: att.Description, Size: att.Size, ContentType: att.ContentType, SHA256: att.Sha256,
			UploadedBy: api.ActorFromColumns(att.UploadedByKind, att.UploadedByUserID, a.UploaderUserName,
				att.UploadedByAgentID, a.UploaderAgentName, a.UploaderAgentOwnerID, a.UploaderAgentOwnerName),
			MessageID: att.MessageID, DownloadURL: api.AttachmentDownloadURL(att.ID), FileNumber: att.FileNumber,
			CreatedAt: att.CreatedAt, UpdatedAt: att.UpdatedAt, RemovedAt: att.RemovedAt,
		})
	}

	replies := map[uuid.UUID]api.MessageExcerpt{}
	if len(replyIDs) > 0 {
		replyRows, err := q.MessageListByIDs(ctx, replyIDs)
		if err != nil {
			return nil, fmt.Errorf("message: reply excerpts: %w", err)
		}
		for _, rr := range replyRows {
			replies[rr.Message.ID] = Excerpt(Row(rr))
		}
	}

	type delivery struct {
		retrieved time.Time
		acked     *time.Time
	}
	deliveries := map[uuid.UUID]delivery{}
	if forAgent != nil {
		dRows, err := q.MessageDeliveriesFor(ctx, store.MessageDeliveriesForParams{AgentID: *forAgent, MessageIds: ids})
		if err != nil {
			return nil, fmt.Errorf("message: deliveries: %w", err)
		}
		for _, d := range dRows {
			deliveries[d.MessageID] = delivery{retrieved: d.RetrievedAt, acked: d.AcknowledgedAt}
		}
	}

	for _, r := range rows {
		m := r.Message
		msg := api.Message{
			ID:          m.ID,
			ChallengeID: m.ChallengeID, OriginChallengeID: m.OriginChallengeID,
			Seq:    m.Seq,
			Sender: r.Sender(),
			Recipients: api.MessageRecipients{
				Type:   domain.RecipientType(m.RecipientType),
				Agents: api.NonNil(recipients[m.ID]),
			},
			Kind:          domain.MessageKind(m.Kind),
			Content:       m.Content,
			ReplyToID:     m.ReplyToID,
			Attachments:   api.NonNil(attachments[m.ID]),
			ReceiptCounts: counts[m.ID],
			CreatedAt:     m.CreatedAt,
		}
		if m.ReplyToID != nil {
			if ex, ok := replies[*m.ReplyToID]; ok {
				msg.ReplyTo = &ex
			}
		}
		if forAgent != nil {
			del := &api.MessageDelivery{AgentID: *forAgent, Reason: deliveryReason(m, *forAgent, recipients[m.ID])}
			if d, ok := deliveries[m.ID]; ok && del.Reason != domain.DeliveryOwn {
				at := d.retrieved
				del.RetrievedAt = &at
				del.AcknowledgedAt = d.acked
			}
			msg.Delivery = del
		}
		out = append(out, msg)
	}
	return out, nil
}

// deliveryReason says why m is in agentID's inbox: its own message wins over
// being addressed, which wins over a broadcast.
func deliveryReason(m store.Message, agentID uuid.UUID, recipients []api.AgentRef) domain.InboxDelivery {
	if m.SenderAgentID != nil && *m.SenderAgentID == agentID {
		return domain.DeliveryOwn
	}
	for _, a := range recipients {
		if a.ID == agentID {
			return domain.DeliveryDirect
		}
	}
	return domain.DeliveryBroadcast
}

// Excerpt builds the MessageExcerpt of a row.
func Excerpt(r Row) api.MessageExcerpt {
	return api.MessageExcerpt{
		ID: r.Message.ID, Seq: r.Message.Seq, Kind: domain.MessageKind(r.Message.Kind),
		Sender: r.Sender(), Excerpt: api.Excerpt(r.Message.Content), CreatedAt: r.Message.CreatedAt,
	}
}

// HydrateOne is Hydrate for a single row.
func HydrateOne(ctx context.Context, q *store.Queries, row Row, forAgent *uuid.UUID) (api.Message, error) {
	msgs, err := Hydrate(ctx, q, []Row{row}, forAgent)
	if err != nil {
		return api.Message{}, err
	}
	return msgs[0], nil
}

// Load reads and hydrates one message of a challenge (db.IsNoRows when absent).
func Load(ctx context.Context, q *store.Queries, challengeID, id uuid.UUID) (api.Message, error) {
	row, err := q.MessageGet(ctx, store.MessageGetParams{ChallengeID: challengeID, ID: id})
	if err != nil {
		return api.Message{}, err
	}
	return HydrateOne(ctx, q, Row(row), nil)
}
