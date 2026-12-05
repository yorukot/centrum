-- Owned by internal/supervisor (and the fleet endpoints in internal/agentapi).
-- Query names are prefixed with "Supervisor". A supervisor is an agents row
-- with kind 'supervisor'; its workers point at it with supervisor_id; see
-- (docs/src/content/docs/agents/supervisor.md).

-- Lower-cased names of the team's active agents, for planning worker names.
-- name: SupervisorTakenNames :many
SELECT lower(name)::text AS name FROM agents
WHERE team_id = @team_id AND archived_at IS NULL;

-- The newest active worker of a supervisor: add-worker defaults (harness,
-- model, name prefix) come from it.
-- name: SupervisorNewestWorker :one
SELECT * FROM agents
WHERE supervisor_id = @supervisor_id::uuid AND archived_at IS NULL
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- A supervisor's active workers, for the cap on adding workers. Call it with
-- the supervisor row locked, so two requests cannot both take the last place.
-- name: SupervisorWorkerCount :one
SELECT count(*) FROM agents
WHERE supervisor_id = @supervisor_id::uuid AND archived_at IS NULL;

-- The fleet: the supervisor's active workers (or, with worker_id, that one
-- worker, archived or not) with their challenge (the one stored as the
-- assignment, which names the folder; solved is read from its workspace)
-- and their participation in its workspace. Ordered by challenge, then
-- creation (claude-2 before claude-10).
-- name: SupervisorWorkers :many
SELECT sqlc.embed(agents),
       ac.name AS challenge_name,
       ac.category AS challenge_category,
       ac.points AS challenge_points,
       wc.status AS challenge_status,
       wc.official_status AS challenge_official_status,
       ac.competition_id AS challenge_competition_id,
       aco.name AS competition_name,
       p.status AS participation_status,
       p.objective AS participation_objective,
       p.status_updated_at AS participation_updated_at
FROM agents
LEFT JOIN challenges ac ON ac.id = agents.assigned_challenge_id
LEFT JOIN challenges wc ON wc.id = COALESCE(ac.merged_into_id, ac.id)
LEFT JOIN competitions aco ON aco.id = ac.competition_id
LEFT JOIN challenge_participants p ON p.agent_id = agents.id AND p.left_at IS NULL
     AND p.challenge_id = wc.id
WHERE agents.supervisor_id = @supervisor_id::uuid
  AND (sqlc.narg(worker_id)::uuid IS NULL AND agents.archived_at IS NULL
       OR agents.id = sqlc.narg(worker_id)::uuid)
ORDER BY agents.assigned_challenge_id NULLS LAST, agents.created_at, agents.id;

-- Every challenge of the team, in ID order: folder names are computed from
-- them (clashes get -2, -3 in this order).
-- name: SupervisorTeamChallenges :many
SELECT c.id, c.name FROM challenges c
JOIN competitions co ON co.id = c.competition_id
WHERE co.team_id = @team_id
ORDER BY c.id;

-- One worker of a supervisor by ID (archived included) or by name
-- (case-insensitive, active workers only). No row: not this supervisor's.
-- name: SupervisorFindWorker :one
SELECT * FROM agents
WHERE supervisor_id = @supervisor_id::uuid
  AND (id = sqlc.narg(id)::uuid
       OR (sqlc.narg(id)::uuid IS NULL AND archived_at IS NULL AND lower(name) = lower(@name::text)))
ORDER BY archived_at NULLS FIRST
LIMIT 1;

-- Challenges of the team a supervisor may put workers on (GET
-- /me/fleet/challenges; merged duplicates left out), with how many of its
-- workers each has. No descriptions or other content: a supervisor never
-- reads challenges.
-- name: SupervisorChallenges :many
SELECT c.id, c.name, c.category, c.points, c.status, c.official_status,
       COALESCE(c.merged_into_id, c.id)::uuid AS workspace_id,
       c.competition_id, co.name AS competition_name,
       (SELECT count(*) FROM agents w
         WHERE w.supervisor_id = @supervisor_id::uuid AND w.archived_at IS NULL
           AND w.assigned_challenge_id = c.id) AS worker_count
