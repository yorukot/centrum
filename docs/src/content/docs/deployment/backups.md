---
title: Back up and restore
description: Copy the database and the files of an installation, and put them back.
order: 4
code:
  - compose.yaml
---

A backup is a database dump and an archive of the `backend_data` volume.
Take the dump first and the files second: artifacts are named by their
content and never change, so files copied after the dump cover every artifact
it references. The commands run from the repository's root, with the stack
up.

## Back up

1. Dump the database, compressed, in Postgres's custom format:

   ```sh
   docker compose exec -T postgres pg_dump -U centrum -d centrum -Fc > centrum-db-$(date +%F).dump
   ```

2. Archive the artifacts and cached provider files:

   ```sh
   docker run --rm -v centrum_backend_data:/data:ro -v "$PWD":/backup alpine:3.25 \
     tar czf /backup/centrum-data-$(date +%F).tar.gz -C /data .
   ```

3. Keep `CENTRUM_SECRET_KEY` with the backups, but not in the same place. A
   dump without the key loses the stored provider credentials and agent token
   copies; a dump stored with the key exposes them
   ([The secret key](/deployment/overview/#the-secret-key)).

The `caddy_data` volume holds the certificates. It is worth keeping, since
issuing them again may run into the CA's rate limits
([Volumes](/deployment/reference/#volumes)).

## Restore

On a new machine, run `docker compose up -d --wait` once first, which creates
the volumes.

1. Stop the backend:

   ```sh
   docker compose stop backend
   ```

2. Restore the database over the current one:

   ```sh
   docker compose exec -T postgres pg_restore -U centrum -d centrum --clean --if-exists --no-owner < centrum-db-2026-12-04.dump
   ```

3. Unpack the files. `tar` keeps their owner, uid 10001, the backend's user:

   ```sh
   docker run --rm -v centrum_backend_data:/data -v "$PWD":/backup alpine:3.25 \
     tar xzf /backup/centrum-data-2026-12-04.tar.gz -C /data
   ```

4. Make sure `.env` has the `CENTRUM_SECRET_KEY` the dump was taken with, then
   start the backend:

   ```sh
   docker compose start backend
   ```

The backend turns healthy in `docker compose ps`, competitions sync again,
and the artifacts download.
