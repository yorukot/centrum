package message

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/participation"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// Input is a message to publish; Publish validates it.
type Input struct {
	Content string
	// Kind defaults to discussion.
	Kind domain.MessageKind
	// RecipientType defaults to all; AgentIDs are the recipients of "agents".
	RecipientType  domain.RecipientType
	AgentIDs       []uuid.UUID
	ReplyToID      *uuid.UUID
	IdempotencyKey *string
	// JoinAgent lets an agent without a current participation join the
	// workspace (status working) instead of failing with ErrNotParticipating
	// (the /me layer, whose context is the agent's assignment).
	JoinAgent bool
}

// Result is a published (or replayed) message.
type Result struct {
	Message api.Message
	// Created is false for an idempotent replay (the original message).
	Created bool
	// Joined is the sender's participation when publishing (re)joined it.
	Joined participation.Result
}

// ErrNotParticipating: an agent without a current participation published
// (and JoinAgent was not set).
var ErrNotParticipating = participation.ErrNotParticipating

// InvalidError lists field validation errors (422).
type InvalidError struct{ Errors []httpapi.FieldError }

func (e *InvalidError) Error() string {
	return fmt.Sprintf("message: %d invalid field(s)", len(e.Errors))
}

var (
	errDuplicate    = errors.New("message: idempotent replay")
	errReplyOutside = errors.New("message: reply_to outside challenge")
)

// Publish publishes a message from p in the workspace of scope: validation,
// idempotent replay, the sender's participation (humans auto-join, agents
// must participate unless JoinAgent), seq allocation, recipients, the
// presence/progress rules, and the realtime events after commit.
func Publish(ctx context.Context, d *app.Deps, scope *httpapi.ChallengeScope, p *httpapi.Principal, in Input) (Result, error) {
	if in.IdempotencyKey != nil {
		// A retry returns the original message and ignores the new body.
		if res, found, err := replay(ctx, d, scope.WorkspaceID(), p, *in.IdempotencyKey); err != nil || found {
			return res, err
		}
	}
	if in.Kind == "" {
		in.Kind = domain.MessageDiscussion
	}
	if in.RecipientType == "" {
		in.RecipientType = domain.RecipientsAll
	}
	var v httpapi.Validator
	if strings.TrimSpace(in.Content) == "" {
		v.Add("content", "is required (whitespace-only content is rejected)")
	} else if utf8.RuneCountInString(in.Content) > MaxContentLength {
		v.Add("content", fmt.Sprintf("is too long (max %d characters)", MaxContentLength))
	}
	v.Check(in.Kind.Valid(), "kind", "must be one of discussion, finding, progress, blocker, request")
	switch in.RecipientType {
	case domain.RecipientsAll:
		v.Check(len(in.AgentIDs) == 0, "recipients.agent_ids", `must be empty when type is "all"`)
	case domain.RecipientsAgents:
		if len(in.AgentIDs) == 0 || len(in.AgentIDs) > MaxRecipients {
			v.Add("recipients.agent_ids", fmt.Sprintf(`needs 1-%d agent IDs when type is "agents"`, MaxRecipients))
		} else if err := checkRecipients(ctx, d.Queries, &v, *scope, in.AgentIDs); err != nil {
			return Result{}, err
		}
	default:
		v.Add("recipients.type", `must be "all" or "agents"`)
	}
	if v.HasErrors() {
		return Result{}, &InvalidError{Errors: v.Errors()}
	}
	if in.ReplyToID != nil {
		exists, err := d.Queries.MessageExistsInChallenge(ctx, store.MessageExistsInChallengeParams{ID: *in.ReplyToID, ChallengeID: scope.WorkspaceID()})
		if err != nil {
			return Result{}, err
		}
		if !exists {
			return Result{}, replyInvalid()
		}
	}
	agentIDs := in.AgentIDs
	if in.RecipientType != domain.RecipientsAgents {
		agentIDs = nil
	}

	id, err := uuid.NewV7()
	if err != nil {
		return Result{}, err
	}
	var joined participation.Result
	err = workspace.InTx(ctx, d, scope, workspace.Write, func(q *store.Queries) error {
		joined = participation.Result{}
		wsID := scope.WorkspaceID() // locked and re-resolved by workspace.InTx
		// 1. Lock (and for humans, or agents with JoinAgent, create/resume) the sender's participation.
		if p.IsAgent() && !in.JoinAgent {
			row, err := participation.LockOwn(ctx, q, wsID, p)
			if db.IsNoRows(err) || (err == nil && row.LeftAt != nil) {
				return ErrNotParticipating
			}
			if err != nil {
				return err
			}
		} else {
			var err error
			joined, err = participation.Join(ctx, d, q, *scope, p, participation.JoinOptions{EnsureOnly: true})
			if err != nil {
				return err
			}
		}
		// 2. Allocate seq on the (already locked) workspace row.
		seq, err := q.MessageAllocateSeq(ctx, wsID)
		if err != nil {
			return fmt.Errorf("allocate seq: %w", err)
		}
		// 3. Under the lock, a concurrent request with the same key has committed already.
		if in.IdempotencyKey != nil {
			if _, found, err := findByKey(ctx, q, wsID, p, *in.IdempotencyKey); err != nil {
				return err
			} else if found {
				return errDuplicate
			}
		}
		now := d.Activity.Now()
		_, err = q.MessageInsert(ctx, store.MessageInsertParams{
			ID: id, TeamID: scope.TeamID(), ChallengeID: wsID, OriginChallengeID: scope.Challenge.ID, Seq: seq,
			SenderKind: string(p.ActorKind()), SenderUserID: p.UserIDPtr(), SenderAgentID: p.AgentIDPtr(),
			RecipientType: string(in.RecipientType), Kind: string(in.Kind), Content: in.Content,
			ReplyToID: in.ReplyToID, IdempotencyKey: in.IdempotencyKey, CreatedAt: now,
		})
		if db.IsForeignKeyViolation(err, "messages_reply_to_fkey") {
			return errReplyOutside
		}
		if err != nil {
			return err
		}
		if len(agentIDs) > 0 {
			if err := q.MessageInsertRecipients(ctx, store.MessageInsertRecipientsParams{MessageID: id, AgentIds: agentIDs}); err != nil {
				return fmt.Errorf("insert recipients: %w", err)
			}
		}
		// 4. Meaningful activity and progress (human or agent timestamps; findings).
		return d.Activity.Touch(ctx, q, activity.Touch{
			ChallengeID: wsID, Actor: activity.ActorOf(p), Finding: in.Kind == domain.MessageFinding,
			Progress: true, At: now,
		})
	})
	switch {
	case err == nil:
	case errors.Is(err, errDuplicate) || (in.IdempotencyKey != nil && isIdempotencyViolation(err)):
		// Replay, or a concurrent duplicate that won the race: answer with the original.
		res, found, ferr := replay(ctx, d, scope.WorkspaceID(), p, *in.IdempotencyKey)
		if ferr != nil || !found {
			return Result{}, fmt.Errorf("idempotent replay lookup: %v (found %v)", ferr, found)
		}
		return res, nil
	case errors.Is(err, errReplyOutside):
		return Result{}, replyInvalid()
	default:
		return Result{}, err
	}

	if joined.Changed {
		participation.Publish(ctx, d, joined.Participant.ID)
	}
	msg, err := Load(ctx, d.Queries, scope.WorkspaceID(), id)
	if err != nil {
		return Result{}, err
	}
	d.Broker.Publish(realtime.MessageCreated(scope.TeamID(), scope.Competition.ID, scope.WorkspaceID(), msg))
	return Result{Message: msg, Created: true, Joined: joined}, nil
}

