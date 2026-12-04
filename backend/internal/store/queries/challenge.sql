-- Owned by internal/challenge. Query names are prefixed with "Challenge".
-- Participant and message counts read the collaboration tables (read-only).

-- Challenge list rows. Collaboration values (participant counts, last_*
-- timestamps, open blockers, message count, progress) are the workspace's:
-- for a merged challenge they are read from its primary (w); provider facts
-- and statuses stay per challenge (c). Counts consider current participants
-- only (left_at NULL). active = agent reporting "working" seen since @seen_after.
-- open_blocker_count = "blocker" messages newer than their sender's latest
-- participation status change or leave (see openapi ChallengeSummary).
--
-- Progress state (docs/src/content/docs/server/progress.md, "The progress
-- state"), evaluated at @stall_before = now - CENTRUM_STALL_AFTER and
-- @request_before = now - CENTRUM_UNANSWERED_REQUEST_AFTER:
--   done    the challenge itself is solved (status or official status);
--   active  the workspace's last_progress_at is at or after @stall_before;
--   stalled otherwise, while an agent is attached to the workspace: a current
--           participation that is not "finished", or a (non-archived) agent
--           assigned to a workspace member without a current participation;
--   idle    otherwise.
-- attention (empty for done and missing challenges): stalled; blocked (a
-- current agent participant reports "blocked", or an open blocker message);
-- unanswered_request (the workspace's newest "request" is older than
-- @request_before and nobody else posted after it); assigned_not_started (an
-- agent was assigned at or before @stall_before and has no current
-- participation in the workspace); flag_pending (a flag of a workspace
-- member is open: pending, rate_limited or error).
-- name: ChallengeListSummaries :many
SELECT c.id, c.competition_id, c.external_id, c.name, c.category, c.points, c.tags, c.status,
       c.official_status, c.official_solved_at, c.solved_at, c.provider_presence,
       c.merged_into_id, w.id AS workspace_id,
       (SELECT count(*) FROM challenges mc WHERE mc.merged_into_id = c.id)::bigint AS merged_count,
       w.last_human_update_at, w.last_agent_activity_at, w.last_finding_at, w.last_progress_at, w.message_seq,
       c.created_at, c.updated_at,
       (SELECT count(*) FROM challenge_participants p
         WHERE p.challenge_id = w.id AND p.left_at IS NULL AND p.kind = 'human')::bigint AS human_participant_count,
       (SELECT count(*) FROM challenge_participants p
         WHERE p.challenge_id = w.id AND p.left_at IS NULL AND p.kind = 'agent')::bigint AS agent_participant_count,
       (SELECT count(*) FROM challenge_participants p
         WHERE p.challenge_id = w.id AND p.left_at IS NULL AND p.kind = 'agent' AND p.status = 'working'
           AND p.last_seen_at >= @seen_after::timestamptz)::bigint AS active_agent_count,
       (SELECT count(*) FROM challenge_participants p
         WHERE p.challenge_id = w.id AND p.left_at IS NULL AND p.status = 'blocked')::bigint AS blocked_participant_count,
       s.open_blocker_count, s.attached_agent_count,
       ps.progress_state, att.attention
FROM challenges c
JOIN challenges w ON w.id = COALESCE(c.merged_into_id, c.id)
CROSS JOIN LATERAL (
    SELECT
       (SELECT count(*) FROM messages m
         LEFT JOIN challenge_participants sp
                ON sp.challenge_id = m.challenge_id
               AND ((m.sender_kind = 'human' AND sp.user_id = m.sender_user_id)
                 OR (m.sender_kind = 'agent' AND sp.agent_id = m.sender_agent_id))
         WHERE m.challenge_id = w.id AND m.kind = 'blocker'
           AND m.created_at > COALESCE(GREATEST(sp.status_updated_at, sp.left_at), '-infinity'::timestamptz)
       )::bigint AS open_blocker_count,
       ((SELECT count(*) FROM challenge_participants p
          WHERE p.challenge_id = w.id AND p.left_at IS NULL AND p.kind = 'agent' AND p.status <> 'finished')
        + (SELECT count(*) FROM agents a
            WHERE a.archived_at IS NULL
              AND a.assigned_challenge_id IN (SELECT m.id FROM challenges m WHERE m.id = w.id OR m.merged_into_id = w.id)
              AND NOT EXISTS (SELECT 1 FROM challenge_participants p
                              WHERE p.challenge_id = w.id AND p.agent_id = a.id AND p.left_at IS NULL))
       )::bigint AS attached_agent_count,
       EXISTS (SELECT 1 FROM challenge_participants p
                WHERE p.challenge_id = w.id AND p.left_at IS NULL AND p.kind = 'agent' AND p.status = 'blocked')
         AS blocked_agent,
       EXISTS (SELECT 1
                 FROM (SELECT m.seq, m.created_at, m.sender_user_id, m.sender_agent_id FROM messages m
                        WHERE m.challenge_id = w.id AND m.kind = 'request'
                        ORDER BY m.seq DESC LIMIT 1) r
                WHERE r.created_at <= @request_before::timestamptz
                  AND NOT EXISTS (SELECT 1 FROM messages x
                                   WHERE x.challenge_id = w.id AND x.seq > r.seq
                                     AND (x.sender_user_id IS DISTINCT FROM r.sender_user_id
                                          OR x.sender_agent_id IS DISTINCT FROM r.sender_agent_id)))
         AS unanswered_request,
       EXISTS (SELECT 1 FROM agents a
                WHERE a.archived_at IS NULL
                  AND a.assigned_challenge_id IN (SELECT m.id FROM challenges m WHERE m.id = w.id OR m.merged_into_id = w.id)
                  AND a.assigned_at <= @stall_before::timestamptz
                  AND NOT EXISTS (SELECT 1 FROM challenge_participants p
                                  WHERE p.challenge_id = w.id AND p.agent_id = a.id AND p.left_at IS NULL))
         AS assigned_not_started,
       EXISTS (SELECT 1 FROM challenges m
                JOIN flags f ON f.challenge_id = m.id AND f.status IN ('pending', 'rate_limited', 'error')
                WHERE m.id = w.id OR m.merged_into_id = w.id)
         AS flag_pending
) s
CROSS JOIN LATERAL (
    SELECT (CASE
        WHEN c.status = 'solved' OR c.official_status = 'solved' THEN 'done'
        WHEN w.last_progress_at >= @stall_before::timestamptz THEN 'active'
        WHEN s.attached_agent_count > 0 THEN 'stalled'
        ELSE 'idle' END)::text AS progress_state
) ps
CROSS JOIN LATERAL (
    SELECT (CASE WHEN ps.progress_state = 'done' OR c.provider_presence <> 'present' THEN '{}'::text[]
        ELSE array_remove(ARRAY[
            CASE WHEN s.flag_pending THEN 'flag_pending' END,
            CASE WHEN ps.progress_state = 'stalled' THEN 'stalled' END,
            CASE WHEN s.blocked_agent OR s.open_blocker_count > 0 THEN 'blocked' END,
            CASE WHEN s.unanswered_request THEN 'unanswered_request' END,
            CASE WHEN s.assigned_not_started THEN 'assigned_not_started' END]::text[], NULL) END)::text[] AS attention
) att
WHERE c.competition_id = @competition_id
  AND (sqlc.narg(challenge_id)::uuid IS NULL OR c.id = sqlc.narg(challenge_id)::uuid)
  AND (sqlc.narg(category)::text IS NULL OR c.category = sqlc.narg(category)::text)
  AND (sqlc.narg(status)::text IS NULL OR c.status = sqlc.narg(status)::text)
  AND (sqlc.narg(official_status)::text IS NULL OR c.official_status = sqlc.narg(official_status)::text)
  AND (sqlc.narg(provider_presence)::text IS NULL OR c.provider_presence = sqlc.narg(provider_presence)::text)
  AND (@include_missing::boolean OR c.provider_presence = 'present')
  AND (sqlc.narg(progress_states)::text[] IS NULL OR ps.progress_state = ANY(sqlc.narg(progress_states)::text[]))
  AND (sqlc.narg(needs_attention)::boolean IS NULL
       OR (cardinality(att.attention) > 0) = sqlc.narg(needs_attention)::boolean)
  AND (sqlc.narg(q)::text IS NULL
       OR c.name ILIKE '%' || sqlc.narg(q)::text || '%'
       OR c.category ILIKE '%' || sqlc.narg(q)::text || '%'
       OR EXISTS (SELECT 1 FROM unnest(c.tags) t WHERE t ILIKE '%' || sqlc.narg(q)::text || '%'))
ORDER BY lower(c.category), c.points, lower(c.name), c.id;

-- Non-archived agents assigned to a workspace (any member of it), for
-- Challenge.assigned_agents.
-- name: ChallengeAssignedAgents :many
SELECT a.id, a.name, a.owner_user_id, u.display_name AS owner_display_name
FROM agents a
JOIN users u ON u.id = a.owner_user_id
WHERE a.archived_at IS NULL
  AND a.assigned_challenge_id IN (SELECT m.id FROM challenges m WHERE m.id = @workspace_id OR m.merged_into_id = @workspace_id)
ORDER BY lower(a.name), a.id;

-- Current human participants per workspace (participations live on
-- workspace primaries; ChallengeSummary.human_participants of a merged
-- challenge are its primary's). workspace_id narrows to one workspace.
-- name: ChallengeListHumanParticipants :many
SELECT p.challenge_id, u.id AS user_id, u.display_name
FROM challenge_participants p
JOIN challenges c ON c.id = p.challenge_id
JOIN users u ON u.id = p.user_id
WHERE c.competition_id = @competition_id
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR c.id = sqlc.narg(workspace_id)::uuid)
  AND p.kind = 'human' AND p.left_at IS NULL
ORDER BY p.challenge_id, p.joined_at, u.id;

-- The latest finding message of each workspace (messages live on workspace
-- primaries) with its sender.
-- name: ChallengeListLastFindings :many
SELECT DISTINCT ON (m.challenge_id)
       m.challenge_id, m.id, m.seq, m.kind, left(m.content, 200)::text AS excerpt, m.created_at,
       m.sender_kind, m.sender_user_id, u.display_name AS sender_user_name,
       m.sender_agent_id, a.name AS sender_agent_name, a.owner_user_id AS sender_agent_owner_id,
       ou.display_name AS sender_agent_owner_name
FROM messages m
JOIN challenges c ON c.id = m.challenge_id
LEFT JOIN users u ON u.id = m.sender_user_id
LEFT JOIN agents a ON a.id = m.sender_agent_id
LEFT JOIN users ou ON ou.id = a.owner_user_id
WHERE c.competition_id = @competition_id
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR c.id = sqlc.narg(workspace_id)::uuid)
  AND m.kind = 'finding'
