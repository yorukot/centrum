-- Owned by internal/httpapi (Authorizer). Loaders used for team-scoped authorization.

-- name: AuthzGetCompetition :one
SELECT * FROM competitions WHERE id = @id;

-- name: AuthzGetChallenge :one
SELECT sqlc.embed(challenges), sqlc.embed(competitions)
FROM challenges
JOIN competitions ON competitions.id = challenges.competition_id
WHERE challenges.id = @id;

-- name: AuthzGetAgent :one
SELECT * FROM agents WHERE id = @id;

-- name: AuthzIsTeamMember :one
SELECT EXISTS (SELECT 1 FROM team_members WHERE team_id = @team_id AND user_id = @user_id);
