-- Owned by internal/avatar. Query names are prefixed with "Avatar".

-- Emails of the given users, used only to compute avatar URLs (never serialised).
-- name: AvatarUserEmails :many
SELECT id, email FROM users WHERE id = ANY(@ids::uuid[]);
