-- Competition tunnels; see (docs/src/content/docs/server/tunnels.md).
--
-- * A tunnel is a VPN, SSH jump host or proxy that reaches a competition's
--   network. kind names its driver in internal/tunnel.
-- * encrypted_config is the kind's config, secrets included: secret.Box
--   SealJSON with the tunnel's ID as associated data. It never leaves the
--   backend except to an admin (GET /tunnels/{id}/config) or to the tunnel's
--   supervisor (GET /me/fleet/tunnels/{id}).
-- * summary is the config's non-secret facts (endpoint, routes, DNS ...),
--   computed when it is saved.
-- * One config works in one place at a time, so a tunnel has at most one
--   user: the server (for_server) or one supervisor (supervisor_id). A
--   competition has at most one server tunnel, and a supervisor at most one
--   tunnel per competition.
-- * Down: the tunnels are deleted.

-- +goose Up
-- +goose StatementBegin
CREATE TABLE tunnels (
    id                 uuid PRIMARY KEY,
    team_id            uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    competition_id     uuid        NOT NULL REFERENCES competitions (id) ON DELETE CASCADE,
    name               text        NOT NULL,
    kind               text        NOT NULL,
    encrypted_config   bytea       NOT NULL,
    summary            jsonb       NOT NULL DEFAULT '{}',
    notes              text        NOT NULL DEFAULT '',
    for_server         boolean     NOT NULL DEFAULT false,
    supervisor_id      uuid        REFERENCES agents (id) ON DELETE SET NULL,
    created_by_user_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tunnels_name_length CHECK (char_length(name) BETWEEN 1 AND 100),
    CONSTRAINT tunnels_kind_check CHECK (kind IN ('wireguard', 'openvpn', 'ssh', 'socks5', 'http')),
    CONSTRAINT tunnels_notes_length CHECK (char_length(notes) <= 4000),
    CONSTRAINT tunnels_one_user CHECK (NOT (for_server AND supervisor_id IS NOT NULL))
);
CREATE INDEX tunnels_competition_idx ON tunnels (competition_id);
CREATE UNIQUE INDEX tunnels_server_key ON tunnels (competition_id) WHERE for_server;
CREATE UNIQUE INDEX tunnels_supervisor_key ON tunnels (competition_id, supervisor_id) WHERE supervisor_id IS NOT NULL;
CREATE INDEX tunnels_supervisor_idx ON tunnels (supervisor_id) WHERE supervisor_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE tunnels;
-- +goose StatementEnd
