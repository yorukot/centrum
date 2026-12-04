---
title: Change the schema
description: Add a migration, regenerate the Go code, and check both against the development database.
order: 4
code:
  - mise.toml
  - backend/migrations/
  - backend/sqlc.yaml
---

You need the development Postgres running (`mise run db:up`) and mise, which
runs the pinned goose and sqlc. [Migrations](/database/migrations/) says how
the server applies a migration, and [The schema](/database/overview/) the
rules a table follows.

1. Create the migration with the next free number of your range:

   ```sh
   mise run db:new add_challenge_hints 00505
   ```

   This writes `backend/migrations/00505_add_challenge_hints.sql` with empty
   Up and Down sections.

2. Write the Up section, and a Down section that undoes it. Make an enum a
   `text` column with a `CHECK`, and leave IDs without a default. Tests build
   their template database from the files on disk, so keep the file valid
   whenever you save it: a half-written migration fails every test run,
   others' too.
3. Add or change the queries in `backend/internal/store/queries/`, then
   regenerate package `store`:

   ```sh
   mise run gen:db
   ```

4. Start the server with `mise run dev:server`, which applies the migration,
   and in another terminal check it:

   ```sh
   mise run db:status
   ```

5. If the Up moves or rewrites data, add a test beside the others in
   `backend/internal/db/` that rolls it back and applies it again.
6. Run the tests, which build their databases from the migrations:

   ```sh
   mise run test
   ```

`mise run db:status` lists the migration as applied, and `mise run test`
passes.
