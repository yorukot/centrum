-- Owned by internal/message. Query names are prefixed with "Message".
--
-- Every listing returns sqlc.embed(messages) plus the sender columns
-- (sender_user_name, sender_agent_name, sender_agent_owner_id,
-- sender_agent_owner_name) so internal/message can build api.Message.

-- Allocates the next challenge-local seq. The UPDATE keeps the challenge row
-- locked until commit, so commit order equals seq order
-- (docs/src/content/docs/database/overview.md, "Message order").
-- name: MessageAllocateSeq :one
UPDATE challenges SET message_seq = message_seq + 1 WHERE id = @challenge_id RETURNING message_seq;

-- challenge_id is the workspace primary; origin_challenge_id the challenge
-- the message was posted through.
-- name: MessageInsert :one
INSERT INTO messages (id, team_id, challenge_id, origin_challenge_id, seq, sender_kind, sender_user_id,
                      sender_agent_id, recipient_type, kind, content, reply_to_id, idempotency_key, created_at)
VALUES (@id, @team_id, @challenge_id, @origin_challenge_id, @seq, @sender_kind, sqlc.narg(sender_user_id)::uuid,
        sqlc.narg(sender_agent_id)::uuid, @recipient_type, @kind, @content,
        sqlc.narg(reply_to_id)::uuid, sqlc.narg(idempotency_key)::text, @created_at::timestamptz)
RETURNING *;

-- name: MessageInsertRecipients :exec
INSERT INTO message_recipients (message_id, agent_id)
SELECT @message_id::uuid, unnest(@agent_ids::uuid[]);

-- name: MessageFindByIdempotencyKey :one
SELECT id FROM messages
WHERE challenge_id = @challenge_id
  AND idempotency_key = @idempotency_key
  AND (sender_user_id = sqlc.narg(sender_user_id)::uuid OR sender_agent_id = sqlc.narg(sender_agent_id)::uuid);

-- Candidate recipients: the subset of ids that are agents of the team, with
-- their archive state and whether they have a participation record (any
-- state) in the challenge.
-- name: MessageCheckRecipients :many
SELECT a.id, a.archived_at,
       EXISTS (SELECT 1 FROM challenge_participants p
               WHERE p.challenge_id = @challenge_id AND p.agent_id = a.id) AS participated
FROM agents a
WHERE a.team_id = @team_id AND a.id = ANY(@agent_ids::uuid[]);

-- name: MessageExistsInChallenge :one
SELECT EXISTS (SELECT 1 FROM messages WHERE id = @id AND challenge_id = @challenge_id);

-- name: MessageGet :one
SELECT sqlc.embed(messages),
       u.display_name AS sender_user_name,
       a.name AS sender_agent_name,
       a.owner_user_id AS sender_agent_owner_id,
       ou.display_name AS sender_agent_owner_name
FROM messages
LEFT JOIN users u ON u.id = messages.sender_user_id
LEFT JOIN agents a ON a.id = messages.sender_agent_id
LEFT JOIN users ou ON ou.id = a.owner_user_id
WHERE messages.challenge_id = @challenge_id AND messages.id = @id;

-- name: MessageListByIDs :many
SELECT sqlc.embed(messages),
       u.display_name AS sender_user_name,
       a.name AS sender_agent_name,
       a.owner_user_id AS sender_agent_owner_id,
       ou.display_name AS sender_agent_owner_name
FROM messages
LEFT JOIN users u ON u.id = messages.sender_user_id
LEFT JOIN agents a ON a.id = messages.sender_agent_id
LEFT JOIN users ou ON ou.id = a.owner_user_id
WHERE messages.id = ANY(@ids::uuid[]);

-- History, forward: the first row_limit messages with seq > after.
-- for_agent_id restricts to that agent's inbox (broadcasts, addressed to it, sent by it).
-- name: MessageListAfter :many
SELECT sqlc.embed(messages),
       u.display_name AS sender_user_name,
       a.name AS sender_agent_name,
       a.owner_user_id AS sender_agent_owner_id,
       ou.display_name AS sender_agent_owner_name
