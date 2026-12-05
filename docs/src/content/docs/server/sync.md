---
title: Competition sync
description: How the server imports a competition from CTFd and keeps it current, and what a sync may and may not change.
order: 5
code:
  - backend/internal/competition/sync/
  - backend/internal/competition/provider/
  - backend/internal/integration/
  - backend/internal/secret/
  - backend/internal/competition/overview.go
---

A competition is imported from a provider, CTFd for now, or created by hand.
An imported one keeps its challenges, points, files and official solves in
step with the CTF by syncing: the server fetches a snapshot from the provider
and applies it in one transaction. Sync owns only what came from the
provider. The team's work, such as internal status, participants, messages,
activity and artifacts, is never touched by a sync, and nothing is deleted.

```mermaid
flowchart TD
  due["Due, triggered, or created"] --> lock{"Competition lock free?"}
  lock -- "no" --> busy["Skip, or 409 sync-in-progress"]
  lock -- "yes" --> run["Record a running run"]
  run --> fetch["Fetch the snapshot, outside any transaction"]
  fetch -- "fatal error or timeout" --> failed["Run failed: challenges untouched, back off"]
  fetch --> apply["Apply in one transaction, finish the run"]
  apply -- "error" --> failed
  apply -- "commit" --> events["Publish events and sync.completed"]
  failed --> done["Release the lock"]
  events --> done
```

## Providers

An adapter implements `provider.CompetitionProvider` in
`backend/internal/competition/provider/`: competition info, the challenge
listing, one challenge's details, the team's solves, and a file. Adapters
register in a map from kind to factory at compile time, and nothing outside
the competition packages sees provider-specific types. There is no plugin
runtime: an adapter compiled in is enough, and a new provider changes nothing
outside the competition packages. Two kinds exist:

- `ctfd`, in `provider/ctfd/`.
- `manual`, which does nothing. A manual competition is never synced, and a
  sync request answers `409 not-syncable`.

The sync engine sees only the normalised types, so a new provider is a new
adapter.

### Stored credentials

A competition's integration holds the provider's base URL, an auth mode and
the credentials: the team's account on the CTF. They are sealed as JSON with
AES-256-GCM under `CENTRUM_SECRET_KEY`, with the competition's ID as
associated data, so a ciphertext copied to another row doesn't open. The API
only says whether there are any, as `has_credentials`.

When the key changes, stored credentials can't be opened, and syncs fail with
"the stored provider credentials cannot be decrypted (CENTRUM_SECRET_KEY
changed); enter them again" ([The secret key](/deployment/overview/#the-secret-key)).

`PUT /competitions/{competitionId}/integration` needs an `admin` or `owner`,
because the stored credentials are the team's account on the provider, and
this decides where requests carrying them go. It verifies the new settings
against the provider within 20 seconds, seals them, stores them, and
schedules a sync at once. Credentials left out of the request are kept only
when the new base URL has the same origin (scheme, host and port) and the
same auth mode; otherwise it answers 422 on `credentials` before anything is
sent, so stored secrets never reach a new host.

The other writes stay member-level, since they can't send credentials
anywhere: turning the scheduled sync on or off, its interval, and starting a
sync. Archiving a competition needs an admin.

### CTFd

