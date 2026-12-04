-- Owned by internal/competition/sync (package compsync). Query names are
-- prefixed with "Sync". Synchronisation writes only provider-owned challenge
-- columns; collaboration columns (status, solved_*, last_*_at, message_seq)
-- are never written here.

-- name: SyncInsertRun :one
INSERT INTO competition_sync_runs (id, competition_id, trigger, status, triggered_by_user_id, started_at)
VALUES (@id, @competition_id, @trigger, 'running', @triggered_by_user_id, @started_at)
RETURNING *;

-- name: SyncFinishRun :one
UPDATE competition_sync_runs SET status = @status, finished_at = @finished_at, error = sqlc.narg(error), stats = @stats
WHERE id = @id
RETURNING *;

-- Runs left "running" by a process that died (the caller holds the advisory lock).
-- name: SyncFailInterruptedRuns :exec
UPDATE competition_sync_runs SET status = 'failed', finished_at = @finished_at,
    error = 'Interrupted: the server stopped during the synchronisation.'
WHERE competition_id = @competition_id AND status = 'running';

-- name: SyncCompetitionsWithRunningRuns :many
SELECT DISTINCT competition_id FROM competition_sync_runs WHERE status = 'running';

-- name: SyncListRuns :many
SELECT sqlc.embed(r), u.display_name AS triggered_by_name
FROM competition_sync_runs r
LEFT JOIN users u ON u.id = r.triggered_by_user_id
WHERE r.competition_id = @competition_id
ORDER BY r.started_at DESC, r.id DESC
LIMIT @row_limit;

-- name: SyncGetRunningRun :one
SELECT sqlc.embed(r), u.display_name AS triggered_by_name
FROM competition_sync_runs r
LEFT JOIN users u ON u.id = r.triggered_by_user_id
WHERE r.competition_id = @competition_id AND r.status = 'running'
ORDER BY r.started_at DESC
LIMIT 1;

-- Consecutive failed runs since the last success (backoff), capped by the limit.
-- name: SyncRecentStatuses :many
SELECT status FROM competition_sync_runs
WHERE competition_id = @competition_id AND status <> 'running'
ORDER BY started_at DESC
LIMIT @row_limit;

-- name: SyncMarkStarted :exec
UPDATE competitions SET last_sync_started_at = @started_at, last_sync_status = 'running'
WHERE id = @id;

-- name: SyncMarkFinished :exec
UPDATE competitions SET
    last_sync_finished_at = @finished_at::timestamptz,
    last_sync_status = @status::text,
    last_sync_error = sqlc.narg(error),
    last_successful_sync_at = CASE WHEN @status::text = 'succeeded' THEN @finished_at::timestamptz ELSE last_successful_sync_at END,
    next_sync_at = CASE WHEN sync_enabled AND archived_at IS NULL THEN sqlc.narg(next_sync_at)::timestamptz ELSE NULL END
WHERE id = @id;

-- Competitions whose scheduled synchronisation is due.
-- name: SyncDueCompetitions :many
SELECT id FROM competitions
WHERE sync_enabled AND archived_at IS NULL AND provider_kind <> 'manual'
  AND (next_sync_at IS NULL OR next_sync_at <= @now::timestamptz)
ORDER BY next_sync_at NULLS FIRST
LIMIT @row_limit;

-- Locks the competition's provider challenges in ID order at the start of an
-- apply transaction. Every transaction that locks several challenge rows
-- (merges, updates of merged challenges) does so in ID order, so the apply
-- (which writes every provider challenge) cannot deadlock with them.
-- name: SyncLockProviderChallenges :exec
SELECT id FROM challenges
WHERE competition_id = @competition_id AND external_id IS NOT NULL
ORDER BY id
FOR NO KEY UPDATE;

-- Existing provider challenges (local challenges have external_id NULL).
-- name: SyncListProviderChallenges :many
SELECT id, external_id, name, description, category, points, tags, connection_info,
       official_status, official_solved_at, provider_presence
FROM challenges
WHERE competition_id = @competition_id AND external_id IS NOT NULL;

-- Upsert by (competition_id, external_id), writing provider-owned columns only.
-- name: SyncUpsertChallenge :one
INSERT INTO challenges (id, competition_id, external_id, name, description, category, points, tags,
                        connection_info, official_status, official_solved_at, provider_presence,
                        provider_metadata, provider_synced_at, created_at, updated_at)
VALUES (@id, @competition_id, @external_id, @name, @description, @category, @points, @tags,
        @connection_info, @official_status, @official_solved_at, 'present',
        @provider_metadata, @synced_at::timestamptz, @synced_at::timestamptz, @synced_at::timestamptz)
ON CONFLICT (competition_id, external_id) DO UPDATE SET
    name               = EXCLUDED.name,
    description        = EXCLUDED.description,
    category           = EXCLUDED.category,
    points             = EXCLUDED.points,
    tags               = EXCLUDED.tags,
    connection_info    = EXCLUDED.connection_info,
    official_status    = EXCLUDED.official_status,
    official_solved_at = EXCLUDED.official_solved_at,
    provider_presence  = 'present',
    provider_metadata  = EXCLUDED.provider_metadata,
    provider_synced_at = EXCLUDED.provider_synced_at,
    updated_at         = CASE WHEN @changed::boolean THEN EXCLUDED.updated_at ELSE challenges.updated_at END
RETURNING id, (xmax = 0)::boolean AS inserted;

-- name: SyncMarkMissing :exec
UPDATE challenges SET provider_presence = 'missing', updated_at = @at
WHERE id = ANY(@ids::uuid[]) AND provider_presence = 'present';

-- Provider attachments of a competition's challenges (removed ones included).
-- name: SyncListProviderAttachments :many
SELECT a.id, a.challenge_id, a.external_id, a.name, a.removed_at
FROM attachments a
JOIN challenges ch ON ch.id = a.challenge_id
WHERE ch.competition_id = @competition_id AND a.kind = 'provider';

-- name: SyncUpsertProviderAttachment :one
INSERT INTO attachments (id, challenge_id, kind, name, size, sha256, external_id, provider_url,
                         provider_metadata, uploaded_by_kind, created_at, updated_at)
VALUES (@id, @challenge_id, 'provider', @name, sqlc.narg(size), sqlc.narg(sha256), @external_id, @provider_url,
        @provider_metadata, 'system', @at, @at)
ON CONFLICT (challenge_id, external_id) WHERE kind = 'provider' DO UPDATE SET
    name         = EXCLUDED.name,
    provider_url = EXCLUDED.provider_url,
    size         = COALESCE(EXCLUDED.size, attachments.size),
    sha256       = COALESCE(EXCLUDED.sha256, attachments.sha256),
    removed_at   = NULL,
    updated_at   = CASE WHEN attachments.removed_at IS NOT NULL OR attachments.name <> EXCLUDED.name
                        THEN EXCLUDED.updated_at ELSE attachments.updated_at END
RETURNING *, (xmax = 0)::boolean AS inserted;

-- name: SyncRemoveProviderAttachments :exec
UPDATE attachments SET removed_at = @at::timestamptz, updated_at = @at::timestamptz
WHERE id = ANY(@ids::uuid[]) AND kind = 'provider' AND removed_at IS NULL;
