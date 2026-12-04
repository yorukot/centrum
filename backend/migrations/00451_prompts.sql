-- Team prompt library (docs/src/content/docs/product/prompts.md): Markdown
-- prompts shared by a team. Library only; nothing is attached to agents.
-- Deleting a prompt sets archived_at (soft delete); archived prompts are
-- invisible in the API.

-- +goose Up
-- +goose StatementBegin
CREATE TABLE prompts (
    id                 uuid PRIMARY KEY,
    team_id            uuid        NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    title              text        NOT NULL,
    content            text        NOT NULL DEFAULT '',
    created_by_user_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    updated_by_user_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    archived_at        timestamptz,
    CONSTRAINT prompts_title_length CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT prompts_content_size CHECK (octet_length(content) <= 65536)
);
-- List order: most recently edited first (cursor: updated_at, id).
CREATE INDEX prompts_team_list_idx ON prompts (team_id, updated_at DESC, id DESC) WHERE archived_at IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE prompts;
-- +goose StatementEnd
