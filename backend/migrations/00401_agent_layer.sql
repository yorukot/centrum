-- The agent layer (/api/v1/me/..., agents only); see
-- (docs/src/content/docs/agents/agent-api.md).
--
-- * Short file numbers: attachments get a number that is stable within their
--   workspace (F1, F2, ...). challenges.file_seq is the last number handed out
--   by a workspace primary; attachments.file_workspace_id is the primary the
--   number belongs to. Numbers are assigned under the workspace write lock
--   (artifact uploads, merges, unmerges, and agent-layer reads for files that
--   have none yet, such as new provider files). A merge or unmerge renumbers
--   only the attachments that changed workspace; the others keep theirs.
-- * Check-in state: what the agent was last told at POST /me/checkin (the
--   challenge, and a snapshot of facts whose changes are reported at the top
--   of the next digest).

-- +goose Up
-- +goose StatementBegin
ALTER TABLE challenges
    ADD COLUMN file_seq bigint NOT NULL DEFAULT 0,
    ADD CONSTRAINT challenges_file_seq_check CHECK (file_seq >= 0);

ALTER TABLE attachments
    ADD COLUMN file_workspace_id uuid,
    ADD COLUMN file_number bigint,
    ADD CONSTRAINT attachments_file_number_check CHECK (
        (file_number IS NULL AND file_workspace_id IS NULL) OR (file_number > 0 AND file_workspace_id IS NOT NULL));
CREATE UNIQUE INDEX attachments_file_number_key ON attachments (file_workspace_id, file_number)
    WHERE file_number IS NOT NULL;

-- Backfill: number every workspace's attachments in listing order.
WITH numbered AS (
    SELECT a.id, COALESCE(c.merged_into_id, c.id) AS ws,
           row_number() OVER (PARTITION BY COALESCE(c.merged_into_id, c.id)
                              ORDER BY (a.kind = 'artifact'), a.created_at, a.id) AS n
    FROM attachments a JOIN challenges c ON c.id = a.challenge_id
)
UPDATE attachments a SET file_workspace_id = numbered.ws, file_number = numbered.n
FROM numbered WHERE numbered.id = a.id;
UPDATE challenges c SET file_seq = x.n
FROM (SELECT file_workspace_id AS ws, max(file_number) AS n FROM attachments
      WHERE file_number IS NOT NULL GROUP BY file_workspace_id) x
WHERE c.id = x.ws;

ALTER TABLE agents
    ADD COLUMN checkin_challenge_id uuid REFERENCES challenges (id) ON DELETE SET NULL,
    ADD COLUMN checkin_at timestamptz,
    ADD COLUMN checkin_state jsonb;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE agents
    DROP COLUMN checkin_state,
    DROP COLUMN checkin_at,
    DROP COLUMN checkin_challenge_id;
DROP INDEX attachments_file_number_key;
ALTER TABLE attachments
    DROP CONSTRAINT attachments_file_number_check,
    DROP COLUMN file_number,
    DROP COLUMN file_workspace_id;
ALTER TABLE challenges
    DROP CONSTRAINT challenges_file_seq_check,
    DROP COLUMN file_seq;
-- +goose StatementEnd
