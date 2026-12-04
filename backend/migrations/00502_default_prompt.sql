-- The team's default prompt (user decision, 2026-12-04): every AGENTS.md of
-- the team's agents ends with its content under "## Instructions from your
-- team". At most one per team (partial unique index); setting a new default
-- clears the old one in the same transaction (serialised per team by an
-- advisory lock). Archiving (deleting) a prompt clears the flag, so deleting
-- the default leaves the team without one.

-- +goose Up
ALTER TABLE prompts ADD COLUMN is_default boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX prompts_one_default_idx ON prompts (team_id) WHERE is_default;

-- +goose Down
DROP INDEX prompts_one_default_idx;
ALTER TABLE prompts DROP COLUMN is_default;
