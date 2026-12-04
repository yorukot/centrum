-- Owned by internal/competition. Query names are prefixed with "Competition".

-- name: CompetitionCreate :one
INSERT INTO competitions (id, team_id, name, description, provider_kind, starts_at, ends_at,
                          sync_enabled, sync_interval_seconds, next_sync_at, created_by_user_id)
VALUES (@id, @team_id, @name, @description, @provider_kind, @starts_at, @ends_at,
        @sync_enabled, @sync_interval_seconds, @next_sync_at, @created_by_user_id)
RETURNING *;

-- Competition rows with the creator, the integration (without credentials) and
-- the challenge counters used by the Competition wire type.
-- name: CompetitionListForTeam :many
SELECT sqlc.embed(c),
       u.display_name AS created_by_name,
       ci.base_url AS integration_base_url,
       ci.auth_mode AS integration_auth_mode,
       (ci.encrypted_credentials IS NOT NULL)::boolean AS integration_has_credentials,
       ci.settings AS integration_settings,
       ci.updated_at AS integration_updated_at,
       (SELECT count(*) FROM challenges ch
         WHERE ch.competition_id = c.id AND ch.provider_presence = 'present')::bigint AS challenge_count,
       (SELECT count(*) FROM challenges ch
         WHERE ch.competition_id = c.id AND ch.provider_presence = 'present' AND ch.official_status = 'solved')::bigint AS official_solved_count,
       (SELECT count(*) FROM challenges ch
         WHERE ch.competition_id = c.id AND ch.provider_presence = 'present' AND ch.status = 'solved')::bigint AS internal_solved_count
FROM competitions c
LEFT JOIN users u ON u.id = c.created_by_user_id
LEFT JOIN competition_integrations ci ON ci.competition_id = c.id
WHERE c.team_id = @team_id
  AND (@include_archived::boolean OR c.archived_at IS NULL)
ORDER BY c.created_at DESC, c.id DESC;

-- name: CompetitionGetFull :one
SELECT sqlc.embed(c),
       u.display_name AS created_by_name,
       ci.base_url AS integration_base_url,
       ci.auth_mode AS integration_auth_mode,
       (ci.encrypted_credentials IS NOT NULL)::boolean AS integration_has_credentials,
       ci.settings AS integration_settings,
       ci.updated_at AS integration_updated_at,
       (SELECT count(*) FROM challenges ch
         WHERE ch.competition_id = c.id AND ch.provider_presence = 'present')::bigint AS challenge_count,
       (SELECT count(*) FROM challenges ch
         WHERE ch.competition_id = c.id AND ch.provider_presence = 'present' AND ch.official_status = 'solved')::bigint AS official_solved_count,
       (SELECT count(*) FROM challenges ch
         WHERE ch.competition_id = c.id AND ch.provider_presence = 'present' AND ch.status = 'solved')::bigint AS internal_solved_count
FROM competitions c
LEFT JOIN users u ON u.id = c.created_by_user_id
LEFT JOIN competition_integrations ci ON ci.competition_id = c.id
WHERE c.id = @id;

-- name: CompetitionGetForUpdate :one
SELECT * FROM competitions WHERE id = @id FOR UPDATE;

-- name: CompetitionUpdate :exec
UPDATE competitions SET
    name = @name,
    description = @description,
    starts_at = @starts_at,
    ends_at = @ends_at,
    sync_enabled = @sync_enabled,
    sync_interval_seconds = @sync_interval_seconds,
    next_sync_at = @next_sync_at,
    archived_at = @archived_at,
    updated_at = @updated_at
WHERE id = @id;

-- name: CompetitionSetProviderInfo :exec
UPDATE competitions SET
    score = sqlc.narg(score),
    rank = sqlc.narg(rank),
    provider_metadata = @provider_metadata::jsonb
WHERE id = @id;

-- Team-wide agent counters of a competition (present challenges only).
-- active_humans: humans with meaningful activity (a message or an upload) since
-- @human_active_after (now - CENTRUM_STALL_AFTER); humans report no status.
-- name: CompetitionAgentCounts :one
SELECT
    count(DISTINCT cp.agent_id) FILTER (
        WHERE cp.kind = 'agent' AND cp.left_at IS NULL AND cp.status = 'working'
          AND cp.last_seen_at >= @seen_after::timestamptz)::bigint AS active_agents,
    count(DISTINCT cp.agent_id) FILTER (
        WHERE cp.kind = 'agent' AND cp.last_seen_at >= @seen_after::timestamptz)::bigint AS recently_seen_agents,
    count(DISTINCT cp.user_id) FILTER (
        WHERE cp.kind = 'human' AND cp.last_activity_at >= @human_active_after::timestamptz)::bigint AS active_humans
FROM challenge_participants cp
JOIN challenges ch ON ch.id = cp.challenge_id
WHERE ch.competition_id = @competition_id AND ch.provider_presence = 'present';

-- Per-category progress (present challenges only).
-- name: CompetitionCategoryStats :many
SELECT ch.category AS name,
       count(*)::bigint AS challenge_count,
       (count(*) FILTER (WHERE ch.official_status = 'solved'))::bigint AS official_solved_count,
       (count(*) FILTER (WHERE ch.status = 'solved'))::bigint AS internal_solved_count,
       COALESCE(sum(ch.points), 0)::bigint AS points_total
FROM challenges ch
WHERE ch.competition_id = @competition_id AND ch.provider_presence = 'present'
GROUP BY ch.category
ORDER BY lower(ch.category), ch.category;

-- Distinct active agents (working, recently seen) per category.
-- name: CompetitionCategoryActiveAgents :many
SELECT ch.category AS name,
       count(DISTINCT cp.agent_id)::bigint AS active_agent_count
FROM challenge_participants cp
JOIN challenges ch ON ch.id = cp.challenge_id
WHERE ch.competition_id = @competition_id
  AND ch.provider_presence = 'present'
  AND cp.kind = 'agent' AND cp.left_at IS NULL AND cp.status = 'working'
  AND cp.last_seen_at >= @seen_after::timestamptz
GROUP BY ch.category;
