-- Owned by internal/integration. Query names are prefixed with "Integration".
-- encrypted_credentials is AES-256-GCM sealed (secret.Box, associated data =
-- competition ID) and must never leave the backend.

-- name: IntegrationGetByCompetition :one
SELECT * FROM competition_integrations WHERE competition_id = @competition_id;

-- name: IntegrationCreate :one
INSERT INTO competition_integrations (id, competition_id, base_url, auth_mode, encrypted_credentials, settings)
VALUES (@id, @competition_id, @base_url, @auth_mode, @encrypted_credentials, @settings)
RETURNING *;

-- name: IntegrationUpdate :one
UPDATE competition_integrations SET
    base_url = @base_url,
    auth_mode = @auth_mode,
    encrypted_credentials = @encrypted_credentials,
    settings = @settings,
    updated_at = @updated_at
WHERE competition_id = @competition_id
RETURNING *;

-- Changing the integration schedules a synchronisation right away.
-- name: IntegrationScheduleSync :exec
UPDATE competitions SET next_sync_at = @next_sync_at, updated_at = @next_sync_at
WHERE id = @id AND sync_enabled AND archived_at IS NULL;
