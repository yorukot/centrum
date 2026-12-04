-- Owned by internal/assignment. Query names are prefixed with "Assignment".
-- An agent's assignment is agents.assigned_challenge_id (+ assigned_at,
-- assigned_by_user_id); see (docs/src/content/docs/agents/overview.md,
-- "The assignment").

-- A challenge an agent may be assigned to, with its workspace primary and team.
-- name: AssignmentGetTarget :one
SELECT c.id, COALESCE(c.merged_into_id, c.id)::uuid AS workspace_id, c.competition_id, co.team_id
FROM challenges c
JOIN competitions co ON co.id = c.competition_id
WHERE c.id = @id;

-- Sets (challenge_id non-NULL) or clears the assignment.
-- name: AssignmentSet :exec
UPDATE agents SET
    assigned_challenge_id = sqlc.narg(challenge_id)::uuid,
    assigned_at           = sqlc.narg(assigned_at)::timestamptz,
    assigned_by_user_id   = sqlc.narg(assigned_by_user_id)::uuid,
    updated_at            = @now::timestamptz
WHERE id = @id;

-- The current assignment of an agent (no row when it has none).
-- name: AssignmentGetForAgent :one
SELECT a.assigned_challenge_id::uuid AS challenge_id, c.name AS challenge_name,
       c.competition_id, co.name AS competition_name,
       a.assigned_at::timestamptz AS assigned_at, a.assigned_by_user_id, u.display_name AS assigned_by_display_name
FROM agents a
JOIN challenges c ON c.id = a.assigned_challenge_id
JOIN competitions co ON co.id = c.competition_id
LEFT JOIN users u ON u.id = a.assigned_by_user_id
WHERE a.id = @agent_id;
