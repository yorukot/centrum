-- Competitions: allow auth_mode 'password' (best-effort CTFd form login with
-- the participant's username and password; the credentials stay encrypted in
-- encrypted_credentials like tokens and session cookies).

-- +goose Up
-- +goose StatementBegin
ALTER TABLE competition_integrations DROP CONSTRAINT competition_integrations_auth_mode_check;
ALTER TABLE competition_integrations ADD CONSTRAINT competition_integrations_auth_mode_check
    CHECK (auth_mode IN ('none', 'token', 'session', 'password'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE competition_integrations SET auth_mode = 'none', encrypted_credentials = NULL WHERE auth_mode = 'password';
ALTER TABLE competition_integrations DROP CONSTRAINT competition_integrations_auth_mode_check;
ALTER TABLE competition_integrations ADD CONSTRAINT competition_integrations_auth_mode_check
    CHECK (auth_mode IN ('none', 'token', 'session'));
-- +goose StatementEnd
