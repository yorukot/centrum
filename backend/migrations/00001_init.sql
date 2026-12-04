-- Centrum initial schema.
--
-- Conventions (docs/src/content/docs/database/overview.md, "Conventions"):
--   * Primary keys are UUIDv7 generated in Go (no database defaults).
--   * Timestamps are timestamptz; created_at/updated_at default to now() but
--     handlers may pass explicit values.
--   * Enums are text columns with CHECK constraints (never Postgres enum types),
--     so adding a value is a one-line constraint change.
--   * Optional short metadata is NULLable; long free text is NOT NULL DEFAULT ''.
--   * Collaboration data is never deleted by provider synchronisation.

-- +goose Up
-- +goose StatementBegin

CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- ---------------------------------------------------------------------------
-- Accounts and sessions
-- ---------------------------------------------------------------------------

CREATE TABLE users (
    id            uuid PRIMARY KEY,
    email         text        NOT NULL,
    display_name  text        NOT NULL,
    password_hash text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_key UNIQUE (email),
    CONSTRAINT users_email_lowercase CHECK (email = lower(email)),
    CONSTRAINT users_display_name_length CHECK (char_length(display_name) BETWEEN 1 AND 100)
);

-- Human web sessions. Only the SHA-256 hash of the cookie token is stored.
CREATE TABLE sessions (
    id           uuid PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash   bytea       NOT NULL,
    user_agent   text,
    ip           text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    CONSTRAINT sessions_token_hash_key UNIQUE (token_hash)
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

-- ---------------------------------------------------------------------------
-- Teams
-- ---------------------------------------------------------------------------

CREATE TABLE teams (
    id                 uuid PRIMARY KEY,
    name               text        NOT NULL,
    created_by_user_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT teams_name_length CHECK (char_length(name) BETWEEN 1 AND 100)
);

CREATE TABLE team_members (
    team_id    uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text        NOT NULL,
    joined_at  timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (team_id, user_id),
    CONSTRAINT team_members_role_check CHECK (role IN ('owner', 'admin', 'member'))
);
CREATE INDEX team_members_user_id_idx ON team_members (user_id);

-- Single-use invite codes. Owners are never invited (role is admin or member).
CREATE TABLE team_invites (
    id                 uuid PRIMARY KEY,
    code               text        NOT NULL,
    team_id            uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    role               text        NOT NULL,
    created_by_user_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    expires_at         timestamptz NOT NULL,
    used_at            timestamptz,
    used_by_user_id    uuid        REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT team_invites_code_key UNIQUE (code),
    CONSTRAINT team_invites_role_check CHECK (role IN ('admin', 'member'))
);
CREATE INDEX team_invites_team_id_idx ON team_invites (team_id, created_at DESC);

-- ---------------------------------------------------------------------------
-- Competitions and provider integration
-- ---------------------------------------------------------------------------

CREATE TABLE competitions (
    id                      uuid PRIMARY KEY,
    team_id                 uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    name                    text        NOT NULL,
    description             text        NOT NULL DEFAULT '',
    provider_kind           text        NOT NULL,
    starts_at               timestamptz,
    ends_at                 timestamptz,
    sync_enabled            boolean     NOT NULL DEFAULT true,
    sync_interval_seconds   integer     NOT NULL DEFAULT 60,
    -- Denormalised sync state (the full history lives in competition_sync_runs).
    last_sync_started_at    timestamptz,
    last_sync_finished_at   timestamptz,
    last_sync_status        text,
    last_sync_error         text,
    last_successful_sync_at timestamptz,
    -- The scheduler picks competitions whose next_sync_at <= now().
    next_sync_at            timestamptz,
    -- Provider-reported team standing (NULL when unknown).
    score                   integer,
    rank                    integer,
    provider_metadata       jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_by_user_id      uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    archived_at             timestamptz,
    CONSTRAINT competitions_name_length CHECK (char_length(name) BETWEEN 1 AND 200),
    CONSTRAINT competitions_provider_kind_check CHECK (provider_kind IN ('ctfd', 'manual')),
    CONSTRAINT competitions_sync_interval_check CHECK (sync_interval_seconds BETWEEN 15 AND 86400),
    CONSTRAINT competitions_last_sync_status_check
        CHECK (last_sync_status IS NULL OR last_sync_status IN ('running', 'succeeded', 'failed'))
);
CREATE INDEX competitions_team_id_idx ON competitions (team_id, created_at DESC);
CREATE INDEX competitions_sync_due_idx ON competitions (next_sync_at)
    WHERE sync_enabled AND archived_at IS NULL AND provider_kind <> 'manual';

-- Provider connection settings. Credentials are AES-256-GCM encrypted with
-- CENTRUM_SECRET_KEY (internal/secret) and never returned by the API.
CREATE TABLE competition_integrations (
    id                    uuid PRIMARY KEY,
    competition_id        uuid        NOT NULL REFERENCES competitions (id) ON DELETE CASCADE,
    base_url              text        NOT NULL,
    auth_mode             text        NOT NULL,
    encrypted_credentials bytea,
    settings              jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT competition_integrations_competition_id_key UNIQUE (competition_id),
    CONSTRAINT competition_integrations_auth_mode_check CHECK (auth_mode IN ('none', 'token', 'session'))
);

CREATE TABLE competition_sync_runs (
    id                   uuid PRIMARY KEY,
    competition_id       uuid        NOT NULL REFERENCES competitions (id) ON DELETE CASCADE,
    trigger              text        NOT NULL,
    status               text        NOT NULL,
    triggered_by_user_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    started_at           timestamptz NOT NULL DEFAULT now(),
    finished_at          timestamptz,
    error                text,
    stats                jsonb       NOT NULL DEFAULT '{}'::jsonb,
    CONSTRAINT competition_sync_runs_trigger_check CHECK (trigger IN ('initial', 'scheduled', 'manual')),
    CONSTRAINT competition_sync_runs_status_check CHECK (status IN ('running', 'succeeded', 'failed')),
    CONSTRAINT competition_sync_runs_finished_check CHECK ((status = 'running') = (finished_at IS NULL))
);
CREATE INDEX competition_sync_runs_competition_idx ON competition_sync_runs (competition_id, started_at DESC);
CREATE INDEX competition_sync_runs_running_idx ON competition_sync_runs (competition_id) WHERE status = 'running';

-- ---------------------------------------------------------------------------
-- Challenges
-- ---------------------------------------------------------------------------

CREATE TABLE challenges (
    id                     uuid PRIMARY KEY,
    competition_id         uuid        NOT NULL REFERENCES competitions (id) ON DELETE CASCADE,
    -- NULL for challenges created in Centrum (manual/local); provider ID otherwise.
    external_id            text,
    -- Provider-owned fields (written by sync for provider challenges; editable for local ones).
    name                   text        NOT NULL,
    description            text        NOT NULL DEFAULT '',
    category               text        NOT NULL,
    points                 integer     NOT NULL DEFAULT 0,
    tags                   text[]      NOT NULL DEFAULT '{}',
    connection_info        text        NOT NULL DEFAULT '',
    official_status        text        NOT NULL DEFAULT 'unknown',
    official_solved_at     timestamptz,
    provider_presence      text        NOT NULL DEFAULT 'present',
    provider_metadata      jsonb       NOT NULL DEFAULT '{}'::jsonb,
    provider_synced_at     timestamptz,
    -- Centrum-owned collaboration state (never written by sync).
    status                 text        NOT NULL DEFAULT 'unsolved',
    solved_at              timestamptz,
    solved_by_user_id      uuid        REFERENCES users (id) ON DELETE SET NULL,
    last_human_update_at   timestamptz,
    last_agent_activity_at timestamptz,
    last_finding_at        timestamptz,
    -- Highest allocated message seq (docs/src/content/docs/database/overview.md,
    -- "Message order").
    message_seq            bigint      NOT NULL DEFAULT 0,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    -- NULLs are distinct, so any number of local challenges may have external_id NULL.
    CONSTRAINT challenges_competition_external_id_key UNIQUE (competition_id, external_id),
    CONSTRAINT challenges_name_length CHECK (char_length(name) BETWEEN 1 AND 200),
    CONSTRAINT challenges_status_check CHECK (status IN ('unsolved', 'in_progress', 'solved')),
    CONSTRAINT challenges_official_status_check CHECK (official_status IN ('unknown', 'unsolved', 'solved')),
    CONSTRAINT challenges_provider_presence_check CHECK (provider_presence IN ('present', 'missing')),
    CONSTRAINT challenges_message_seq_check CHECK (message_seq >= 0)
);
CREATE INDEX challenges_competition_list_idx ON challenges (competition_id, category, points, name);
CREATE INDEX challenges_name_trgm_idx ON challenges USING gin (name gin_trgm_ops);
CREATE INDEX challenges_description_trgm_idx ON challenges USING gin (description gin_trgm_ops);

-- ---------------------------------------------------------------------------
-- Agents
-- ---------------------------------------------------------------------------

CREATE TABLE agents (
    id            uuid PRIMARY KEY,
    team_id       uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    owner_user_id uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name          text        NOT NULL,
    harness       text,
    model         text,
    description   text        NOT NULL DEFAULT '',
    last_seen_at  timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    archived_at   timestamptz,
    CONSTRAINT agents_name_length CHECK (char_length(name) BETWEEN 1 AND 100)
);
CREATE INDEX agents_team_id_idx ON agents (team_id, created_at);
CREATE INDEX agents_owner_idx ON agents (owner_user_id, team_id);
-- Active agent names are unique per team (case-insensitive) to keep addressing unambiguous.
CREATE UNIQUE INDEX agents_team_name_key ON agents (team_id, lower(name)) WHERE archived_at IS NULL;

-- Agent API tokens: "ctm_<random>"; only the SHA-256 hash and a display prefix are stored.
CREATE TABLE agent_tokens (
    id                 uuid PRIMARY KEY,
    agent_id           uuid        NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    name               text        NOT NULL DEFAULT '',
    token_hash         bytea       NOT NULL,
    token_prefix       text        NOT NULL,
    created_by_user_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    expires_at         timestamptz,
    last_used_at       timestamptz,
    revoked_at         timestamptz,
    CONSTRAINT agent_tokens_token_hash_key UNIQUE (token_hash),
    CONSTRAINT agent_tokens_name_length CHECK (char_length(name) <= 100)
);
CREATE INDEX agent_tokens_agent_id_idx ON agent_tokens (agent_id, created_at DESC);

-- ---------------------------------------------------------------------------
-- Participation (humans and agents)
-- ---------------------------------------------------------------------------

CREATE TABLE challenge_participants (
    id                uuid PRIMARY KEY,
    challenge_id      uuid        NOT NULL REFERENCES challenges (id) ON DELETE CASCADE,
    kind              text        NOT NULL,
    user_id           uuid        REFERENCES users (id) ON DELETE CASCADE,
    agent_id          uuid        REFERENCES agents (id) ON DELETE CASCADE,
    status            text        NOT NULL DEFAULT 'working',
    objective         text,
    -- joined_at is the most recent (re)join; left_at is NULL while participating.
    joined_at         timestamptz NOT NULL DEFAULT now(),
    left_at           timestamptz,
    finished_at       timestamptz,
    -- Observed presence (any challenge-scoped request; throttled). Drives freshness.
    last_seen_at      timestamptz,
    -- Meaningful activity only (publish, join, status/objective change, upload).
    last_activity_at  timestamptz,
    status_updated_at timestamptz,
    -- Highest message seq returned by this agent's inbox (agents only).
    inbox_cursor      bigint      NOT NULL DEFAULT 0,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT challenge_participants_kind_check CHECK (
        (kind = 'human' AND user_id IS NOT NULL AND agent_id IS NULL)
        OR (kind = 'agent' AND agent_id IS NOT NULL AND user_id IS NULL)
    ),
    CONSTRAINT challenge_participants_status_check CHECK (status IN ('working', 'idle', 'blocked', 'finished')),
    CONSTRAINT challenge_participants_objective_length CHECK (objective IS NULL OR char_length(objective) <= 1000),
    CONSTRAINT challenge_participants_challenge_user_key UNIQUE (challenge_id, user_id),
    CONSTRAINT challenge_participants_challenge_agent_key UNIQUE (challenge_id, agent_id)
);
CREATE INDEX challenge_participants_agent_idx ON challenge_participants (agent_id) WHERE agent_id IS NOT NULL;
CREATE INDEX challenge_participants_user_idx ON challenge_participants (user_id) WHERE user_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- Messages
-- ---------------------------------------------------------------------------

CREATE TABLE messages (
    id              uuid PRIMARY KEY,
    -- Denormalised from challenge -> competition for team-wide inbox and search.
    team_id         uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    challenge_id    uuid        NOT NULL REFERENCES challenges (id) ON DELETE CASCADE,
    -- Challenge-local, gap-free, commit-ordered sequence (allocated from challenges.message_seq).
    seq             bigint      NOT NULL,
    sender_kind     text        NOT NULL,
    sender_user_id  uuid        REFERENCES users (id),
    sender_agent_id uuid        REFERENCES agents (id),
    recipient_type  text        NOT NULL DEFAULT 'all',
    kind            text        NOT NULL DEFAULT 'discussion',
    content         text        NOT NULL,
    reply_to_id     uuid,
    idempotency_key text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT messages_challenge_seq_key UNIQUE (challenge_id, seq),
    CONSTRAINT messages_challenge_id_id_key UNIQUE (challenge_id, id),
    -- A reply must reference a message in the same challenge.
    CONSTRAINT messages_reply_to_fkey FOREIGN KEY (challenge_id, reply_to_id)
        REFERENCES messages (challenge_id, id),
    CONSTRAINT messages_seq_check CHECK (seq > 0),
    CONSTRAINT messages_sender_check CHECK (
        (sender_kind = 'human' AND sender_user_id IS NOT NULL AND sender_agent_id IS NULL)
        OR (sender_kind = 'agent' AND sender_agent_id IS NOT NULL AND sender_user_id IS NULL)
        OR (sender_kind = 'system' AND sender_user_id IS NULL AND sender_agent_id IS NULL)
    ),
    CONSTRAINT messages_recipient_type_check CHECK (recipient_type IN ('all', 'agents')),
    CONSTRAINT messages_kind_check CHECK (kind IN ('discussion', 'finding', 'progress', 'blocker', 'request')),
    CONSTRAINT messages_content_length CHECK (char_length(content) BETWEEN 1 AND 65536),
    CONSTRAINT messages_idempotency_key_length CHECK (idempotency_key IS NULL OR char_length(idempotency_key) BETWEEN 1 AND 255)
);
-- Idempotency: one message per (challenge, sender, key).
CREATE UNIQUE INDEX messages_idempotency_user_key ON messages (challenge_id, sender_user_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND sender_user_id IS NOT NULL;
CREATE UNIQUE INDEX messages_idempotency_agent_key ON messages (challenge_id, sender_agent_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND sender_agent_id IS NOT NULL;
-- History / inbox scans use messages_challenge_seq_key. Kind filter and "last finding" lookups:
CREATE INDEX messages_challenge_kind_seq_idx ON messages (challenge_id, kind, seq);
CREATE INDEX messages_sender_agent_idx ON messages (sender_agent_id, challenge_id, seq) WHERE sender_agent_id IS NOT NULL;
CREATE INDEX messages_sender_user_idx ON messages (sender_user_id, created_at DESC) WHERE sender_user_id IS NOT NULL;
CREATE INDEX messages_reply_to_idx ON messages (reply_to_id) WHERE reply_to_id IS NOT NULL;
-- Human inbox: recent attention-worthy messages across a team.
CREATE INDEX messages_team_inbox_idx ON messages (team_id, created_at DESC)
    WHERE kind IN ('blocker', 'request', 'finding');
CREATE INDEX messages_team_created_idx ON messages (team_id, created_at DESC);
CREATE INDEX messages_content_trgm_idx ON messages USING gin (content gin_trgm_ops);

-- Targeted delivery (recipient_type = 'agents'). Delivery only; never confidentiality.
CREATE TABLE message_recipients (
    message_id uuid NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    agent_id   uuid NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    PRIMARY KEY (message_id, agent_id)
);
CREATE INDEX message_recipients_agent_idx ON message_recipients (agent_id, message_id);

-- Per-agent retrieval and acknowledgement records.
CREATE TABLE message_receipts (
    message_id      uuid        NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    agent_id        uuid        NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    retrieved_at    timestamptz NOT NULL DEFAULT now(),
    acknowledged_at timestamptz,
    PRIMARY KEY (message_id, agent_id)
);
CREATE INDEX message_receipts_agent_idx ON message_receipts (agent_id, message_id);

-- Per-user read marker for the human inbox (GET /inbox, PUT /inbox/read).
CREATE TABLE inbox_read_markers (
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    team_id      uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    last_read_at timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, team_id)
);

-- ---------------------------------------------------------------------------
-- Activity log
-- ---------------------------------------------------------------------------

-- Written only through internal/activity (Recorder.Record). kind is validated in Go
-- (domain.ActivityKind) so new kinds need no migration.
CREATE TABLE activities (
    id             uuid PRIMARY KEY,
    team_id        uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    competition_id uuid        REFERENCES competitions (id) ON DELETE CASCADE,
    challenge_id   uuid        REFERENCES challenges (id) ON DELETE CASCADE,
    actor_kind     text        NOT NULL,
    actor_user_id  uuid        REFERENCES users (id) ON DELETE SET NULL,
    actor_agent_id uuid        REFERENCES agents (id) ON DELETE SET NULL,
    kind           text        NOT NULL,
    data           jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT activities_actor_kind_check CHECK (actor_kind IN ('human', 'agent', 'system')),
    CONSTRAINT activities_challenge_needs_competition CHECK (challenge_id IS NULL OR competition_id IS NOT NULL)
);
-- UUIDv7 ids are time-ordered, so (scope, id DESC) is the pagination order.
CREATE INDEX activities_challenge_idx ON activities (challenge_id, id DESC) WHERE challenge_id IS NOT NULL;
CREATE INDEX activities_competition_idx ON activities (competition_id, id DESC) WHERE competition_id IS NOT NULL;
CREATE INDEX activities_team_idx ON activities (team_id, id DESC);

-- ---------------------------------------------------------------------------
-- Attachments (provider files) and artifacts (uploaded in Centrum)
-- ---------------------------------------------------------------------------

CREATE TABLE attachments (
    id                   uuid PRIMARY KEY,
    challenge_id         uuid        NOT NULL REFERENCES challenges (id) ON DELETE CASCADE,
    kind                 text        NOT NULL,
    name                 text        NOT NULL,
    description          text        NOT NULL DEFAULT '',
    size                 bigint,
    content_type         text,
    sha256               text,
    -- Path relative to CENTRUM_DATA_DIR (artifacts, cached provider files).
    storage_path         text,
    -- Stable provider key (e.g. CTFd file path without its signed query string).
    external_id          text,
    provider_url         text,
    provider_metadata    jsonb       NOT NULL DEFAULT '{}'::jsonb,
    uploaded_by_kind     text        NOT NULL,
    uploaded_by_user_id  uuid        REFERENCES users (id) ON DELETE SET NULL,
    uploaded_by_agent_id uuid        REFERENCES agents (id) ON DELETE SET NULL,
    message_id           uuid        REFERENCES messages (id) ON DELETE SET NULL,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    removed_at           timestamptz,
    CONSTRAINT attachments_kind_check CHECK (kind IN ('provider', 'artifact')),
    CONSTRAINT attachments_uploaded_by_kind_check CHECK (uploaded_by_kind IN ('human', 'agent', 'system')),
    CONSTRAINT attachments_provider_external_id_check CHECK (kind <> 'provider' OR external_id IS NOT NULL),
    CONSTRAINT attachments_name_length CHECK (char_length(name) BETWEEN 1 AND 255),
    CONSTRAINT attachments_size_check CHECK (size IS NULL OR size >= 0)
);
CREATE INDEX attachments_challenge_idx ON attachments (challenge_id, kind, created_at);
CREATE UNIQUE INDEX attachments_provider_key ON attachments (challenge_id, external_id) WHERE kind = 'provider';
CREATE INDEX attachments_message_idx ON attachments (message_id) WHERE message_id IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS attachments;
DROP TABLE IF EXISTS activities;
DROP TABLE IF EXISTS inbox_read_markers;
DROP TABLE IF EXISTS message_receipts;
DROP TABLE IF EXISTS message_recipients;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS challenge_participants;
DROP TABLE IF EXISTS agent_tokens;
DROP TABLE IF EXISTS agents;
DROP TABLE IF EXISTS challenges;
DROP TABLE IF EXISTS competition_sync_runs;
DROP TABLE IF EXISTS competition_integrations;
DROP TABLE IF EXISTS competitions;
DROP TABLE IF EXISTS team_invites;
DROP TABLE IF EXISTS team_members;
DROP TABLE IF EXISTS teams;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS users;
-- +goose StatementEnd
