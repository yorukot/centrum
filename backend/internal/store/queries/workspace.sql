-- Owned by internal/workspace (and httpapi.Authorizer). Query names are
-- prefixed with "Workspace". A challenge's workspace is
-- COALESCE(merged_into_id, id): its primary. The lock rules are in
-- (docs/src/content/docs/database/queries.md, "Transactions").

-- name: WorkspaceGet :one
SELECT * FROM challenges WHERE id = @id;

-- The workspace primary of a challenge (itself when it is not merged).
-- name: WorkspaceResolve :one
SELECT COALESCE(merged_into_id, id)::uuid AS workspace_id FROM challenges WHERE id = @id;

-- Read lock on a workspace primary (inbox polls, acknowledgements): excludes
-- merges and unmerges (FOR UPDATE) but not publishers (FOR NO KEY UPDATE).
-- name: WorkspaceLockRead :one
SELECT * FROM challenges WHERE id = @id FOR KEY SHARE;

-- Write lock on a workspace primary: serialises the collaboration writes of a
-- workspace (seq allocation, participations, activity bumps) and excludes
-- merges and unmerges.
-- name: WorkspaceLockWrite :one
SELECT * FROM challenges WHERE id = @id FOR NO KEY UPDATE;

-- Exclusive lock on a primary taken by merges and unmerges.
-- name: WorkspaceLockExclusive :one
SELECT * FROM challenges WHERE id = @id FOR UPDATE;

-- The challenges merged into a primary, by ID.
-- name: WorkspaceMergedIDs :many
SELECT id FROM challenges WHERE merged_into_id = @primary_id::uuid ORDER BY id;

-- Short file numbers (F1, F2, ...; see migration 00401). The attachments of a
-- workspace's members whose number does not belong to the workspace (new,
-- or moved by a merge or unmerge), in listing order.
-- name: WorkspaceUnnumberedFiles :many
SELECT a.id FROM attachments a
WHERE a.challenge_id IN (SELECT w.id FROM challenges w
                         WHERE w.id = @workspace_id::uuid OR w.merged_into_id = @workspace_id::uuid)
  AND (a.file_number IS NULL OR a.file_workspace_id <> @workspace_id::uuid)
ORDER BY (a.kind = 'artifact'), a.created_at, a.id;

-- Reserves n numbers on the (locked) workspace primary; returns the last one.
-- name: WorkspaceReserveFileNumbers :one
UPDATE challenges SET file_seq = file_seq + @n::bigint WHERE id = @workspace_id::uuid RETURNING file_seq;

-- Numbers ids (in this order) from first_number on.
-- name: WorkspaceSetFileNumbers :exec
UPDATE attachments a SET file_workspace_id = @workspace_id::uuid,
    file_number = x.ord + sqlc.arg(first_number)::bigint - 1
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS x(id, ord)
WHERE a.id = x.id;
