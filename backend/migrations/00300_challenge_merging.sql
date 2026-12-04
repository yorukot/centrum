-- Challenge merging (workspaces); see
-- (docs/src/content/docs/database/overview.md, "Merged challenges").
--
-- A merged challenge points at its workspace primary (merged_into_id, one
-- level only: a primary is never itself merged). Collaboration state (message
-- timeline, participants, inbox cursors, last_* timestamps) lives on the
-- primary; provider facts and the internal/official status stay per challenge.
-- workspace_epoch is bumped by every merge/unmerge affecting a challenge so
-- agents can tell that a seq cursor belongs to another sequence.
-- messages.origin_challenge_id is the challenge a message was posted through
-- (equal to challenge_id unless it was posted through, or moved from, a
-- merged challenge).

-- +goose Up
-- +goose StatementBegin
ALTER TABLE challenges
    ADD COLUMN merged_into_id uuid REFERENCES challenges (id) ON DELETE SET NULL,
    ADD COLUMN workspace_epoch integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT challenges_merged_into_self_check CHECK (merged_into_id <> id),
    ADD CONSTRAINT challenges_workspace_epoch_check CHECK (workspace_epoch >= 0);
CREATE INDEX challenges_merged_into_idx ON challenges (merged_into_id) WHERE merged_into_id IS NOT NULL;

ALTER TABLE messages ADD COLUMN origin_challenge_id uuid REFERENCES challenges (id) ON DELETE CASCADE;
UPDATE messages SET origin_challenge_id = challenge_id;
ALTER TABLE messages ALTER COLUMN origin_challenge_id SET NOT NULL;
CREATE INDEX messages_origin_challenge_idx ON messages (origin_challenge_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Moved messages and folded participations cannot be split again: they stay
-- with the (former) primary, and merged challenges become independent.
DROP INDEX messages_origin_challenge_idx;
ALTER TABLE messages DROP COLUMN origin_challenge_id;
DROP INDEX challenges_merged_into_idx;
ALTER TABLE challenges
    DROP CONSTRAINT challenges_workspace_epoch_check,
    DROP CONSTRAINT challenges_merged_into_self_check,
    DROP COLUMN workspace_epoch,
    DROP COLUMN merged_into_id;
-- +goose StatementEnd
