-- Automatic progress state and agent assignments; see
-- (docs/src/content/docs/server/progress.md, "Meaningful progress") and
-- (docs/src/content/docs/agents/overview.md, "The assignment").
--
-- * The internal challenge status is reduced to unsolved | solved (the manual
--   in_progress status is gone; progress is computed from activity).
-- * challenges.last_progress_at is the latest meaningful activity of a
--   workspace (stored on its primary like the other last_* timestamps): any
--   message, an artifact upload, a participation join / status / objective
--   change, an assignment change. Polling and heartbeats never touch it. The
--   backfill takes the latest of those that already happened.
-- * agents.assigned_challenge_id: the challenge a human assigned the agent to
--   (at most one; a workspace primary at assignment time). Archived agents
--   have no assignment.

-- +goose Up
-- +goose StatementBegin
UPDATE challenges SET status = 'unsolved' WHERE status = 'in_progress';
ALTER TABLE challenges
    DROP CONSTRAINT challenges_status_check,
    ADD CONSTRAINT challenges_status_check CHECK (status IN ('unsolved', 'solved')),
    ADD COLUMN last_progress_at timestamptz;

UPDATE challenges c SET last_progress_at = GREATEST(
    (SELECT max(m.created_at) FROM messages m WHERE m.challenge_id = c.id),
    (SELECT max(a.created_at) FROM attachments a
       JOIN challenges ac ON ac.id = a.challenge_id
      WHERE a.kind = 'artifact' AND (ac.id = c.id OR ac.merged_into_id = c.id)),
    (SELECT max(x.created_at) FROM activities x
      WHERE x.challenge_id = c.id
        AND x.kind IN ('participation.joined', 'participation.status_changed', 'participation.objective_changed')));

ALTER TABLE agents
    ADD COLUMN assigned_challenge_id uuid REFERENCES challenges (id) ON DELETE SET NULL,
    ADD COLUMN assigned_at timestamptz,
    ADD COLUMN assigned_by_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    ADD CONSTRAINT agents_archived_unassigned_check CHECK (archived_at IS NULL OR assigned_challenge_id IS NULL);
CREATE INDEX agents_assigned_challenge_idx ON agents (assigned_challenge_id) WHERE assigned_challenge_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Challenges reopened as unsolved stay unsolved (in_progress cannot be restored).
DROP INDEX agents_assigned_challenge_idx;
ALTER TABLE agents
    DROP CONSTRAINT agents_archived_unassigned_check,
    DROP COLUMN assigned_by_user_id,
    DROP COLUMN assigned_at,
    DROP COLUMN assigned_challenge_id;
ALTER TABLE challenges
    DROP COLUMN last_progress_at,
    DROP CONSTRAINT challenges_status_check,
    ADD CONSTRAINT challenges_status_check CHECK (status IN ('unsolved', 'in_progress', 'solved'));
-- +goose StatementEnd
