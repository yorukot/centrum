-- Owned by internal/agentapi (the agent layer, /me/...). Query names are
-- prefixed with "Agentapi". workspace_id is always a workspace primary.

-- Agents of the team with one of the (lower-cased) names, and whether they
-- have a participation record (any state) in the workspace.
-- name: AgentapiAgentsByName :many
SELECT a.id, a.name, a.archived_at,
       EXISTS (SELECT 1 FROM challenge_participants p
               WHERE p.challenge_id = @workspace_id::uuid AND p.agent_id = a.id) AS participated
FROM agents a
WHERE a.team_id = @team_id AND lower(a.name) = ANY(@names::text[])
ORDER BY (a.archived_at IS NULL) DESC, a.created_at DESC;

-- The names agents can address in the workspace: non-archived agents with a
-- participation record.
-- name: AgentapiRecipientNames :many
SELECT a.name
FROM challenge_participants p
JOIN agents a ON a.id = p.agent_id
WHERE p.challenge_id = @workspace_id AND a.archived_at IS NULL
ORDER BY lower(a.name), a.name;

-- Messages of the workspace by seq, with what the inbox rules need.
-- name: AgentapiMessagesBySeq :many
SELECT m.id, m.seq, m.sender_agent_id, m.recipient_type,
       EXISTS (SELECT 1 FROM message_recipients mr
               WHERE mr.message_id = m.id AND mr.agent_id = @agent_id::uuid) AS is_recipient
FROM messages m
WHERE m.challenge_id = @workspace_id AND m.seq = ANY(@seqs::bigint[])
ORDER BY m.seq;

-- Challenges merged into the workspace primary.
-- name: AgentapiWorkspaceMembers :many
SELECT id, name FROM challenges WHERE merged_into_id = @workspace_id::uuid ORDER BY lower(name), id;

-- Records a check-in (the challenge and the snapshot reported next time).
-- name: AgentapiSaveCheckin :exec
UPDATE agents SET checkin_challenge_id = sqlc.narg(challenge_id)::uuid, checkin_at = @now::timestamptz,
    checkin_state = sqlc.narg(state)::jsonb
WHERE id = @id;

-- Number of inbox messages (excluding the agent's own) with seq <= before.
-- name: AgentapiCountInbox :one
SELECT count(*)::bigint FROM messages m
WHERE m.challenge_id = @workspace_id AND m.seq <= @before::bigint
  AND (m.sender_agent_id IS NULL OR m.sender_agent_id <> @agent_id::uuid)
  AND (m.recipient_type = 'all'
       OR EXISTS (SELECT 1 FROM message_recipients mr WHERE mr.message_id = m.id AND mr.agent_id = @agent_id::uuid));
