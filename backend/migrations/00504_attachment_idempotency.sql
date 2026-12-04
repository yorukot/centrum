-- Idempotent agent uploads (POST /me/files with Idempotency-Key): a retry
-- with a key the agent already used returns the original file (and note)
-- instead of storing it twice. One file per (uploading agent, key).

-- +goose Up
ALTER TABLE attachments ADD COLUMN idempotency_key text;
ALTER TABLE attachments ADD CONSTRAINT attachments_idempotency_key_length
    CHECK (idempotency_key IS NULL OR char_length(idempotency_key) BETWEEN 1 AND 255);
CREATE UNIQUE INDEX attachments_idempotency_agent_key ON attachments (uploaded_by_agent_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND uploaded_by_agent_id IS NOT NULL;

-- +goose Down
DROP INDEX attachments_idempotency_agent_key;
ALTER TABLE attachments DROP COLUMN idempotency_key;