FROM challenges c
JOIN competitions co ON co.id = c.competition_id
WHERE co.team_id = @team_id AND c.merged_into_id IS NULL
  AND (@include_solved::boolean OR (c.status <> 'solved' AND c.official_status <> 'solved'))
ORDER BY co.name, c.category, lower(c.name), c.id;

-- The check-in: what the supervisor was last told (checkin_state, shared
-- with workers' check-ins; checkin_challenge_id stays NULL) and the cursor
-- of the user's instructions.
-- name: SupervisorSaveCheckin :exec
UPDATE agents SET
    fleet_cursor  = GREATEST(fleet_cursor, @cursor::bigint),
    checkin_state = @state::jsonb,
    checkin_at    = @now::timestamptz
WHERE id = @id;

-- A fleet change made by the supervisor itself is written into its stored
-- snapshot, so the next check-in does not report it back as a person's.
-- name: SupervisorSetState :exec
UPDATE agents SET checkin_state = @state::jsonb WHERE id = @id;

-- name: SupervisorSetHealth :exec
UPDATE agents SET health_state = @state::text, health_note = sqlc.narg(note)::text, health_at = @now::timestamptz
WHERE id = @id;

-- --- The thread --------------------------------------------------------------

-- The next seq of a supervisor's thread. Call it with the supervisor row
-- locked: seq is then gap-free and in commit order.
-- name: SupervisorMessageNextSeq :one
SELECT (COALESCE(max(seq), 0) + 1)::bigint AS seq FROM supervisor_messages WHERE supervisor_id = @supervisor_id;

-- name: SupervisorMessageCreate :one
INSERT INTO supervisor_messages (id, team_id, supervisor_id, seq, sender_user_id, content, idempotency_key, created_at)
VALUES (@id, @team_id, @supervisor_id, @seq, sqlc.narg(sender_user_id)::uuid, @content, sqlc.narg(idempotency_key)::text,
        @now::timestamptz)
RETURNING *;

-- The message a sender already posted with this Idempotency-Key (sender
-- NULL: the supervisor).
-- name: SupervisorMessageByKey :one
SELECT m.*, u.display_name AS sender_display_name
FROM supervisor_messages m
LEFT JOIN users u ON u.id = m.sender_user_id
WHERE m.supervisor_id = @supervisor_id AND m.idempotency_key = @idempotency_key::text
  AND m.sender_user_id IS NOT DISTINCT FROM sqlc.narg(sender_user_id)::uuid;

-- Forward: the first row_limit messages with seq > after. only_user keeps the
-- user's instructions (the check-in).
-- name: SupervisorMessageListAfter :many
SELECT m.*, u.display_name AS sender_display_name
FROM supervisor_messages m
LEFT JOIN users u ON u.id = m.sender_user_id
WHERE m.supervisor_id = @supervisor_id AND m.seq > @after::bigint
  AND (NOT @only_user::boolean OR m.sender_user_id IS NOT NULL)
ORDER BY m.seq ASC
LIMIT @row_limit;

-- Backward: the last row_limit messages with seq < before (newest first; the
-- caller reverses them).
-- name: SupervisorMessageListBefore :many
SELECT m.*, u.display_name AS sender_display_name
FROM supervisor_messages m
LEFT JOIN users u ON u.id = m.sender_user_id
WHERE m.supervisor_id = @supervisor_id AND m.seq < @before::bigint
ORDER BY m.seq DESC
LIMIT @row_limit;

-- name: SupervisorMessageLatestSeq :one
SELECT COALESCE(max(seq), 0)::bigint AS seq FROM supervisor_messages WHERE supervisor_id = @supervisor_id;
