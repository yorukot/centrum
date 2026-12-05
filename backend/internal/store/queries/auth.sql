-- Owned by internal/auth. Query names are prefixed with "Auth".

-- name: AuthCreateUser :one
INSERT INTO users (id, email, display_name, password_hash)
VALUES (@id, @email, @display_name, @password_hash)
RETURNING *;

-- name: AuthGetUserByEmail :one
SELECT * FROM users WHERE email = @email;

-- name: AuthGetUser :one
SELECT * FROM users WHERE id = @id;

-- name: AuthCreateSession :exec
INSERT INTO sessions (id, user_id, token_hash, user_agent, ip, expires_at)
VALUES (@id, @user_id, @token_hash, @user_agent, @ip, @expires_at);

-- name: AuthGetSession :one
SELECT s.id AS session_id, s.user_id, s.expires_at, s.last_seen_at, u.email, u.display_name
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = @token_hash AND s.expires_at > @now::timestamptz;

-- name: AuthTouchSession :exec
UPDATE sessions SET last_seen_at = @now::timestamptz, expires_at = @expires_at WHERE id = @id;

-- name: AuthDeleteSessionByTokenHash :exec
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: AuthDeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= @now::timestamptz;

-- Oldest team first: the first row is the user's workspace (an installation
-- has one team; if there are more, the oldest is the workspace).
-- name: AuthListMemberships :many
SELECT tm.team_id, tm.role, t.name AS team_name
FROM team_members tm
JOIN teams t ON t.id = tm.team_id
WHERE tm.user_id = @user_id
ORDER BY t.created_at, t.id;

-- A long-lived request (SSE) re-checks that its session still exists.
-- name: AuthSessionActive :one
SELECT EXISTS (SELECT 1 FROM sessions WHERE id = @id AND expires_at > now());

-- Serialises registrations around the workspace bootstrap (transaction-scoped).
-- name: AuthLockWorkspaceBootstrap :exec
SELECT pg_advisory_xact_lock(4172930125);

-- name: AuthWorkspaceExists :one
SELECT EXISTS (SELECT 1 FROM teams);

-- The workspace: the oldest team.
-- name: AuthGetWorkspace :one
SELECT id, name FROM teams ORDER BY created_at, id LIMIT 1;

-- Resolves a bearer token. The owner must still be a member of the agent's team.
-- name: AuthGetAgentToken :one
SELECT k.id AS token_id, k.agent_id, k.expires_at, k.revoked_at, k.last_used_at,
       a.team_id, a.owner_user_id, a.name AS agent_name, a.kind AS agent_kind, a.archived_at,
       a.last_seen_at AS agent_last_seen_at
FROM agent_tokens k
JOIN agents a ON a.id = k.agent_id
JOIN team_members m ON m.team_id = a.team_id AND m.user_id = a.owner_user_id
WHERE k.token_hash = @token_hash;

-- name: AuthTouchAgentToken :exec
UPDATE agent_tokens SET last_used_at = @at::timestamptz WHERE id = @id;

-- name: AuthTouchAgent :exec
UPDATE agents SET last_seen_at = GREATEST(last_seen_at, @at::timestamptz) WHERE id = @id;

-- name: AuthGetAgentForMe :one
SELECT sqlc.embed(agents),
       u.display_name AS owner_display_name,
       t.name AS team_name,
       (SELECT count(*) FROM challenge_participants p
         WHERE p.agent_id = agents.id AND p.left_at IS NULL) AS current_participation_count,
       (SELECT count(*) FROM agent_tokens k
         WHERE k.agent_id = agents.id AND k.revoked_at IS NULL
           AND (k.expires_at IS NULL OR k.expires_at > now())) AS active_token_count,
       (SELECT count(*) FROM agents w
         WHERE w.supervisor_id = agents.id AND w.archived_at IS NULL) AS fleet_worker_count,
       lr.created_at AS fleet_last_report_at
FROM agents
JOIN users u ON u.id = agents.owner_user_id
JOIN teams t ON t.id = agents.team_id
-- lr: a supervisor's latest report.
LEFT JOIN supervisor_messages lr ON lr.id = (
    SELECT m.id FROM supervisor_messages m
    WHERE m.supervisor_id = agents.id AND m.sender_user_id IS NULL
    ORDER BY m.seq DESC LIMIT 1)
WHERE agents.id = @id;
