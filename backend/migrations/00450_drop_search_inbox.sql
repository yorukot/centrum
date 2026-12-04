-- No team search and no human inbox (docs/src/content/docs/product/overview.md,
-- "What stays out").
--
-- Drops the human inbox read markers and the indexes that only GET /search and
-- GET /inbox used. challenges_name_trgm_idx stays: the challenge list's `q`
-- filter (name ILIKE '%q%') still uses it, and so does the pg_trgm extension.
-- messages.team_id and messages_team_created_idx stay (generic, written by
-- every message insert). The agent inbox (per challenge) is unaffected.

-- +goose Up
-- +goose StatementBegin
DROP TABLE inbox_read_markers;
DROP INDEX messages_team_inbox_idx;
DROP INDEX messages_content_trgm_idx;
DROP INDEX challenges_description_trgm_idx;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE INDEX challenges_description_trgm_idx ON challenges USING gin (description gin_trgm_ops);
CREATE INDEX messages_content_trgm_idx ON messages USING gin (content gin_trgm_ops);
CREATE INDEX messages_team_inbox_idx ON messages (team_id, created_at DESC)
    WHERE kind IN ('blocker', 'request', 'finding');
CREATE TABLE inbox_read_markers (
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    team_id      uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    last_read_at timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, team_id)
);
-- +goose StatementEnd
