-- Owned by internal/participation. Query names are prefixed with "Participation".

-- The caller's participation row, locked for the rest of the transaction
-- (exactly one of user_id/agent_id is non-NULL).
-- name: ParticipationLockOwn :one
SELECT * FROM challenge_participants
WHERE challenge_id = @challenge_id
  AND (user_id = sqlc.narg(user_id)::uuid OR agent_id = sqlc.narg(agent_id)::uuid)
FOR UPDATE;

-- Inserts a new participation unless one exists already (a concurrent join);
-- no row is returned in that case and the caller re-reads with ParticipationLockOwn.
-- name: ParticipationInsert :one
INSERT INTO challenge_participants (id, challenge_id, kind, user_id, agent_id, status, objective,
                                    joined_at, finished_at, status_updated_at, created_at, updated_at)
VALUES (@id, @challenge_id, @kind, sqlc.narg(user_id)::uuid, sqlc.narg(agent_id)::uuid, @status,
        sqlc.narg(objective)::text, @now::timestamptz, sqlc.narg(finished_at)::timestamptz,
        @now::timestamptz, @now::timestamptz, @now::timestamptz)
ON CONFLICT DO NOTHING
RETURNING *;

-- Writes the full mutable state of a participation (computed by the caller
-- under the row lock).
-- name: ParticipationSave :one
UPDATE challenge_participants SET
    status            = @status,
    objective         = sqlc.narg(objective)::text,
    joined_at         = @joined_at::timestamptz,
    left_at           = sqlc.narg(left_at)::timestamptz,
    finished_at       = sqlc.narg(finished_at)::timestamptz,
    status_updated_at = sqlc.narg(status_updated_at)::timestamptz,
    updated_at        = @now::timestamptz
WHERE id = @id
RETURNING *;

-- name: ParticipationGetDetail :one
SELECT sqlc.embed(challenge_participants),
       u.display_name AS user_name,
       a.name AS agent_name,
       a.owner_user_id AS agent_owner_id,
       ou.display_name AS agent_owner_name,
       c.competition_id,
       co.team_id
FROM challenge_participants
JOIN challenges c ON c.id = challenge_participants.challenge_id
JOIN competitions co ON co.id = c.competition_id
LEFT JOIN users u ON u.id = challenge_participants.user_id
LEFT JOIN agents a ON a.id = challenge_participants.agent_id
LEFT JOIN users ou ON ou.id = a.owner_user_id
WHERE challenge_participants.id = @id;

-- Current participants first (most recent meaningful activity first), then
-- former participants (most recently left first).
-- name: ParticipationListForChallenge :many
SELECT sqlc.embed(challenge_participants),
       u.display_name AS user_name,
       a.name AS agent_name,
       a.owner_user_id AS agent_owner_id,
       ou.display_name AS agent_owner_name
FROM challenge_participants
LEFT JOIN users u ON u.id = challenge_participants.user_id
LEFT JOIN agents a ON a.id = challenge_participants.agent_id
LEFT JOIN users ou ON ou.id = a.owner_user_id
WHERE challenge_participants.challenge_id = @challenge_id
  AND (@include_left::boolean OR challenge_participants.left_at IS NULL)
  AND (sqlc.narg(kind)::text IS NULL OR challenge_participants.kind = sqlc.narg(kind)::text)
ORDER BY (challenge_participants.left_at IS NOT NULL),
         challenge_participants.left_at DESC,
         challenge_participants.last_activity_at DESC NULLS LAST,
         challenge_participants.joined_at DESC,
         challenge_participants.id;

-- name: ParticipationListForAgent :many
SELECT sqlc.embed(challenge_participants),
       a.name AS agent_name,
       a.owner_user_id AS agent_owner_id,
       ou.display_name AS agent_owner_name,
       c.id AS challenge_id_ref,
       c.competition_id AS challenge_competition_id,
       c.name AS challenge_name,
       c.category AS challenge_category,
       c.points AS challenge_points,
       c.status AS challenge_status,
       c.official_status AS challenge_official_status,
       co.name AS competition_name,
       co.provider_kind AS competition_provider_kind
FROM challenge_participants
JOIN agents a ON a.id = challenge_participants.agent_id
JOIN users ou ON ou.id = a.owner_user_id
JOIN challenges c ON c.id = challenge_participants.challenge_id
JOIN competitions co ON co.id = c.competition_id
WHERE challenge_participants.agent_id = @agent_id
  AND (@include_left::boolean OR challenge_participants.left_at IS NULL)
ORDER BY challenge_participants.last_activity_at DESC NULLS LAST,
         challenge_participants.joined_at DESC,
         challenge_participants.id;
