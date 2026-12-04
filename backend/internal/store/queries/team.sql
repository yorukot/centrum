-- Owned by internal/team. Query names are prefixed with "Team".

-- name: TeamCreate :one
INSERT INTO teams (id, name, created_by_user_id)
VALUES (@id, @name, @created_by_user_id)
RETURNING *;

-- name: TeamUpdateName :exec
UPDATE teams SET name = @name, updated_at = now() WHERE id = @id;

-- name: TeamGetForUser :one
SELECT t.id, t.name, t.created_at, t.updated_at, m.role,
       (SELECT count(*) FROM team_members c WHERE c.team_id = t.id) AS member_count
FROM teams t
JOIN team_members m ON m.team_id = t.id AND m.user_id = @user_id
WHERE t.id = @team_id;

-- name: TeamAddMember :exec
INSERT INTO team_members (team_id, user_id, role) VALUES (@team_id, @user_id, @role);

-- name: TeamGetMemberRole :one
SELECT role FROM team_members WHERE team_id = @team_id AND user_id = @user_id;

-- name: TeamGetMember :one
SELECT u.id, u.email, u.display_name, u.created_at, m.role, m.joined_at
FROM team_members m
JOIN users u ON u.id = m.user_id
WHERE m.team_id = @team_id AND m.user_id = @user_id;

-- name: TeamListMembers :many
SELECT u.id, u.email, u.display_name, u.created_at, m.role, m.joined_at
FROM team_members m
JOIN users u ON u.id = m.user_id
WHERE m.team_id = @team_id
ORDER BY CASE m.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, lower(u.display_name), u.id;

-- Locks the team's membership rows so owner-count checks are race free.
-- name: TeamLockMembers :many
SELECT user_id, role FROM team_members WHERE team_id = @team_id ORDER BY user_id FOR UPDATE;

-- name: TeamUpdateMemberRole :exec
UPDATE team_members SET role = @role, updated_at = now() WHERE team_id = @team_id AND user_id = @user_id;

-- name: TeamDeleteMember :exec
DELETE FROM team_members WHERE team_id = @team_id AND user_id = @user_id;

-- Archiving clears the agent's assignment (agents_archived_unassigned_check).
-- name: TeamArchiveMemberAgents :exec
UPDATE agents SET archived_at = now(), updated_at = now(),
    assigned_challenge_id = NULL, assigned_at = NULL, assigned_by_user_id = NULL
WHERE team_id = @team_id AND owner_user_id = @user_id AND archived_at IS NULL;

-- name: TeamRevokeMemberAgentTokens :exec
UPDATE agent_tokens SET revoked_at = now(), encrypted_secret = NULL
WHERE revoked_at IS NULL
  AND agent_id IN (SELECT a.id FROM agents a WHERE a.team_id = @team_id AND a.owner_user_id = @user_id);

-- name: TeamLeaveMemberParticipations :exec
UPDATE challenge_participants p SET left_at = now(), updated_at = now()
FROM challenges c
JOIN competitions co ON co.id = c.competition_id
WHERE p.challenge_id = c.id
  AND co.team_id = @team_id
  AND p.left_at IS NULL
  AND (p.user_id = @user_id
       OR p.agent_id IN (SELECT a.id FROM agents a WHERE a.team_id = @team_id AND a.owner_user_id = @user_id));

-- name: TeamCreateInvite :one
INSERT INTO team_invites (id, code, team_id, role, created_by_user_id, expires_at)
VALUES (@id, @code, @team_id, @role, @created_by_user_id, @expires_at)
RETURNING *;

-- name: TeamListPendingInvites :many
SELECT i.*, u.display_name AS created_by_display_name
FROM team_invites i
LEFT JOIN users u ON u.id = i.created_by_user_id
WHERE i.team_id = @team_id AND i.used_at IS NULL AND i.expires_at > now()
ORDER BY i.created_at DESC, i.id DESC;

-- name: TeamDeleteInvite :execrows
DELETE FROM team_invites WHERE id = @id AND team_id = @team_id;

-- name: TeamGetInviteByCode :one
SELECT i.*, t.name AS team_name
FROM team_invites i
JOIN teams t ON t.id = i.team_id
WHERE i.code = @code;

-- name: TeamLockInviteByCode :one
SELECT * FROM team_invites WHERE code = @code FOR UPDATE;

-- name: TeamMarkInviteUsed :exec
UPDATE team_invites SET used_at = now(), used_by_user_id = @user_id WHERE id = @id;