ORDER BY m.challenge_id, m.seq DESC;

-- Detail-only fields of a challenge. message_seq is the workspace's;
-- attachment_count covers every workspace member (GET .../attachments).
-- name: ChallengeGetDetail :one
SELECT c.description, c.connection_info, w.message_seq, c.provider_synced_at,
       c.solved_by_user_id, su.display_name AS solved_by_name,
       co.id AS competition_id, co.name AS competition_name, co.provider_kind AS competition_provider_kind,
       (SELECT count(*) FROM attachments a
         JOIN challenges m ON m.id = a.challenge_id
         WHERE (m.id = w.id OR m.merged_into_id = w.id) AND a.removed_at IS NULL)::bigint AS attachment_count,
       ci.auth_mode AS integration_auth_mode,
       (ci.encrypted_credentials IS NOT NULL)::boolean AS integration_has_credentials,
       c.external_id
FROM challenges c
JOIN challenges w ON w.id = COALESCE(c.merged_into_id, c.id)
JOIN competitions co ON co.id = c.competition_id
LEFT JOIN users su ON su.id = c.solved_by_user_id
LEFT JOIN competition_integrations ci ON ci.competition_id = co.id
WHERE c.id = @id;

-- References of a primary and the challenges merged into it (merged_into,
-- merged_challenges of the Challenge detail).
-- name: ChallengeWorkspaceRefs :many
SELECT id, competition_id, name, category, points, status, official_status, merged_into_id
FROM challenges
WHERE id = @workspace_id OR merged_into_id = @workspace_id
ORDER BY lower(category), points, lower(name), id;

