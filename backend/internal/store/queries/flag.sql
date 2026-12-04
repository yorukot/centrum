-- Owned by internal/flag (flag proposal, review and submission). Query names
-- are prefixed with "Flag". Lists return IDs in order; FlagDetails hydrates
-- them (one row shape for every response). Status transitions are
-- conditional updates (WHERE status IN ...), so concurrent requests cannot
-- both start a submission.

-- Creates a flag unless the value is already listed for the challenge (no
-- row then: read it with FlagGetByValue).
-- name: FlagInsert :one
INSERT INTO flags (id, team_id, challenge_id, value, note, proposed_by_agent_id, proposed_by_user_id,
                   created_at, updated_at)
VALUES (@id, @team_id, @challenge_id, @value, sqlc.narg(note), sqlc.narg(agent_id), sqlc.narg(user_id),
        @now::timestamptz, @now::timestamptz)
ON CONFLICT (challenge_id, value) DO NOTHING
RETURNING *;

-- name: FlagGetByValue :one
SELECT * FROM flags WHERE challenge_id = @challenge_id AND value = @value;

-- name: FlagGet :one
SELECT * FROM flags WHERE id = @id;

-- The full rows of ids (any order; the caller restores it). can_submit: a
-- CTFd integration with credentials (auth mode not none) and an imported
-- challenge (domain.CanSubmitFlags).
-- name: FlagDetails :many
SELECT sqlc.embed(f),
       c.competition_id, c.name AS challenge_name, c.category AS challenge_category,
       c.points AS challenge_points, c.status AS challenge_status,
       c.official_status AS challenge_official_status, c.external_id AS challenge_external_id,
       co.name AS competition_name, co.provider_kind AS competition_provider_kind,
       ci.auth_mode AS integration_auth_mode,
       (ci.encrypted_credentials IS NOT NULL)::boolean AS integration_has_credentials,
       pa.name AS agent_name, pa.harness AS agent_harness, pa.owner_user_id AS agent_owner_id,
       pao.display_name AS agent_owner_name,
       pu.display_name AS proposer_user_name,
       su.display_name AS submitted_by_name,
       du.display_name AS dismissed_by_name
FROM flags f
JOIN challenges c ON c.id = f.challenge_id
JOIN competitions co ON co.id = c.competition_id
LEFT JOIN competition_integrations ci ON ci.competition_id = co.id
LEFT JOIN agents pa ON pa.id = f.proposed_by_agent_id
LEFT JOIN users pao ON pao.id = pa.owner_user_id
LEFT JOIN users pu ON pu.id = f.proposed_by_user_id
LEFT JOIN users su ON su.id = f.submitted_by_user_id
LEFT JOIN users du ON du.id = f.dismissed_by_user_id
WHERE f.id = ANY(@ids::uuid[]);

