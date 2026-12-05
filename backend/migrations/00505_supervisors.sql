-- Supervisor agents; see (docs/src/content/docs/agents/supervisor.md).
--
-- * agents.kind: 'worker' (every agent so far) or 'supervisor'. A supervisor
--   launches and watches workers on its user's machine; it never has an
--   assignment and never has a supervisor itself.
-- * agents.supervisor_id: the supervisor that manages this worker. It never
--   changes after creation. Archiving the supervisor leaves it set (the
--   workers keep working; the UI shows them as unsupervised).
-- * agents.health_*: the worker's health as its supervisor last reported it
--   (the process, not the solving). Only a supervisor sets it.
-- * agents.fleet_cursor: the seq of the last instruction from the user that
--   the supervisor received at POST /me/fleet/checkin.
-- * supervisor_messages: the thread between the owner and a supervisor.
--   seq is per supervisor, gap-free and commit-ordered: it is allocated under
--   the supervisor's row lock, like messages.seq under the challenge's, so a
--   check-in never skips an instruction that commits late.
-- * Down: supervisors become plain unassigned agents, their workers plain
--   agents, and the threads are deleted.

-- +goose Up
-- +goose StatementBegin
ALTER TABLE agents
    ADD COLUMN kind text NOT NULL DEFAULT 'worker',
    ADD COLUMN supervisor_id uuid REFERENCES agents (id) ON DELETE SET NULL,
    ADD COLUMN health_state text,
    ADD COLUMN health_note text,
    ADD COLUMN health_at timestamptz,
    ADD COLUMN fleet_cursor bigint NOT NULL DEFAULT 0,
    ADD CONSTRAINT agents_kind_check CHECK (kind IN ('worker', 'supervisor')),
    ADD CONSTRAINT agents_supervisor_check CHECK (
        kind = 'worker' OR (supervisor_id IS NULL AND assigned_challenge_id IS NULL)),
    ADD CONSTRAINT agents_supervisor_self_check CHECK (supervisor_id IS NULL OR supervisor_id <> id),
    ADD CONSTRAINT agents_health_state_check CHECK (
        health_state IS NULL OR health_state IN ('starting', 'running', 'waiting', 'stuck', 'crashed', 'stopped')),
    ADD CONSTRAINT agents_health_note_length CHECK (health_note IS NULL OR char_length(health_note) <= 500),
    ADD CONSTRAINT agents_health_check CHECK (
        (health_state IS NULL AND health_note IS NULL AND health_at IS NULL)
        OR (health_state IS NOT NULL AND health_at IS NOT NULL)),
    ADD CONSTRAINT agents_fleet_cursor_check CHECK (fleet_cursor >= 0);
CREATE INDEX agents_supervisor_idx ON agents (supervisor_id) WHERE supervisor_id IS NOT NULL;

CREATE TABLE supervisor_messages (
    id              uuid PRIMARY KEY,
    team_id         uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    supervisor_id   uuid        NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    seq             bigint      NOT NULL,
    -- NULL: the supervisor wrote it (a report); otherwise the user's instruction.
    sender_user_id  uuid        REFERENCES users (id),
    content         text        NOT NULL,
    idempotency_key text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT supervisor_messages_seq_key UNIQUE (supervisor_id, seq),
    CONSTRAINT supervisor_messages_seq_check CHECK (seq > 0),
    CONSTRAINT supervisor_messages_content_length CHECK (char_length(content) BETWEEN 1 AND 65536),
    CONSTRAINT supervisor_messages_idempotency_key_length
        CHECK (idempotency_key IS NULL OR char_length(idempotency_key) BETWEEN 1 AND 255)
);
-- A retry with the same key from the same sender returns the original.
CREATE UNIQUE INDEX supervisor_messages_idempotency_user_key
    ON supervisor_messages (supervisor_id, sender_user_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND sender_user_id IS NOT NULL;
CREATE UNIQUE INDEX supervisor_messages_idempotency_supervisor_key
    ON supervisor_messages (supervisor_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND sender_user_id IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE supervisor_messages;
DROP INDEX agents_supervisor_idx;
ALTER TABLE agents
    DROP CONSTRAINT agents_fleet_cursor_check,
    DROP CONSTRAINT agents_health_check,
    DROP CONSTRAINT agents_health_note_length,
    DROP CONSTRAINT agents_health_state_check,
    DROP CONSTRAINT agents_supervisor_self_check,
    DROP CONSTRAINT agents_supervisor_check,
    DROP CONSTRAINT agents_kind_check,
    DROP COLUMN fleet_cursor,
    DROP COLUMN health_at,
    DROP COLUMN health_note,
    DROP COLUMN health_state,
    DROP COLUMN supervisor_id,
    DROP COLUMN kind;
-- +goose StatementEnd
