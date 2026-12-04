-- Owned by internal/activity. Other domains must go through activity.Recorder
-- instead of calling these directly.

-- name: ActivityInsert :one
INSERT INTO activities (id, team_id, competition_id, challenge_id, actor_kind,
                        actor_user_id, actor_agent_id, kind, data, created_at)
VALUES (@id, @team_id, @competition_id, @challenge_id, @actor_kind,
        @actor_user_id, @actor_agent_id, @kind, @data, @created_at)
RETURNING *;

-- Collaboration timestamps are shared by a workspace and stored on its
-- primary: challenge_id may be any member, the primary is bumped.
-- last_progress_at only moves for meaningful progress (@progress).
-- name: ActivityBumpChallenge :exec
UPDATE challenges SET
    last_human_update_at   = CASE WHEN @human::boolean    THEN GREATEST(last_human_update_at, @at::timestamptz)   ELSE last_human_update_at END,
    last_agent_activity_at = CASE WHEN @agent::boolean    THEN GREATEST(last_agent_activity_at, @at::timestamptz) ELSE last_agent_activity_at END,
    last_finding_at        = CASE WHEN @finding::boolean  THEN GREATEST(last_finding_at, @at::timestamptz)        ELSE last_finding_at END,
    last_progress_at       = CASE WHEN @progress::boolean THEN GREATEST(last_progress_at, @at::timestamptz)       ELSE last_progress_at END
WHERE id = (SELECT COALESCE(w.merged_into_id, w.id) FROM challenges w WHERE w.id = @challenge_id);

-- Meaningful activity of one participant (exactly one of user_id/agent_id is
-- non-NULL) of the challenge's workspace (participations live on primaries).
-- name: ActivityBumpParticipant :exec
UPDATE challenge_participants SET
    last_activity_at = GREATEST(last_activity_at, @at::timestamptz),
    last_seen_at     = GREATEST(last_seen_at, @at::timestamptz)
WHERE challenge_id = (SELECT COALESCE(w.merged_into_id, w.id) FROM challenges w WHERE w.id = @challenge_id)
  AND (user_id = sqlc.narg(user_id)::uuid OR agent_id = sqlc.narg(agent_id)::uuid);

-- name: ActivityBumpAgentSeen :exec
UPDATE agents SET last_seen_at = GREATEST(last_seen_at, @at::timestamptz) WHERE id = @agent_id;

-- Presence only (not meaningful activity), on the workspace's participation.
-- name: ActivityObserveParticipant :exec
UPDATE challenge_participants SET last_seen_at = @at::timestamptz
WHERE challenge_id = (SELECT COALESCE(w.merged_into_id, w.id) FROM challenges w WHERE w.id = @challenge_id)
  AND (user_id = sqlc.narg(user_id)::uuid OR agent_id = sqlc.narg(agent_id)::uuid)
  AND (last_seen_at IS NULL OR last_seen_at < @at::timestamptz);

-- Activities of every member of a workspace (workspace_id is the primary);
-- each row keeps its own challenge_id.
-- name: ActivityListForChallenge :many
SELECT sqlc.embed(activities),
       u.display_name AS actor_user_name,
       ag.name AS actor_agent_name,
       ag.owner_user_id AS actor_agent_owner_id,
       ou.display_name AS actor_agent_owner_name
FROM activities
LEFT JOIN users u ON u.id = activities.actor_user_id
LEFT JOIN agents ag ON ag.id = activities.actor_agent_id
LEFT JOIN users ou ON ou.id = ag.owner_user_id
WHERE activities.challenge_id IN (SELECT w.id FROM challenges w
                                  WHERE w.id = @workspace_id::uuid OR w.merged_into_id = @workspace_id::uuid)
  AND (sqlc.narg(before_id)::uuid IS NULL OR activities.id < sqlc.narg(before_id)::uuid)
ORDER BY activities.id DESC
LIMIT @row_limit;
