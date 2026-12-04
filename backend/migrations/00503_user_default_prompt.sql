-- The default prompt is per user, not per team (user decision, 2026-12-04):
-- each user picks at most one prompt of a team's library as their own
-- default, and every AGENTS.md of the agents they own ends with it. Replaces
-- prompts.is_default (00502); an existing team default becomes the default of
-- every current member of that team. Archiving a prompt deletes its rows
-- here (and a hard delete cascades).

-- +goose Up
CREATE TABLE user_default_prompts (
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    team_id    uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    prompt_id  uuid        NOT NULL REFERENCES prompts (id) ON DELETE CASCADE,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, team_id)
);
CREATE INDEX user_default_prompts_prompt_idx ON user_default_prompts (prompt_id);

INSERT INTO user_default_prompts (user_id, team_id, prompt_id)
SELECT m.user_id, p.team_id, p.id
FROM prompts p
JOIN team_members m ON m.team_id = p.team_id
WHERE p.is_default AND p.archived_at IS NULL;

DROP INDEX prompts_one_default_idx;
ALTER TABLE prompts DROP COLUMN is_default;

-- +goose Down
ALTER TABLE prompts ADD COLUMN is_default boolean NOT NULL DEFAULT false;
-- One team default per team: the prompt most members chose (ties: the latest choice).
UPDATE prompts SET is_default = true
WHERE id IN (
    SELECT DISTINCT ON (team_id) prompt_id
    FROM (SELECT team_id, prompt_id, count(*) AS n, max(updated_at) AS latest
          FROM user_default_prompts GROUP BY team_id, prompt_id) s
    ORDER BY team_id, n DESC, latest DESC
);
CREATE UNIQUE INDEX prompts_one_default_idx ON prompts (team_id) WHERE is_default;
DROP TABLE user_default_prompts;
