---
title: Queries
description: How the server's SQL is written and turned into Go, how transactions and locks are taken, and how tests get a database.
order: 3
code:
  - backend/sqlc.yaml
  - backend/internal/store/queries/
  - backend/internal/db/db.go
  - backend/internal/workspace/
  - backend/internal/testutil/testutil.go
---

Every query is SQL written by hand in `backend/internal/store/queries/`, and
sqlc 1.31.1 turns it into Go in package `store`. `mise run gen:db` runs the
version `mise.toml` pins. The generated files, `backend/internal/store/*.sql.go`,
say "DO NOT EDIT": change the SQL and regenerate.

## sqlc

`backend/sqlc.yaml` reads the schema from `backend/migrations/`, skipping the
Down sections, so a query is checked against the schema the migrations build
([Migrations](/database/migrations/)). It generates for pgx v5:

| Postgres                    | Go                                          |
| --------------------------- | ------------------------------------------- |
| `uuid`                      | `uuid.UUID` from `github.com/google/uuid`   |
| `timestamptz`               | `time.Time`                                 |
| `jsonb`                     | `json.RawMessage`                           |
| Any other nullable column   | A pointer, such as `*string` or `*int64`    |

A nullable `uuid` or `timestamptz` is a pointer too, and a list query with no
rows returns an empty slice, not `nil`. An optional filter is
`sqlc.narg(name)`, a nullable parameter, and `sqlc.embed(table)` returns a
table's whole row as its struct beside the other columns.

## Each package owns its queries

Each package that runs SQL has one query file, named for it, and its first
line names the owner: "Owned by internal/challenge. Query names are prefixed
with "Challenge"." Every query's name starts with that prefix, such as
`ChallengeListSummaries` or `FlagBeginSubmit`. Two files differ:

- `authz.sql` belongs to `httpapi`: the loaders of the
  [team check](/server/authentication/#teams-and-roles).
- `activity.sql` belongs to `activity`, and other packages record activities
  through `activity.Recorder`, never with its queries.

A package reads other domains' tables with SQL in its own file: the challenge
list counts `challenge_participants`, and the agent inbox reads `messages`.

## Transactions

`d.InTx` runs a function in a transaction with `store.Queries` bound to it. It
commits when the function returns nil, and rolls back when it returns an error
or panics, then re-raises the panic. Events are published only after it
returns nil ([Publishing](/server/realtime/#publishing)). `InTxRaw` also
hands over the `pgx.Tx` for raw SQL and advisory locks, and `db.InTxOptions`
takes the isolation level.

- Inside the function, use the `store.Queries` it is given. `d.Queries` is
  bound to the pool, so its queries run outside the transaction.
- Lock the rows a rule depends on before you check it, with
  `SELECT … FOR UPDATE` or, for a message's `seq`, the row lock of the
  `UPDATE` that takes it. Two requests that both check first and lock later
  can both pass.
- To abort, return an error of your own and turn it into a problem after the
  call. `team.updateMember` locks the members' rows, re-checks the rule under
  the lock, and returns `errLastOwner`, which becomes `409 last-owner`.

Writes to a challenge's collaboration state go through `workspace.InTx`
instead, because a merge can move the challenge to another workspace between
loading it and writing. It locks the workspace's primary, checks under the
lock that the challenge still belongs to it, and otherwise rolls back,
reloads, and tries again, up to 8 times, so its function must be safe to run
more than once:

| Mode             | Lock                                                          | Used by                                        |
| ---------------- | ------------------------------------------------------------- | ---------------------------------------------- |
| `Read`           | The primary `FOR KEY SHARE`: merges wait, other writes don't  | Inbox polls and acknowledgements               |
| `Write`          | The primary `FOR NO KEY UPDATE`                               | Messages, participation changes, uploads       |
| `WriteChallenge` | The challenge and its primary `FOR NO KEY UPDATE`, in ID order | Changes to one challenge that also touch its workspace, such as a status or a flag's outcome |

`workspace.ReadSnapshot` runs a read in one read-only `REPEATABLE READ`
transaction, so a page of messages, `latest_seq` and `workspace_epoch` agree.

`d.Authz.Challenge` loads both sides of a challenge into its scope:
`scope.Challenge` is the challenge the request names, for its own data, such
as its points, status and provider files; `scope.WorkspaceID()` is the
primary, which holds the timeline, participants, receipts and `last_*` times.
Only `workspace` and the queries resolve `COALESCE(merged_into_id, id)`; a
handler never does.

### Lock order

Locks are taken in one order, so transactions can't deadlock:

1. Challenge rows first. A transaction that locks several, such as a merge or
   a sync's apply, locks them in ascending ID order.
2. Then participations, messages, receipts and everything else.

A challenge's `merged_into_id` changes only while its primary is locked
`FOR UPDATE`, so once a transaction holds any lock on the primary, the
workspace can't change until it commits.

A merge locks both primaries `FOR UPDATE`, and the challenges already merged
into the source `FOR NO KEY UPDATE`, all in ID order. The members get the
weaker lock so that inserts referencing them aren't blocked: a foreign-key
check takes `FOR KEY SHARE`, which conflicts only with `FOR UPDATE`. The
merge decides what to lock from reads made before it holds the locks, so
it checks them again under the locks and starts over when they changed. An
unmerge locks the primary `FOR UPDATE` and the member `FOR NO KEY UPDATE`.

### Advisory locks

| Key                                   | Scope       | Held by                                                                                   |
| ------------------------------------- | ----------- | ----------------------------------------------------------------------------------------- |
| goose's own                           | Session     | The migrator ([Migrations](/database/migrations/#how-the-server-applies-them))            |
| `4172930125`                          | Transaction | Every registration, so only one creates the workspace ([The workspace](/server/authentication/#the-workspace)) |
| `(0x53594e43, hash of the competition)` | Session   | A sync run ([When a sync runs](/server/sync/#when-a-sync-runs))                           |
| `7243918266`                          | Session     | Tests, while they build the template database                                             |

The sync lock takes two keys, so it never collides with the single keys of
the others.

## Errors

`db.IsNoRows` says a `:one` query found nothing. `IsUniqueViolation`,
`IsForeignKeyViolation` and `IsCheckViolation` take an optional constraint
name, so a handler can turn a known constraint into its problem, such as a
taken email into `409 email-taken`.

## Times are UTC

The pool scans every `timestamptz` in UTC, so the API's JSON timestamps are
RFC 3339 in UTC, ending in `Z`.

## Test databases

`testutil.New` gives each test its own database. The first test of a
migration set builds a template, `centrum_tmpl_<hash of the migrations>`,
under an advisory lock, so parallel test processes share one; every test then
clones it with `CREATE DATABASE … TEMPLATE` and drops the clone when it ends.
A change to any migration makes a new template.

The tests need `CENTRUM_TEST_DATABASE_URL`, an admin connection that may
create databases, and skip without it; `mise run test` sets it to the
development Postgres. `mise run db:clean` drops leftover test and template
databases.

A test that uses `testutil` lives in an external test package, such as
`package message_test`: `testutil` imports the server, which imports every
domain, so a test inside a domain's package would be an import cycle.
