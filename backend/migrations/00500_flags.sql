-- Flag submission with human approval (docs/src/content/docs/server/flags.md).
-- Agents propose flags (pending); a human submits them through
-- Centrum (the provider judges them) or dismisses them; humans can also enter
-- and submit a flag in one step. Flags are never deleted, and a value is
-- unique per challenge, so a judged value is never sent twice.
--
-- report_due: the proposing agent has not been told about the current verdict
-- or human dismissal yet (reported once, at its next check-in). Set by every
-- verdict and human dismissal of an agent's flag; cleared by the check-in that
-- reports it, by a new submission, and never set by system dismissals (when
-- the challenge is solved, the agent's "solved" event covers them).

-- +goose Up
-- +goose StatementBegin
CREATE TABLE flags (
    id                   uuid PRIMARY KEY,
    team_id              uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    challenge_id         uuid        NOT NULL REFERENCES challenges (id) ON DELETE CASCADE,
    value                text        NOT NULL,
    note                 text,
    status               text        NOT NULL DEFAULT 'pending',
    result_message       text,
    checked_by           text,
    proposed_by_agent_id uuid        REFERENCES agents (id) ON DELETE CASCADE,
    proposed_by_user_id  uuid        REFERENCES users (id) ON DELETE CASCADE,
    submitted_by_user_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    submitted_at         timestamptz,
    dismissed_by_user_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    dismissed_at         timestamptz,
    report_due           boolean     NOT NULL DEFAULT false,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT flags_challenge_value_key UNIQUE (challenge_id, value),
    CONSTRAINT flags_value_length CHECK (char_length(value) BETWEEN 1 AND 1000),
    CONSTRAINT flags_note_length CHECK (note IS NULL OR char_length(note) <= 4000),
    CONSTRAINT flags_result_message_length CHECK (result_message IS NULL OR char_length(result_message) <= 500),
    CONSTRAINT flags_status_check CHECK (status IN ('pending', 'submitting', 'correct', 'incorrect', 'already_solved',
                                                    'rate_limited', 'error', 'dismissed')),
    CONSTRAINT flags_checked_by_check CHECK (
        (checked_by IS NULL AND status NOT IN ('correct', 'incorrect', 'already_solved'))
        OR (checked_by IN ('provider', 'manual') AND status IN ('correct', 'incorrect', 'already_solved'))),
    -- Exactly one proposer: an agent or a human.
    CONSTRAINT flags_proposer_check CHECK ((proposed_by_agent_id IS NULL) <> (proposed_by_user_id IS NULL))
);
-- The team's flag list (newest first; cursor created_at, id).
CREATE INDEX flags_team_list_idx ON flags (team_id, created_at DESC, id DESC);
-- A challenge's (workspace's) flags.
CREATE INDEX flags_challenge_list_idx ON flags (challenge_id, created_at DESC, id DESC);
-- Open flags (attention reason flag_pending, dismissal on solve).
CREATE INDEX flags_open_idx ON flags (challenge_id) WHERE status IN ('pending', 'rate_limited', 'error');
-- Verdicts waiting to be reported at the proposing agent's check-in.
CREATE INDEX flags_report_due_idx ON flags (proposed_by_agent_id) WHERE report_due;
-- Submissions interrupted by a restart (swept to error at startup).
CREATE INDEX flags_submitting_idx ON flags (updated_at) WHERE status = 'submitting';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE flags;
-- +goose StatementEnd
