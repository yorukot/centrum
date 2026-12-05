-- Owned by internal/agent. Query names are prefixed with "Agent".

-- kind is 'worker' or 'supervisor'; supervisor_id is set for a supervisor's
-- workers only (see (docs/src/content/docs/agents/supervisor.md)).
-- name: AgentCreate :one
INSERT INTO agents (id, team_id, owner_user_id, name, harness, model, description, kind, supervisor_id, created_at, updated_at)
VALUES (@id, @team_id, @owner_user_id, @name, @harness, @model, @description, @kind::text, sqlc.narg(supervisor_id)::uuid,
        @now::timestamptz, @now::timestamptz)
RETURNING *;

-- An agent with everything api.Agent needs (assigned_* describe the current
-- assignment; NULL when there is none; fleet_* are for supervisors).
-- name: AgentGetDetail :one
SELECT sqlc.embed(agents),
       u.display_name AS owner_display_name,
       t.name AS team_name,
       (SELECT count(*) FROM challenge_participants p
         WHERE p.agent_id = agents.id AND p.left_at IS NULL) AS current_participation_count,
       (SELECT count(*) FROM agent_tokens k
         WHERE k.agent_id = agents.id AND k.revoked_at IS NULL
           AND (k.expires_at IS NULL OR k.expires_at > now())) AS active_token_count,
       ac.name AS assigned_challenge_name,
       ac.competition_id AS assigned_competition_id,
       aco.name AS assigned_competition_name,
       abu.display_name AS assigned_by_display_name,
       (SELECT count(*) FROM agents w
         WHERE w.supervisor_id = agents.id AND w.archived_at IS NULL) AS fleet_worker_count,
       lr.created_at AS fleet_last_report_at
FROM agents
JOIN users u ON u.id = agents.owner_user_id
JOIN teams t ON t.id = agents.team_id
LEFT JOIN challenges ac ON ac.id = agents.assigned_challenge_id
LEFT JOIN competitions aco ON aco.id = ac.competition_id
LEFT JOIN users abu ON abu.id = agents.assigned_by_user_id
-- lr: a supervisor's latest report.
LEFT JOIN supervisor_messages lr ON lr.id = (
    SELECT m.id FROM supervisor_messages m
    WHERE m.supervisor_id = agents.id AND m.sender_user_id IS NULL
    ORDER BY m.seq DESC LIMIT 1)
WHERE agents.id = @id;

-- name: AgentList :many
SELECT sqlc.embed(agents),
       u.display_name AS owner_display_name,
       (SELECT count(*) FROM challenge_participants p
         WHERE p.agent_id = agents.id AND p.left_at IS NULL) AS current_participation_count,
       (SELECT count(*) FROM agent_tokens k
         WHERE k.agent_id = agents.id AND k.revoked_at IS NULL
           AND (k.expires_at IS NULL OR k.expires_at > now())) AS active_token_count,
       ac.name AS assigned_challenge_name,
       ac.competition_id AS assigned_competition_id,
       aco.name AS assigned_competition_name,
       abu.display_name AS assigned_by_display_name,
       (SELECT count(*) FROM agents w
         WHERE w.supervisor_id = agents.id AND w.archived_at IS NULL) AS fleet_worker_count,
       lr.created_at AS fleet_last_report_at
FROM agents
JOIN users u ON u.id = agents.owner_user_id
LEFT JOIN challenges ac ON ac.id = agents.assigned_challenge_id
LEFT JOIN competitions aco ON aco.id = ac.competition_id
LEFT JOIN users abu ON abu.id = agents.assigned_by_user_id
-- lr: a supervisor's latest report.
LEFT JOIN supervisor_messages lr ON lr.id = (
    SELECT m.id FROM supervisor_messages m
    WHERE m.supervisor_id = agents.id AND m.sender_user_id IS NULL
    ORDER BY m.seq DESC LIMIT 1)