FROM messages
LEFT JOIN users u ON u.id = messages.sender_user_id
LEFT JOIN agents a ON a.id = messages.sender_agent_id
LEFT JOIN users ou ON ou.id = a.owner_user_id
WHERE messages.challenge_id = @challenge_id
  AND messages.seq > @after::bigint
  AND (sqlc.narg(kind)::text IS NULL OR messages.kind = sqlc.narg(kind)::text)
  AND (sqlc.narg(sender_agent_id)::uuid IS NULL OR messages.sender_agent_id = sqlc.narg(sender_agent_id)::uuid)
  AND (sqlc.narg(sender_user_id)::uuid IS NULL OR messages.sender_user_id = sqlc.narg(sender_user_id)::uuid)
  AND (sqlc.narg(for_agent_id)::uuid IS NULL
       OR messages.recipient_type = 'all'
       OR messages.sender_agent_id = sqlc.narg(for_agent_id)::uuid
       OR EXISTS (SELECT 1 FROM message_recipients mr
                  WHERE mr.message_id = messages.id AND mr.agent_id = sqlc.narg(for_agent_id)::uuid))
ORDER BY messages.seq ASC
LIMIT @row_limit;

-- History, backward: the last row_limit messages with seq < before (newest first;
-- the caller reverses them).
-- name: MessageListBefore :many
SELECT sqlc.embed(messages),
       u.display_name AS sender_user_name,
       a.name AS sender_agent_name,
       a.owner_user_id AS sender_agent_owner_id,
       ou.display_name AS sender_agent_owner_name
FROM messages
LEFT JOIN users u ON u.id = messages.sender_user_id
LEFT JOIN agents a ON a.id = messages.sender_agent_id
LEFT JOIN users ou ON ou.id = a.owner_user_id
WHERE messages.challenge_id = @challenge_id
  AND messages.seq < @before::bigint
  AND (sqlc.narg(kind)::text IS NULL OR messages.kind = sqlc.narg(kind)::text)
  AND (sqlc.narg(sender_agent_id)::uuid IS NULL OR messages.sender_agent_id = sqlc.narg(sender_agent_id)::uuid)
  AND (sqlc.narg(sender_user_id)::uuid IS NULL OR messages.sender_user_id = sqlc.narg(sender_user_id)::uuid)
  AND (sqlc.narg(for_agent_id)::uuid IS NULL
       OR messages.recipient_type = 'all'
       OR messages.sender_agent_id = sqlc.narg(for_agent_id)::uuid
       OR EXISTS (SELECT 1 FROM message_recipients mr
                  WHERE mr.message_id = messages.id AND mr.agent_id = sqlc.narg(for_agent_id)::uuid))
ORDER BY messages.seq DESC
LIMIT @row_limit;

-- The agent inbox: broadcasts, messages addressed to the agent and the
-- agent's own messages with seq > after, ascending.
-- name: MessageInbox :many
SELECT sqlc.embed(messages),
       u.display_name AS sender_user_name,
       a.name AS sender_agent_name,
       a.owner_user_id AS sender_agent_owner_id,
       ou.display_name AS sender_agent_owner_name
FROM messages
LEFT JOIN users u ON u.id = messages.sender_user_id
LEFT JOIN agents a ON a.id = messages.sender_agent_id
LEFT JOIN users ou ON ou.id = a.owner_user_id
WHERE messages.challenge_id = @challenge_id
  AND messages.seq > @after::bigint
  AND (messages.recipient_type = 'all'
       OR messages.sender_agent_id = @agent_id::uuid
       OR EXISTS (SELECT 1 FROM message_recipients mr
                  WHERE mr.message_id = messages.id AND mr.agent_id = @agent_id::uuid))
ORDER BY messages.seq ASC
LIMIT @row_limit;

-- name: MessageRecipientsFor :many
SELECT mr.message_id, a.id AS agent_id, a.name AS agent_name,
       a.owner_user_id AS owner_id, u.display_name AS owner_name
FROM message_recipients mr
JOIN agents a ON a.id = mr.agent_id
JOIN users u ON u.id = a.owner_user_id
WHERE mr.message_id = ANY(@message_ids::uuid[])
ORDER BY mr.message_id, lower(a.name), a.id;

-- name: MessageReceiptCounts :many
SELECT message_id, count(*) AS retrieved, count(acknowledged_at) AS acknowledged
FROM message_receipts
WHERE message_id = ANY(@message_ids::uuid[])
GROUP BY message_id;