-- The team's flags, newest first (cursor: created_at, id). Competition
-- filters see archived competitions too (a flag link must resolve).
-- name: FlagListTeam :many
SELECT f.id, f.created_at
FROM flags f
JOIN challenges c ON c.id = f.challenge_id
WHERE f.team_id = @team_id
  AND (sqlc.narg(competition_id)::uuid IS NULL OR c.competition_id = sqlc.narg(competition_id)::uuid)
  AND (sqlc.narg(challenge_id)::uuid IS NULL OR f.challenge_id = sqlc.narg(challenge_id)::uuid)
  AND (sqlc.narg(statuses)::text[] IS NULL OR f.status = ANY(sqlc.narg(statuses)::text[]))
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (f.created_at, f.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY f.created_at DESC, f.id DESC
LIMIT @row_limit;

-- Flags per status for the same filters as FlagListTeam (without status
-- and cursor).
-- name: FlagCountTeam :many
SELECT f.status, count(*)::bigint AS n
FROM flags f
JOIN challenges c ON c.id = f.challenge_id
WHERE f.team_id = @team_id
  AND (sqlc.narg(competition_id)::uuid IS NULL OR c.competition_id = sqlc.narg(competition_id)::uuid)
  AND (sqlc.narg(challenge_id)::uuid IS NULL OR f.challenge_id = sqlc.narg(challenge_id)::uuid)
GROUP BY f.status;

-- Every flag of a workspace (the primary and the challenges merged into
-- it), newest first. row_limit bounds the agent layer's view.
-- name: FlagListWorkspace :many
SELECT f.id, f.status
FROM flags f
JOIN challenges m ON m.id = f.challenge_id
WHERE m.id = @workspace_id OR m.merged_into_id = @workspace_id
ORDER BY f.created_at DESC, f.id DESC
LIMIT @row_limit;

-- name: FlagCountWorkspace :one
SELECT count(*)::bigint
FROM flags f
JOIN challenges m ON m.id = f.challenge_id
WHERE m.id = @workspace_id OR m.merged_into_id = @workspace_id;

-- Starts a submission (or a manual verdict): only from pending,
-- rate_limited, error or dismissed. No row: the flag is judged or already
-- being submitted (re-read it to tell which). A pending report is dropped:
-- the outcome of this submission replaces it.
-- name: FlagBeginSubmit :one
UPDATE flags
SET status = 'submitting', submitted_by_user_id = @user_id, submitted_at = @now::timestamptz,
    report_due = false, updated_at = @now::timestamptz
WHERE id = @id AND status IN ('pending', 'rate_limited', 'error', 'dismissed')
RETURNING *;

-- Records the outcome of a submission started by FlagBeginSubmit. report:
-- a verdict the proposing agent is told about at its next check-in.
-- name: FlagFinishSubmit :one
UPDATE flags
SET status = @status, result_message = sqlc.narg(result_message), checked_by = sqlc.narg(checked_by),
    report_due = (@report::boolean AND proposed_by_agent_id IS NOT NULL), updated_at = @now::timestamptz
WHERE id = @id AND status = 'submitting'
RETURNING *;

-- A verdict recorded by hand (checked_by manual), from the statuses a
-- submission may start from.
-- name: FlagSetVerdict :one
UPDATE flags
SET status = @status, result_message = sqlc.narg(result_message), checked_by = 'manual',
    submitted_by_user_id = @user_id, submitted_at = @now::timestamptz,
    report_due = (proposed_by_agent_id IS NOT NULL), updated_at = @now::timestamptz
WHERE id = @id AND status IN ('pending', 'rate_limited', 'error', 'dismissed')
RETURNING *;

-- A human dismissal (only open flags).
-- name: FlagDismiss :one
UPDATE flags
SET status = 'dismissed', result_message = sqlc.narg(message), dismissed_by_user_id = @user_id,
    dismissed_at = @now::timestamptz, report_due = (proposed_by_agent_id IS NOT NULL), updated_at = @now::timestamptz
WHERE id = @id AND status IN ('pending', 'rate_limited', 'error')
RETURNING *;

-- The system dismissal when a challenge becomes solved: every open flag of
-- it, dismissed_by NULL, never reported to the proposing agents.
-- name: FlagDismissOpen :many
UPDATE flags
SET status = 'dismissed', result_message = @message, dismissed_by_user_id = NULL,
    dismissed_at = @now::timestamptz, report_due = false, updated_at = @now::timestamptz
WHERE challenge_id = @challenge_id AND status IN ('pending', 'rate_limited', 'error')
RETURNING *;

-- Submissions left "submitting" by a stopped server (or a lost request)
-- become error: the outcome is unknown.
-- name: FlagFailStale :many
UPDATE flags
SET status = 'error', result_message = @message, updated_at = @now::timestamptz
WHERE status = 'submitting' AND updated_at < @before::timestamptz
RETURNING *;

-- Claims the verdicts due for an agent's check-in (oldest change first).
-- name: FlagClaimReports :many
UPDATE flags SET report_due = false
WHERE proposed_by_agent_id = @agent_id AND report_due
RETURNING id, updated_at;

-- A correct or already_solved provider verdict solves the challenge
-- officially, like a solve found by synchronisation. No row: it already was.
-- name: FlagSolveOfficially :one
UPDATE challenges
SET official_status = 'solved', official_solved_at = @now::timestamptz, updated_at = @now::timestamptz
WHERE id = @id AND official_status <> 'solved'
RETURNING id;

-- A correct manual verdict solves the challenge internally. No row: it
-- already was.
-- name: FlagSolveInternally :one
UPDATE challenges
SET status = 'solved', solved_at = @now::timestamptz, solved_by_user_id = @user_id, updated_at = @now::timestamptz
WHERE id = @id AND status <> 'solved'
RETURNING id;