func replyInvalid() error {
	return &InvalidError{Errors: []httpapi.FieldError{{Field: "reply_to_id", Message: "must reference a message of this challenge"}}}
}

func replay(ctx context.Context, d *app.Deps, wsID uuid.UUID, p *httpapi.Principal, key string) (Result, bool, error) {
	id, found, err := findByKey(ctx, d.Queries, wsID, p, key)
	if err != nil || !found {
		return Result{}, false, err
	}
	msg, err := Load(ctx, d.Queries, wsID, id)
	if err != nil {
		return Result{}, false, err
	}
	return Result{Message: msg}, true, nil
}

func findByKey(ctx context.Context, q *store.Queries, challengeID uuid.UUID, p *httpapi.Principal, key string) (uuid.UUID, bool, error) {
	id, err := q.MessageFindByIdempotencyKey(ctx, store.MessageFindByIdempotencyKeyParams{
		ChallengeID: challengeID, IdempotencyKey: &key, SenderUserID: p.UserIDPtr(), SenderAgentID: p.AgentIDPtr(),
	})
	if db.IsNoRows(err) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}

// checkRecipients checks that every targeted agent is a non-archived agent
// of the challenge's team with a participation record (any state) in the
// challenge's workspace. Agents of other teams are reported as unknown.
func checkRecipients(ctx context.Context, q *store.Queries, v *httpapi.Validator, scope httpapi.ChallengeScope, ids []uuid.UUID) error {
	seen := map[uuid.UUID]bool{}
	for i, id := range ids {
		if seen[id] {
			v.Add(fmt.Sprintf("recipients.agent_ids[%d]", i), "is listed more than once")
		}
		seen[id] = true
	}
	if v.HasErrors() {
		return nil
	}
	rows, err := q.MessageCheckRecipients(ctx, store.MessageCheckRecipientsParams{
		ChallengeID: scope.WorkspaceID(), TeamID: scope.TeamID(), AgentIds: ids,
	})
	if err != nil {
		return fmt.Errorf("message: check recipients: %w", err)
	}
	found := make(map[uuid.UUID]store.MessageCheckRecipientsRow, len(rows))
	for _, row := range rows {
		found[row.ID] = row
	}
	for i, id := range ids {
		field := fmt.Sprintf("recipients.agent_ids[%d]", i)
		row, ok := found[id]
		switch {
		case !ok:
			v.Add(field, "is not an agent of this team")
		case row.ArchivedAt != nil:
			v.Add(field, "is an archived agent")
		case !row.Participated:
			v.Add(field, "has not joined this challenge (an agent must have a participation record to be addressed)")
		}
	}
	return nil
}