-- name: MessageDeliveriesFor :many
SELECT message_id, retrieved_at, acknowledged_at
FROM message_receipts
WHERE agent_id = @agent_id AND message_id = ANY(@message_ids::uuid[]);

-- Artifacts attached to messages (not removed), oldest first.
-- name: MessageAttachmentsFor :many
SELECT sqlc.embed(attachments),
       u.display_name AS uploader_user_name,
       a.name AS uploader_agent_name,
       a.owner_user_id AS uploader_agent_owner_id,
       ou.display_name AS uploader_agent_owner_name
FROM attachments
LEFT JOIN users u ON u.id = attachments.uploaded_by_user_id
LEFT JOIN agents a ON a.id = attachments.uploaded_by_agent_id
LEFT JOIN users ou ON ou.id = a.owner_user_id
WHERE attachments.message_id = ANY(@message_ids::uuid[])
  AND attachments.removed_at IS NULL
ORDER BY attachments.created_at, attachments.id;

-- Records first retrieval (retrieved_at is never overwritten).
-- name: MessageRecordRetrieved :exec
INSERT INTO message_receipts (message_id, agent_id, retrieved_at)
SELECT unnest(@message_ids::uuid[]), @agent_id::uuid, @now::timestamptz
ON CONFLICT (message_id, agent_id) DO NOTHING;

-- name: MessageGetInboxCursor :one
SELECT inbox_cursor FROM challenge_participants
WHERE challenge_id = @challenge_id AND agent_id = @agent_id;

-- Monotonic: the stored cursor never moves backwards. It only moves when the
-- page started at or before it (after <= inbox_cursor), so every inbox
-- message with seq <= inbox_cursor was returned at least once and after=last
-- never skips a message (an agent polling with a cursor of another seq space,
-- e.g. right after a merge, does not move it).
-- name: MessageAdvanceInboxCursor :exec
UPDATE challenge_participants SET inbox_cursor = @cursor::bigint
WHERE challenge_id = @challenge_id AND agent_id = @agent_id
  AND inbox_cursor < @cursor::bigint AND inbox_cursor >= @after::bigint;

-- Whether a message of the challenge is in the agent's inbox, and why.
-- name: MessageInboxVisibility :one
SELECT m.id, m.sender_agent_id, m.recipient_type,
       EXISTS (SELECT 1 FROM message_recipients mr
               WHERE mr.message_id = m.id AND mr.agent_id = @agent_id::uuid) AS is_recipient
FROM messages m
WHERE m.challenge_id = @challenge_id AND m.id = @id;

-- Idempotent: keeps the first retrieved_at and acknowledged_at.
-- name: MessageAcknowledge :one
INSERT INTO message_receipts (message_id, agent_id, retrieved_at, acknowledged_at)
VALUES (@message_id, @agent_id, @now::timestamptz, @now::timestamptz)
ON CONFLICT (message_id, agent_id) DO UPDATE
    SET acknowledged_at = COALESCE(message_receipts.acknowledged_at, EXCLUDED.acknowledged_at)
RETURNING *;

-- Receipts of one message: every recipient agent (timestamps NULL until
-- retrieved) plus every other agent that retrieved it (broadcasts).
-- name: MessageListReceipts :many
SELECT a.id AS agent_id, a.name AS agent_name, a.owner_user_id AS owner_id, u.display_name AS owner_name,
       r.retrieved_at, r.acknowledged_at
FROM (SELECT mr.agent_id FROM message_recipients mr WHERE mr.message_id = @message_id
      UNION
      SELECT rc.agent_id FROM message_receipts rc WHERE rc.message_id = @message_id) x
JOIN agents a ON a.id = x.agent_id
JOIN users u ON u.id = a.owner_user_id
LEFT JOIN message_receipts r ON r.message_id = @message_id AND r.agent_id = x.agent_id
ORDER BY lower(a.name), a.id;

-- name: MessageAgentRef :one
SELECT a.id, a.name, a.owner_user_id, u.display_name AS owner_name
FROM agents a
JOIN users u ON u.id = a.owner_user_id
WHERE a.id = @id;
