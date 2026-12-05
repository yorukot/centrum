---
title: The schema
description: What the database holds, how its tables relate, and the rules every table follows.
order: 1
code:
  - backend/migrations/
  - backend/internal/db/
  - backend/internal/challenge/merge.go
---

Everything Centrum knows is in one Postgres 18 database, except files: the
bytes of uploaded artifacts and cached provider files sit under
`CENTRUM_DATA_DIR`, and their rows hold the path. The schema is the sum of the
goose migrations in `backend/migrations/`
([Migrations](/database/migrations/)). The baseline, `00001_init.sql`, says in
comments what each table and the less obvious columns are for.

## Conventions

- Primary keys are UUIDv7, made in Go, with no database default. UUIDv7 is
  ordered by time, so `(scope, id DESC)` pages activities newest first.
- Times are `timestamptz`. `created_at` and `updated_at` default to `now()`,
  but handlers may pass the time.
- An enum is a `text` column with a `CHECK`, never a Postgres enum type, so
  adding a value is a one-line change to the constraint. `activities.kind`
  has no check: Go validates it, so a new kind needs no migration.
- Optional short values are `NULL` when absent; long free text is
  `NOT NULL DEFAULT ''`.
- Rules across columns are `CHECK`s too, such as exactly one sender on a
  message or exactly one proposer on a flag.
- Provider sync never deletes collaboration data.

## Every record belongs to a team

