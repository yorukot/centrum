---
title: Migrations
description: How the schema changes, when the server applies a migration, and what each one did.
order: 2
code:
  - backend/migrations/
  - backend/internal/db/db.go
  - backend/internal/db/migrate_flags_test.go
  - backend/internal/db/migrate_progress_test.go
  - backend/internal/db/migrate_tunnels_test.go
  - mise.toml
---

The schema is a series of goose migrations, SQL files in `backend/migrations/`
with an Up and a Down section. `backend/migrations/migrations.go` embeds them
in the server binary, and the server applies the pending ones when it starts,
before it listens ([Startup](/server/structure/#startup)). A deployment needs
no migration step: an upgrade migrates the database when the new backend
starts ([Upgrade Centrum](/deployment/upgrades/)).

## How the server applies them

`db.Migrate` runs goose as a library, with its own provider and no global
registry:

- Goose runs each migration in a transaction, and none opts out, so a
  migration that fails leaves nothing half done. The server then exits; in
  the Compose stack, Docker restarts it and it tries again.
- Versions may be applied out of order. Contributors who work in parallel take
  numbers from separate ranges, so a lower number can land after a higher one
  has run.
- A Postgres session advisory lock lets one migrator run at a time, so two
  servers starting together don't both migrate.
- Each applied migration is logged with its version, file and duration.

Goose records each version it applied and never runs it again, so editing a
migration that has run changes nothing on that database, while a new database
gets the edited one: the two would differ. A schema change is always a new
migration. Only comments in an applied migration may change.

The server never runs a Down section. To undo an upgrade, check out the
previous version and restore the database from the dump taken before it
([Upgrade Centrum](/deployment/upgrades/#roll-back)).

## Numbers

`00001` is the baseline schema. Later work took ranges, so parallel branches
never pick the same number: competitions `00100` to `00199`, collaboration
`00200` to `00299`, challenge merging `00300`, then `004xx` and `005xx`.
`mise run db:new` asks for the version and refuses a file that exists
([Change the schema](/database/change-the-schema/)).

## Down sections

Every migration has a Down section. The rollback tests in
`backend/internal/db/` take the migrations that move data down and up again
against a real database: `00400` and `00401`, and `00500` to `00506`.

A Down can't always restore what its Up changed:

- `00100` turns `password` integrations back into `none` and clears their
  credentials.
- `00300` leaves merged challenges independent, but moved messages and folded
  participations stay with the former primary.
- `00400` leaves challenges `unsolved`: the `in_progress` it removed can't come
  back.
- `00503` restores one team default per team, the prompt most members chose.
- `00505` deletes the threads between people and their supervisors, and
  turns supervisors and their workers into plain agents. A former supervisor
  is an unassigned agent whose token stays valid.
- `00506` deletes the tunnels, their configs included.

## The migrations

| Migration                         | Did                                                                                                                                    |
| --------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `00001_init`                      | The baseline: accounts, teams, competitions, challenges, agents, participation, messages, activities, attachments, and the human inbox |
| `00100_integration_password_auth` | Added the `password` auth mode for CTFd form logins                                                                                    |
| `00300_challenge_merging`         | Added `merged_into_id`, `workspace_epoch` and `messages.origin_challenge_id`                                                           |
| `00400_progress_and_assignments`  | Reduced the internal status to `unsolved` and `solved`, added `last_progress_at`, and agent assignments                                |
| `00401_agent_layer`               | Added file numbers per workspace and the agent's check-in snapshot                                                                     |
| `00450_drop_search_inbox`         | Dropped the human inbox's read markers and the indexes only search and the inbox used                                                 |
| `00451_prompts`                   | Added the team's prompt library                                                                                                        |
| `00500_flags`                     | Added `flags` ([Flag submission](/server/flags/))                                                                                     |
| `00501_agent_token_secret`        | Added the encrypted copy of each agent token, empty once revoked                                                                       |
| `00502_default_prompt`            | Added a team-wide default prompt                                                                                                       |
| `00503_user_default_prompt`       | Made the default prompt per person in `user_default_prompts`, copying the team default to every member, and dropped the team-wide one  |
| `00504_attachment_idempotency`    | Added `attachments.idempotency_key`, unique per uploading agent, for repeated `POST /me/files`                                         |
| `00505_supervisors`               | Added supervisors: `agents.kind`, `supervisor_id`, the reported health and the thread's cursor, and `supervisor_messages` ([Supervisors](/agents/supervisor/)) |
| `00506_tunnels`                   | Added `tunnels`, a competition's VPN, SSH and proxy configs ([Tunnels](/server/tunnels/))                                              |