The CTFd adapter reads `/api/v1/challenges`, `/api/v1/challenges/{id}`,
`/api/v1/teams/me` and the team's solves, falling back to the `users`
endpoints in user mode. CTFd documents its API at
[docs.ctfd.io](https://docs.ctfd.io/docs/api/redoc/), and its challenge
endpoints are in CTFd's source, `CTFd/api/v1/challenges.py`. The adapter
signs in one of four ways:

| Auth mode  | How                                                                                                  |
| ---------- | ---------------------------------------------------------------------------------------------------- |
| `token`    | `Authorization: Token …`. CTFd honours it only with `Content-Type: application/json`, which every request sends |
| `session`  | A session cookie pasted from the browser                                                             |
| `password` | A form login: get `/login`, read its nonce, post the form. On an auth failure it signs in again once |
| `none`     | Anonymous. CTFd shows no solves, so official status stays as it was                                  |

The adapter makes at most 10 requests a second and gives each 30 seconds. It
tries a request up to three times: after a `429` it waits for `Retry-After`
when that is 10 seconds or less, and returns a longer wait to the engine; an
unreachable server or a 5xx is tried again after a short pause. A redirect to
`/login` or `/setup` is reported as an error, not followed.

Credentials stay on the provider's origin. The cookie jar sends cookies only
to it, and a redirect to another host loses `Authorization` and `Cookie`.
Redirects may still lead to other public hosts, such as the storage behind
CTFd's files. A file URL must be relative or on the provider's origin: others
are skipped at sync and refused at download.

## The network guard

A provider's base URL comes from a user, and the server connects to it, so
every provider connection is checked against server-side request forgery.
The API, the form login, files and every redirect pass `provider.Network`,
which runs in the dialer's `Control` hook on the resolved address of each
connection. Checking at connect time defeats DNS rebinding.

It refuses loopback, private (RFC 1918 and IPv6 ULA), link-local,
`169.254.169.254` among them, CGNAT `100.64.0.0/10`, unspecified, multicast,
and the other reserved ranges. A NAT64 address is checked by the IPv4 address
inside it. A refused connection isn't retried, and the error says "the
provider address is not public". Provider clients ignore `HTTPS_PROXY`,
since through a proxy the check would see only the proxy.

A competition with a server [tunnel](/server/tunnels/) dials through it
(`provider.Config.Dial`). The guard still checks the tunnel's endpoint and
every address dialled outside the tunnel; addresses inside it skip the
guard, since they are the organizer's network
([The guard](/server/tunnels/#the-guard)).

`CENTRUM_PROVIDER_ALLOW_PRIVATE=true` turns the check off, and
`CENTRUM_PROVIDER_ALLOWED_NETWORKS` lets chosen networks through
([Configuration](/server/configuration/#providers-and-limits)).
`mise run dev:server` allows private addresses unless told otherwise. Tests
allow them too, because the fake CTFd listens on loopback.

## When a sync runs

A sync starts in one of three ways:

- **Scheduled.** The `competition-sync` service ticks every 5 seconds and
  starts the competitions that are due: sync enabled, not archived, not
  manual, and `next_sync_at` passed or empty. At most 4 runs are in flight.
- **Manual.** `POST /competitions/{competitionId}/sync` starts a run in the
  background and answers 202 with it, whether or not the scheduled sync is
  on. It answers `409 sync-in-progress` while a run holds the competition,
  and 503 while the server shuts down.
- **Initial.** Creating a competition with a verified integration starts the
  import in the background.

A new competition's interval is `CENTRUM_SYNC_INTERVAL`, kept between 15
seconds and a day. After a success the next sync is one interval away. After a
failure the wait doubles with each consecutive failure, up to 30 minutes, and
is never shorter than the provider's `Retry-After`.

Each run holds a Postgres session advisory lock for the competition,
`pg_try_advisory_lock(0x53594e43, hash)`, on its own connection, so a manual
and a scheduled run never overlap, even across processes. Its two keys never
collide with the single-key locks of goose and the test helpers. If the
unlock fails, the connection is closed instead of returning to the pool with
the lock.

A run has 5 minutes. A run still `running` when its process died is marked
failed by the next run, which holds the lock and so knows nobody else is
running it, and by the scheduler at start. Shutdown cancels runs in
progress, which are recorded as failed.

## Fetching

`provider.Fetch` reads the competition and the listing, then every
challenge's details, four at a time, then the solves.

- A locked challenge, hidden until its prerequisites are met, is skipped and
  counted. One imported earlier is left as it was, not marked missing.
- A challenge that answers 404 for its details is dropped from the snapshot.
- Any other failed detail request marks the challenge partial: the listing's
  data is applied, the stored description, connection info and files are
  kept, and the run carries a warning.
- When the provider can't list solves, the listing's solved flags are used if
  every entry has one. Otherwise official status stays as it was.

An authentication failure, a rate limit, an unreachable provider, a failed
listing or a timeout fails the whole run, and nothing is applied.

## Applying

The apply transaction writes the snapshot and finishes the run, so a run is
all or nothing. It first locks the competition's provider challenges in ID
order, the same order merging uses, so the two can't deadlock.

- A challenge is matched by `(competition_id, external_id)`, and only the
  provider-owned columns are written. Sync never changes `merged_into_id`.
- A challenge missing from a successful listing gets
  `provider_presence = 'missing'` and a `challenge.missing` activity, and
  comes back as `present` when it reappears.
- Files are matched the same way: new ones are added, changed URLs refreshed,
  and vanished ones marked removed.
- Changes worth telling the team are recorded as system activities: a new
  challenge, new points, description, connection info or files, a new name,
  category or tags, and an official solve.

### Official solves

A solve on the CTF sets `official_status` and `official_solved_at`, never the
team's internal status. Solves already there at the initial import are
recorded but not announced. A challenge newly solved on the CTF dismisses its
open flags ([Flag submission](/server/flags/)).

A flag submitted through Centrum can solve a challenge while a sync is
fetching. A snapshot that doesn't list a solve still keeps it when the
recorded solve is at or after the moment its fetch began; the next sync sees
the solve. A solve older than the fetch, and missing from it, was undone on
the CTF, and is reset without an activity.

### Events

After the commit the run publishes `flag.updated` for the flags its solves
dismissed, a `challenge.created`, `challenge.updated` or `attachment.created`
event per change, then `sync.completed`. When there would be more than 100
challenge and file events, it publishes only the flag events and
`sync.completed`, and the app refetches ([Live updates](/server/realtime/)).

## Errors

A provider error has a kind: `auth`, `forbidden`, `rate_limited`,
`not_found`, `unreachable`, `bad_response` or `unsupported`. Its `Message`
is written by the adapter and is all users see. The provider's own text, a
body excerpt or a redirect target goes to `Detail`, which only the server log
shows.

A failed run stores its message on the run and on the competition,
`last_sync_error`, and leaves `last_successful_sync_at` alone. A run's
`stats` count what it created, updated, restored and marked missing, the
locked challenges and the detail errors.

## The adapter cache

`integration.Open` builds an adapter and caches it by competition, the
integration's `updated_at`, and the server tunnel's ID and `updated_at`, up
to 256 of them, so the sync engine and file downloads share one session with
the provider and one connection through the tunnel. Changing the integration
or the tunnel starts a new adapter; an entry dropped closes its tunnel
([Lifecycle](/server/tunnels/#lifecycle)). Archiving a competition drops its
entry.

Provider files are downloaded through the server and cached under
`CENTRUM_DATA_DIR/provider-cache/`, so agents never need the CTF's
credentials. An expired signed URL is refreshed from the challenge's details.
