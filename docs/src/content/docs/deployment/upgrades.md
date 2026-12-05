---
title: Upgrade Centrum
description: Move an installation to a newer version, roll it back, and upgrade Postgres.
order: 6
code:
  - compose.yaml
  - Dockerfile
---

An upgrade rebuilds the image and restarts the stack. The new server
applies its migrations before it listens, so there is no separate migration
step ([Migrations](/database/migrations/)).

## Upgrade

1. Dump the database, so you can go back:

   ```sh
   docker compose exec -T postgres pg_dump -U centrum -d centrum -Fc > centrum-db-pre-upgrade.dump
   ```

2. Get the new version, rebuild with fresh base images, and restart:

   ```sh
   git pull
   docker compose build --pull
   docker compose up -d --wait
   ```

`--wait` returns once every service is healthy. The server's health check
passes only after the migrations have run, and `GET /api/v1/info` reports the
new version.

If a migration fails, the server exits and Docker restarts it, again and
again. `docker compose logs centrum` shows the error.

An installation from before the web app moved into the server ran it as
separate `backend` and `frontend` services. Add `--remove-orphans` to the
first `docker compose up` after that change, to remove their containers. The
data stays: the `backend_data` volume keeps its name.

## Roll back

The server never runs a migration's Down section, so going back means going
back to the database from before the upgrade:

1. Check out the previous version, and rebuild:

   ```sh
   git checkout <previous version>
   docker compose build
   ```

2. Restore `centrum-db-pre-upgrade.dump` as
   [Back up and restore](/deployment/backups/#restore) says, then start the
   stack with `docker compose up -d --wait`.

Anything written after the dump is lost.

## Upgrade Postgres

`compose.yaml` pins the Postgres image, `postgres:18.4`.

- A minor version, such as 18.4 to 18.5, only needs the new tag in
  `compose.yaml`, then `docker compose up -d --wait`.
- A major version, such as 18 to 19, needs a dump and restore, or
  `pg_upgrade`.