-- name: ChallengeCreateLocal :one
INSERT INTO challenges (id, competition_id, external_id, name, description, category, points, tags,
                        connection_info, official_status, status, solved_at, solved_by_user_id,
                        created_at, updated_at)
VALUES (@id, @competition_id, NULL, @name, @description, @category, @points, @tags,
        @connection_info, 'unknown', @status, @solved_at, @solved_by_user_id, @created_at, @created_at)
RETURNING *;

-- Writes the collaboration status and (for local challenges) the
-- provider-owned fields; the handler passes the final values.
-- name: ChallengeUpdate :exec
UPDATE challenges SET
    status = @status,
    solved_at = @solved_at,
    solved_by_user_id = @solved_by_user_id,
    name = @name,
    description = @description,
    category = @category,
    points = @points,
    tags = @tags,
    connection_info = @connection_info,
    updated_at = @updated_at
WHERE id = @id;

-- ---------------------------------------------------------------------------
-- Merging (challenge.Merge / challenge.Unmerge). The caller holds the locks
-- of (docs/src/content/docs/database/queries.md, "Lock order"): both
-- primaries FOR UPDATE, the merged challenge's members FOR NO KEY UPDATE, all
-- in ID order.

-- Moves every message of from_id to the end of to_id's timeline: same IDs,
-- created_at, recipients and receipts; new contiguous seqs after base_seq
-- (to_id's message_seq) in the original order; origin_challenge_id kept. An
-- idempotency key that would collide with one of to_id's messages (same
-- sender) is cleared on the moved message. One statement, so replies (which
-- reference (challenge_id, id)) move together with their targets.
-- name: ChallengeMoveMessages :execrows
UPDATE messages m SET
    challenge_id = @to_id::uuid,
    seq = o.new_seq,
    idempotency_key = CASE
        WHEN m.idempotency_key IS NOT NULL AND EXISTS (
            SELECT 1 FROM messages x
            WHERE x.challenge_id = @to_id::uuid
              AND x.idempotency_key = m.idempotency_key
              AND (x.sender_user_id = m.sender_user_id OR x.sender_agent_id = m.sender_agent_id))
        THEN NULL
        ELSE m.idempotency_key END
