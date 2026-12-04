-- Agent tokens keep an encrypted copy of their plaintext so the agent's
-- AGENTS.md (GET /agents/{id}/agents-md) can include the credentials again
-- (user decision, 2026-12-04). AES-256-GCM with CENTRUM_SECRET_KEY
-- (secret.Box; associated data "agent-token:" || token ID). Authentication
-- still uses token_hash only. NULL for tokens created before this migration
-- and for revoked tokens (revoking deletes the copy).

-- +goose Up
ALTER TABLE agent_tokens ADD COLUMN encrypted_secret bytea;
ALTER TABLE agent_tokens ADD CONSTRAINT agent_tokens_revoked_no_secret
    CHECK (revoked_at IS NULL OR encrypted_secret IS NULL);

-- +goose Down
ALTER TABLE agent_tokens DROP COLUMN encrypted_secret;