WHERE agents.team_id = @team_id
  AND (sqlc.narg(owner_user_id)::uuid IS NULL OR agents.owner_user_id = sqlc.narg(owner_user_id)::uuid)
  AND (sqlc.narg(supervisor_id)::uuid IS NULL OR agents.supervisor_id = sqlc.narg(supervisor_id)::uuid)
  AND (@include_archived::boolean OR agents.archived_at IS NULL)
ORDER BY lower(agents.name), agents.created_at, agents.id;

-- name: AgentLock :one
SELECT * FROM agents WHERE id = @id FOR UPDATE;

-- Partial update; harness/model use explicit set flags because NULL clears them.
-- name: AgentUpdate :exec
UPDATE agents SET
    name        = COALESCE(sqlc.narg(name)::text, name),
    harness     = CASE WHEN @set_harness::boolean THEN sqlc.narg(harness)::text ELSE harness END,
    model       = CASE WHEN @set_model::boolean THEN sqlc.narg(model)::text ELSE model END,
    description = COALESCE(sqlc.narg(description)::text, description),
    updated_at  = @now::timestamptz
WHERE id = @id;

-- name: AgentSetArchived :exec
UPDATE agents SET archived_at = sqlc.narg(archived_at)::timestamptz, updated_at = @now::timestamptz WHERE id = @id;

-- name: AgentOwnerIsMember :one
SELECT EXISTS (
    SELECT 1 FROM agents a
    JOIN team_members m ON m.team_id = a.team_id AND m.user_id = a.owner_user_id
    WHERE a.id = @id
);

-- name: AgentRevokeAllTokens :exec
UPDATE agent_tokens SET revoked_at = @now::timestamptz, encrypted_secret = NULL
WHERE agent_id = @agent_id AND revoked_at IS NULL;

-- Marks the agent's current participations as left (archiving). Returns the
-- affected participation IDs so the caller can publish realtime events.
-- name: AgentLeaveAllParticipations :many
UPDATE challenge_participants SET left_at = @now::timestamptz, updated_at = @now::timestamptz
WHERE agent_id = @agent_id AND left_at IS NULL
RETURNING id;

-- encrypted_secret is the plaintext sealed with secret.Box (associated data
-- "agent-token:" || id), for GET agents-md; authentication uses token_hash.
-- name: AgentTokenCreate :one
INSERT INTO agent_tokens (id, agent_id, name, token_hash, token_prefix, created_by_user_id, created_at, expires_at, encrypted_secret)
VALUES (@id, @agent_id, @name, @token_hash, @token_prefix, @created_by_user_id, @now::timestamptz, sqlc.narg(expires_at)::timestamptz,
        sqlc.narg(encrypted_secret)::bytea)
RETURNING *;

-- The agent's newest active (not revoked, not expired) token with a stored
-- secret: the one GET agents-md includes.
-- name: AgentTokenActiveSecret :one
SELECT id, encrypted_secret::bytea AS encrypted_secret FROM agent_tokens
WHERE agent_id = @agent_id AND revoked_at IS NULL AND encrypted_secret IS NOT NULL
  AND (expires_at IS NULL OR expires_at > @now::timestamptz)
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: AgentTokenList :many
SELECT k.id, k.agent_id, k.name, k.token_prefix, k.created_by_user_id, k.created_at,
       k.expires_at, k.last_used_at, k.revoked_at,
       u.display_name AS created_by_display_name
FROM agent_tokens k
LEFT JOIN users u ON u.id = k.created_by_user_id
WHERE k.agent_id = @agent_id
ORDER BY k.created_at DESC, k.id DESC;

-- Idempotent: keeps the first revoked_at; deletes the stored secret. Zero
-- rows means the token does not belong to the agent.
-- name: AgentTokenRevoke :execrows
UPDATE agent_tokens SET revoked_at = COALESCE(revoked_at, @now::timestamptz), encrypted_secret = NULL
WHERE id = @id AND agent_id = @agent_id;