FROM (SELECT mm.id, (row_number() OVER (ORDER BY mm.seq)) + @base_seq::bigint AS new_seq
      FROM messages mm WHERE mm.challenge_id = @from_id::uuid) o
WHERE m.id = o.id;

-- Folds from_id's participations into to_id's rows of the same human/agent:
-- earliest joined_at, latest last_* timestamps, status/objective/finished_at
-- from whichever row changed status last, current if either is current;
-- to_id's inbox_cursor is kept.
-- name: ChallengeFoldParticipants :exec
UPDATE challenge_participants p SET
    joined_at         = LEAST(p.joined_at, o.joined_at),
    left_at           = CASE WHEN p.left_at IS NULL OR o.left_at IS NULL THEN NULL
                             ELSE GREATEST(p.left_at, o.left_at) END,
    status            = CASE WHEN COALESCE(o.status_updated_at, o.joined_at) > COALESCE(p.status_updated_at, p.joined_at)
                             THEN o.status ELSE p.status END,
    objective         = CASE WHEN COALESCE(o.status_updated_at, o.joined_at) > COALESCE(p.status_updated_at, p.joined_at)
                             THEN o.objective ELSE p.objective END,
    finished_at       = CASE WHEN COALESCE(o.status_updated_at, o.joined_at) > COALESCE(p.status_updated_at, p.joined_at)
                             THEN o.finished_at ELSE p.finished_at END,
    status_updated_at = GREATEST(p.status_updated_at, o.status_updated_at),
    last_seen_at      = GREATEST(p.last_seen_at, o.last_seen_at),
    last_activity_at  = GREATEST(p.last_activity_at, o.last_activity_at),
    created_at        = LEAST(p.created_at, o.created_at),
    updated_at        = @now::timestamptz
