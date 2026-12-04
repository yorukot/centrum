-- Owned by internal/prompt (team prompt library). Query names are prefixed with "Prompt".
-- Archived (soft-deleted) prompts are invisible: every query filters them out.

-- name: PromptCreate :exec
INSERT INTO prompts (id, team_id, title, content, created_by_user_id, updated_by_user_id, created_at, updated_at)
VALUES (@id, @team_id, @title, @content, @user_id, @user_id, @now::timestamptz, @now::timestamptz);

-- name: PromptGet :one
SELECT sqlc.embed(p),
       cu.display_name AS created_by_name,
       uu.display_name AS updated_by_name
FROM prompts p
LEFT JOIN users cu ON cu.id = p.created_by_user_id
LEFT JOIN users uu ON uu.id = p.updated_by_user_id
WHERE p.id = @id AND p.archived_at IS NULL;

-- Locks a live prompt for an update or soft delete; returns its team.
-- name: PromptLock :one
SELECT team_id FROM prompts WHERE id = @id AND archived_at IS NULL FOR UPDATE;

-- name: PromptUpdate :exec
UPDATE prompts
SET title = COALESCE(sqlc.narg(title)::text, title),
    content = COALESCE(sqlc.narg(content)::text, content),
    updated_by_user_id = @user_id,
    updated_at = @now::timestamptz
WHERE id = @id AND archived_at IS NULL;

-- name: PromptArchive :exec
UPDATE prompts SET archived_at = @now::timestamptz WHERE id = @id AND archived_at IS NULL;

-- Default prompts are per user (user_default_prompts): each user picks at
-- most one prompt of a team's library; AGENTS.md of the agents they own ends
-- with it.

-- name: PromptSetUserDefault :exec
INSERT INTO user_default_prompts (user_id, team_id, prompt_id, updated_at)
VALUES (@user_id, @team_id, @prompt_id, @now::timestamptz)
ON CONFLICT (user_id, team_id) DO UPDATE SET prompt_id = EXCLUDED.prompt_id, updated_at = EXCLUDED.updated_at;

-- Clears the user's default if it is prompt_id.
-- name: PromptClearUserDefault :exec
DELETE FROM user_default_prompts WHERE user_id = @user_id AND prompt_id = @prompt_id;

-- Archiving a prompt removes it as anyone's default.
-- name: PromptClearDefaultsOf :exec
DELETE FROM user_default_prompts WHERE prompt_id = @prompt_id;

-- The user's default prompt ID in a team (no rows: none).
-- name: PromptUserDefaultID :one
SELECT prompt_id FROM user_default_prompts WHERE user_id = @user_id AND team_id = @team_id;

-- The user's default prompt in a team (appended to their agents' AGENTS.md).
-- name: PromptUserDefault :one
SELECT p.id, p.title, p.content
FROM user_default_prompts d
JOIN prompts p ON p.id = d.prompt_id
WHERE d.user_id = @user_id AND d.team_id = @team_id AND p.archived_at IS NULL;

-- Newest edit first. head is the first 1000 characters of content (enough for
-- the excerpt without reading up to 64 KiB per row).
-- name: PromptList :many
SELECT p.id, p.team_id, p.title, left(p.content, 1000)::text AS head,
       p.created_by_user_id, p.updated_by_user_id, p.created_at, p.updated_at,
       cu.display_name AS created_by_name,
       uu.display_name AS updated_by_name
FROM prompts p
LEFT JOIN users cu ON cu.id = p.created_by_user_id
LEFT JOIN users uu ON uu.id = p.updated_by_user_id
WHERE p.team_id = @team_id
  AND p.archived_at IS NULL
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (p.updated_at, p.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY p.updated_at DESC, p.id DESC
LIMIT @row_limit;