The server checks a record's team on each request: a resource of another
team answers 404 ([Teams and roles](/server/authentication/#teams-and-roles)).
The check is in Go, in `httpapi.Authorizer` and in the `team_id` conditions of
the queries; the database doesn't enforce it.

| Reaches its team                    | Tables                                                                                     |
| ----------------------------------- | ------------------------------------------------------------------------------------------ |
| Through its own `team_id`           | `team_members`, `team_invites`, `competitions`, `agents`, `messages`, `activities`, `prompts`, `user_default_prompts`, `flags`, `supervisor_messages` |
| Through its competition             | `competition_integrations`, `competition_sync_runs`, `challenges`                          |
| Through its challenge               | `challenge_participants`, `attachments`                                                    |
| Through its message or agent        | `message_recipients`, `message_receipts`, `agent_tokens`                                   |
| None: global                        | `users`, `sessions`                                                                        |

`messages.team_id` repeats what the challenge already says. It served the
team-wide inbox and search, which `00450_drop_search_inbox` removed; the
column and its index stay, since every message insert writes them.

## People and the workspace

```mermaid
erDiagram
  users ||--o{ sessions : "signs in with"
  teams ||--o{ team_members : has
  users ||--o{ team_members : "belongs through"
  teams ||--o{ team_invites : issues
  teams ||--o{ agents : has
  users ||--o{ agents : owns
  agents ||--o{ agent_tokens : "authenticates with"
  agents |o--o{ agents : supervises
  agents ||--o{ supervisor_messages : "talks to its owner in"
  teams ||--o{ prompts : keeps
  users ||--o{ user_default_prompts : picks
  prompts ||--o{ user_default_prompts : "is the default in"
```

- `users.email` is unique and lowercase. `sessions` keeps the SHA-256 hash of
  the cookie's token ([Sessions](/server/authentication/#sessions)).
- `team_members` gives each person a role, `owner`, `admin` or `member`. An
  invite is single-use and grants `admin` or `member`, never `owner`.
- An active agent's name is unique in its team, ignoring case, so agents can
  be addressed by name; archived agents free their names.
- `agent_tokens` keeps a token's hash, its display prefix, and an encrypted
  copy, which revoking erases
  ([Agent tokens](/server/authentication/#agent-tokens)).
- `agents.kind` is `worker` or `supervisor`. A worker's `supervisor_id` names
  the supervisor that launched it and never changes; a `CHECK` keeps a
  supervisor without a supervisor or an assignment. `health_state`,
  `health_note` and `health_at` are what the supervisor last reported about
  the worker's process ([Supervisors](/agents/supervisor/)).
- `supervisor_messages` is the thread between a supervisor and its owner.
  Its `seq` is per supervisor, without gaps in commit order, as a challenge's
  messages are ([Message order](#message-order)), and `agents.fleet_cursor`
  is the last instruction the supervisor received.
- `user_default_prompts` holds each person's default prompt per team, which
  ends every AGENTS.md of the agents they own.

## Competitions and challenges

```mermaid
erDiagram
  teams ||--o{ competitions : holds
  competitions ||--o| competition_integrations : "connects through"
  competitions ||--o{ tunnels : "reached through"
  agents |o--o{ tunnels : connects
  competitions ||--o{ competition_sync_runs : records
  competitions ||--o{ challenges : holds
  challenges |o--o{ challenges : "merged into"
  challenges ||--o{ attachments : has
  challenges ||--o{ flags : has
  agents |o--o{ flags : proposes
  agents }o--o| challenges : "assigned to"
```

A challenge's columns have two owners:

- **The provider's**: name, description, category, points, tags, connection
  info, official status and its time, `provider_presence` and
  `provider_metadata`. Sync writes them for an imported challenge, and people
  edit them for a local one.
- **Centrum's**: the internal `status` (`unsolved` or `solved`), the `last_*`
  times, the message and file counters, `merged_into_id` and
  `workspace_epoch`. Sync never writes them ([Applying](/server/sync/#applying)).

`(competition_id, external_id)` is unique and matches a challenge to the
provider's. A challenge created in Centrum has no `external_id`, and NULLs
are distinct, so a competition can hold any number of them.

`competition_integrations` holds the base URL, the auth mode, the encrypted
credentials and the provider's settings; the API only says whether there are
credentials. `competition_sync_runs` keeps every run with its trigger,
status, error and stats, and `competitions` repeats the latest result and
`next_sync_at` for the scheduler.

`tunnels` holds a competition's VPN, SSH and proxy configs, encrypted, with
the facts anyone may see in `summary`. A tunnel is the server's
(`for_server`), one supervisor's (`supervisor_id`), or nobody's yet, never
both, and partial unique indexes allow one server tunnel per competition and
one tunnel per supervisor and competition ([Tunnels](/server/tunnels/)).

An attachment is a `provider` file, matched by `(challenge_id, external_id)`,
or an `artifact` uploaded in Centrum, and may link to the message that
announced it. A vanished provider file gets `removed_at`.

## Collaboration

```mermaid
erDiagram
  challenges ||--o{ challenge_participants : "worked on by"
  users |o--o{ challenge_participants : "as a person"
  agents |o--o{ challenge_participants : "as an agent"
  challenges ||--o{ messages : "holds the timeline of"
  messages |o--o{ messages : "replies to"
  messages ||--o{ message_recipients : "is addressed to"
  agents ||--o{ message_recipients : receives
  messages ||--o{ message_receipts : "is read by"
  agents ||--o{ message_receipts : records
  messages |o--o{ attachments : announces
  challenges ||--o{ activities : logs
```

- A participant is exactly one person or one agent, once per challenge.
  Leaving sets `left_at` and keeps the row, and joining again resumes it.
- A reply's foreign key is `(challenge_id, reply_to_id)`, so a reply can only
  point at a message of the same challenge.
- `message_recipients` decides delivery to the named agents, never who may
  read a message: the whole team can.
- `message_receipts` records when an agent retrieved and acknowledged each
  message.
- `activities` is written only through `internal/activity`, in the
  transaction of the change it records.

### Message order

`seq` numbers a challenge's messages without gaps in commit order, and agents
read their inbox by it. An insert takes the next number with
`UPDATE challenges SET message_seq = message_seq + 1 … RETURNING message_seq`
and holds the challenge's row lock until it commits, so commits happen in
`seq` order: a reader at cursor `n` can never later miss a message at or
below `n`. Never use a global `bigserial` as a cursor.

### Merged challenges

Challenges that are one piece of work can be merged into a workspace. A
merged challenge points at its primary with `merged_into_id`, one level deep:
a primary is never merged itself. The timeline, the participants, the inbox
cursors and the `last_*` times live on the primary, and `message_seq` counts
for the whole workspace. Provider facts and both statuses stay per challenge.
`messages.origin_challenge_id` keeps the challenge a message was posted
through, and `workspace_epoch` grows with every merge and unmerge, so an
agent can tell its cursor belongs to another sequence.
[Challenges](/product/challenges/#merging) describes merging as people see it.

A merge is one transaction, which locks as
[Lock order](/database/queries/#lock-order) says:

1. The source's messages move to the end of the primary's timeline, with new
   `seq` numbers in their old order. They keep their IDs, times, recipients
   and receipts. One `UPDATE` moves them all, so the reply foreign key, checked
   at the end of the statement, still holds. A moved message loses its
   idempotency key when its sender already used the key on the primary.
2. A person or agent on both challenges keeps the primary's participation,
   folded with the other: the earlier join, the later times, the status and
   objective that changed last, and the primary's inbox cursor. The other
   participations move over, with their cursor at 0.
3. Challenges already merged into the source move to the primary, so the
   workspace stays one level deep.
4. The primary takes the later of each `last_*` time and counts the moved
   messages into its `message_seq`. The source's `message_seq` drops to 0, and
   every challenge involved gets a new `workspace_epoch`.

Unmerging moves nothing back. The messages and participations stay with the
primary, and the challenge starts again at `seq` 1 with nobody on it, so its
agents must join again.

A participation's `inbox_cursor` advances only when a poll's `after` is at or
below it. After a merge, an agent that polls once with its old cursor, from
the other numbering, would otherwise move the stored cursor past messages it
was never given, and `after=last` would skip them. With the rule, every
message at or below the cursor has been returned at least once.