FROM challenge_participants o
WHERE p.challenge_id = @to_id::uuid AND o.challenge_id = @from_id::uuid
  AND (p.user_id = o.user_id OR p.agent_id = o.agent_id);

-- Removes from_id's participations that were folded into to_id.
-- name: ChallengeDeleteFoldedParticipants :exec
DELETE FROM challenge_participants o
WHERE o.challenge_id = @from_id::uuid
  AND EXISTS (SELECT 1 FROM challenge_participants p
              WHERE p.challenge_id = @to_id::uuid AND (p.user_id = o.user_id OR p.agent_id = o.agent_id));

-- Moves the remaining participations of from_id (only there) to to_id; their
-- inbox cursor restarts at 0 in to_id's seq space.
-- name: ChallengeMoveParticipants :exec
UPDATE challenge_participants SET challenge_id = @to_id::uuid, inbox_cursor = 0, updated_at = @now::timestamptz
WHERE challenge_id = @from_id::uuid;

-- Flattens: the challenges merged into from_id now belong to to_id.
-- name: ChallengeRepointMerged :exec
UPDATE challenges SET merged_into_id = @to_id::uuid, workspace_epoch = workspace_epoch + 1,
    updated_at = @now::timestamptz
WHERE merged_into_id = @from_id::uuid;

-- Marks id as merged into primary_id; its (moved) thread is empty now.
-- name: ChallengeSetMerged :exec
UPDATE challenges SET merged_into_id = @primary_id::uuid, message_seq = 0,
    workspace_epoch = workspace_epoch + 1, updated_at = @now::timestamptz
WHERE id = @id;

-- The primary absorbs a merged challenge: moved message count, greatest
-- collaboration timestamps of both, epoch bump.
-- name: ChallengeAbsorb :exec
UPDATE challenges p SET
    message_seq            = p.message_seq + @moved::bigint,
    last_human_update_at   = GREATEST(p.last_human_update_at, s.last_human_update_at),
    last_agent_activity_at = GREATEST(p.last_agent_activity_at, s.last_agent_activity_at),
    last_finding_at        = GREATEST(p.last_finding_at, s.last_finding_at),
    last_progress_at       = GREATEST(p.last_progress_at, s.last_progress_at),
    workspace_epoch        = p.workspace_epoch + 1,
    updated_at             = @now::timestamptz
FROM challenges s
WHERE p.id = @primary_id AND s.id = @source_id;

-- Splits id out of its workspace (it starts with an empty thread).
-- name: ChallengeSetUnmerged :exec
UPDATE challenges SET merged_into_id = NULL, workspace_epoch = workspace_epoch + 1,
    updated_at = @now::timestamptz
WHERE id = @id;

-- name: ChallengeBumpEpoch :exec
UPDATE challenges SET workspace_epoch = workspace_epoch + 1, updated_at = @now::timestamptz WHERE id = @id;
