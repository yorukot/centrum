-- Owned by internal/integration (tunnels and the server's use of them), with
-- the supervisor's reads in internal/supervisor and internal/agentapi. Query
-- names are prefixed with "Tunnel". encrypted_config is sealed (secret.Box,
-- associated data = the tunnel's ID) and holds the config's secrets; see
-- (docs/src/content/docs/server/tunnels.md).

-- A competition's tunnels, by name, with their supervisor and its owner.
-- name: TunnelListForCompetition :many
SELECT sqlc.embed(t),
       a.name AS supervisor_name,
       a.owner_user_id AS supervisor_owner_id,
       so.display_name AS supervisor_owner_name,
       cu.display_name AS created_by_name
FROM tunnels t
LEFT JOIN agents a ON a.id = t.supervisor_id
LEFT JOIN users so ON so.id = a.owner_user_id
LEFT JOIN users cu ON cu.id = t.created_by_user_id
WHERE t.competition_id = @competition_id
ORDER BY lower(t.name), t.id;

-- One tunnel, with its supervisor and its owner.
-- name: TunnelGetFull :one
SELECT sqlc.embed(t),
       a.name AS supervisor_name,
       a.owner_user_id AS supervisor_owner_id,
       so.display_name AS supervisor_owner_name,
       cu.display_name AS created_by_name
FROM tunnels t
LEFT JOIN agents a ON a.id = t.supervisor_id
LEFT JOIN users so ON so.id = a.owner_user_id
LEFT JOIN users cu ON cu.id = t.created_by_user_id
WHERE t.id = @id;

-- name: TunnelGet :one
SELECT * FROM tunnels WHERE id = @id;

-- name: TunnelLock :one
SELECT * FROM tunnels WHERE id = @id FOR UPDATE;

-- name: TunnelCreate :one
INSERT INTO tunnels (id, team_id, competition_id, name, kind, encrypted_config, summary, notes,
                     for_server, supervisor_id, created_by_user_id)
VALUES (@id, @team_id, @competition_id, @name, @kind, @encrypted_config, @summary, @notes,
        @for_server, sqlc.narg(supervisor_id)::uuid, sqlc.narg(created_by_user_id)::uuid)
RETURNING *;

-- name: TunnelUpdate :one
UPDATE tunnels SET
    name = @name,
    encrypted_config = @encrypted_config,
    summary = @summary,
    notes = @notes,
    for_server = @for_server,
    supervisor_id = sqlc.narg(supervisor_id)::uuid,
    updated_at = @updated_at
WHERE id = @id
RETURNING *;

-- name: TunnelDelete :exec
DELETE FROM tunnels WHERE id = @id;

-- The tunnel the server reaches the competition's CTFd through.
-- name: TunnelForServer :one
SELECT * FROM tunnels WHERE competition_id = @competition_id AND for_server;

-- Whether the competition's hosts are behind a tunnel (GET /me/challenge).
-- name: TunnelExists :one
SELECT EXISTS (SELECT 1 FROM tunnels WHERE competition_id = @competition_id);

-- The tunnels assigned to a supervisor, by competition, then name; an
-- archived competition's are left out, so its supervisor takes them down.
-- name: TunnelListForSupervisor :many
SELECT sqlc.embed(t), co.name AS competition_name
FROM tunnels t
JOIN competitions co ON co.id = t.competition_id
WHERE t.supervisor_id = @supervisor_id::uuid AND co.archived_at IS NULL
ORDER BY co.name, t.competition_id, lower(t.name), t.id;

-- One tunnel assigned to a supervisor (GET /me/fleet/tunnels/{tunnelId}).
-- name: TunnelGetForSupervisor :one
SELECT sqlc.embed(t), co.name AS competition_name
FROM tunnels t
JOIN competitions co ON co.id = t.competition_id
WHERE t.id = @id AND t.supervisor_id = @supervisor_id::uuid AND co.archived_at IS NULL;
