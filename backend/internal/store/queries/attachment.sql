-- Owned by internal/attachment. Query names are prefixed with "Attachment".

-- Attachments of every member of a workspace (workspace_id is the primary);
-- each keeps its own challenge_id.
-- name: AttachmentListForChallenge :many
SELECT sqlc.embed(a),
       u.display_name AS uploader_user_name,
       ag.name AS uploader_agent_name,
       ag.owner_user_id AS uploader_agent_owner_id,
       ou.display_name AS uploader_agent_owner_name
FROM attachments a
LEFT JOIN users u ON u.id = a.uploaded_by_user_id
LEFT JOIN agents ag ON ag.id = a.uploaded_by_agent_id
LEFT JOIN users ou ON ou.id = ag.owner_user_id
WHERE a.challenge_id IN (SELECT w.id FROM challenges w
                         WHERE w.id = @workspace_id::uuid OR w.merged_into_id = @workspace_id::uuid)
  AND (sqlc.narg(kind)::text IS NULL OR a.kind = sqlc.narg(kind)::text)
  AND (@include_removed::boolean OR a.removed_at IS NULL)
ORDER BY (a.kind = 'artifact'), a.created_at, a.id;

-- name: AttachmentGet :one
SELECT sqlc.embed(a),
       u.display_name AS uploader_user_name,
       ag.name AS uploader_agent_name,
       ag.owner_user_id AS uploader_agent_owner_id,
       ou.display_name AS uploader_agent_owner_name
FROM attachments a
LEFT JOIN users u ON u.id = a.uploaded_by_user_id
LEFT JOIN agents ag ON ag.id = a.uploaded_by_agent_id
LEFT JOIN users ou ON ou.id = ag.owner_user_id
WHERE a.id = @id;

-- name: AttachmentInsertArtifact :one
INSERT INTO attachments (id, challenge_id, kind, name, description, size, content_type, sha256,
                         storage_path, uploaded_by_kind, uploaded_by_user_id, uploaded_by_agent_id,
                         message_id, idempotency_key, created_at, updated_at)
VALUES (@id, @challenge_id, 'artifact', @name, @description, @size, @content_type, @sha256,
        @storage_path, @uploaded_by_kind, @uploaded_by_user_id, @uploaded_by_agent_id,
        @message_id, sqlc.narg(idempotency_key), @created_at, @created_at)
RETURNING *;

-- Records a provider file downloaded into the cache.
-- name: AttachmentSetCached :exec
UPDATE attachments SET size = @size, content_type = @content_type, sha256 = @sha256,
    storage_path = @storage_path, updated_at = @updated_at
WHERE id = @id;

-- name: AttachmentSetProviderURL :exec
UPDATE attachments SET provider_url = @provider_url WHERE id = @id;

-- name: AttachmentMessageInChallenge :one
SELECT EXISTS (SELECT 1 FROM messages WHERE id = @message_id AND challenge_id = @challenge_id);

-- An attachment of a workspace by its short file number.
-- name: AttachmentGetByNumber :one
SELECT sqlc.embed(a),
       u.display_name AS uploader_user_name,
       ag.name AS uploader_agent_name,
       ag.owner_user_id AS uploader_agent_owner_id,
       ou.display_name AS uploader_agent_owner_name
FROM attachments a
LEFT JOIN users u ON u.id = a.uploaded_by_user_id
LEFT JOIN agents ag ON ag.id = a.uploaded_by_agent_id
LEFT JOIN users ou ON ou.id = ag.owner_user_id
WHERE a.file_workspace_id = @workspace_id::uuid AND a.file_number = @file_number::bigint
  AND a.challenge_id IN (SELECT w.id FROM challenges w
                         WHERE w.id = @workspace_id::uuid OR w.merged_into_id = @workspace_id::uuid);

-- The agent's upload with this Idempotency-Key (POST /me/files replay).
-- name: AttachmentFindByIdempotencyKey :one
SELECT id FROM attachments
WHERE uploaded_by_agent_id = @agent_id AND idempotency_key = @idempotency_key;
