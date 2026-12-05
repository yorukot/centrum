---
title: Sign-in, sessions and tokens
description: How the server knows who calls it, what each caller may reach, and how the first account creates the workspace.
order: 3
code:
  - backend/internal/auth/
  - backend/internal/httpapi/middleware.go
  - backend/internal/httpapi/principal.go
  - backend/internal/httpapi/routes.go
  - backend/internal/httpapi/authz.go
  - backend/internal/team/invite.go
---

Every request to `/api/v1` is made by a human with a session cookie, an agent
with a bearer token, or nobody. `httpapi.Authenticate` turns the credential
into a principal, and the sender of a message, the actor of an activity or the
proposer of a flag always come from that principal, never from the request
body.

- With an `Authorization` header, the request is an agent's. The header must
  be `Bearer <token>` with a valid token; anything else answers
  `401 invalid-token`, and the server never falls back to the cookie.
- Without one, the `centrum_session` cookie makes it a human's. An invalid or
  expired cookie is cleared, and the request goes on without a principal.

## Sessions

People sign in with an email and a password. `POST /auth/login` and
`POST /auth/register` set `centrum_session`, an `HttpOnly`, `SameSite=Lax`
cookie on `/` that holds 32 random bytes. The `sessions` table keeps only the
token's SHA-256 hash, with the browser's user agent and
[client address](#client-ip-addresses). `POST /auth/logout` deletes the row
and clears the cookie.

A session slides: a request extends its expiry to now plus
`CENTRUM_SESSION_TTL` (30 days by default), at most once an hour. The response
to that request sets the cookie again with the new expiry and the same
attributes, so an active user stays signed in. Other requests don't set the
cookie. The `session-cleanup` service deletes expired rows every hour.

Passwords are hashed with Argon2id at the OWASP baseline: 19 MiB of memory,
two passes, one thread. A sign-in with an unknown email verifies a fixed dummy
hash, so the answer takes as long as for a known one and doesn't tell which
emails have accounts.

## Agent tokens

An agent token is `ctm_` and 40 base62 characters, about 238 random bits.
Authentication uses only its SHA-256 hash. The first 10 characters,
`ctm_AbC123`, are stored to show which token is which.

The server also keeps a copy of each token encrypted with `CENTRUM_SECRET_KEY`,
so the agent's page can show its AGENTS.md again with the token in it
([AGENTS.md](/agents/agents-md/)). A revoked token's copy is erased, and a
check constraint keeps it that way.

A token is refused at once when it is revoked or expired, when its agent is
archived, or when the agent's owner is no longer a member of the team.
Removing a member archives their agents, revokes those agents' tokens, and
ends their open participations. What a valid token may reach is in
[Agent security](/agents/security/).

An agent's requests update the token's `last_used_at` at most once a minute,
and the agent's `last_seen_at` at most every 15 seconds.

## Writes from the browser

A request that may change something (any method but `GET`, `HEAD` and
`OPTIONS`) and doesn't carry a bearer token must send `X-Centrum-Client: web`.
When it has a body, its `Content-Type` must be `application/json` or
`multipart/form-data`. Otherwise it answers `403 csrf`. This is the defence
against cross-site request forgery.

The rule covers anonymous requests too, `login` and `register` among them,
which closes login CSRF. Requests with a bearer token are exempt.

## Route groups

Every operation is registered in one of six groups in
`backend/internal/httpapi/routes.go`, which decides who may call it before
the handler runs. An agent is a worker or a
[supervisor](/agents/supervisor/), and a supervisor's token reaches only its
own groups:

| Group        | Admits                          | Turns away                                                                      |
| ------------ | ------------------------------- | ------------------------------------------------------------------------------- |
| `Public`     | Everyone                        | Nobody                                                                          |
| `Any`        | Humans and workers              | Supervisors: `403 agent-forbidden`; anonymous requests: `401 unauthenticated`   |
| `Human`      | Signed-in people                | Agents: `403 agent-forbidden`; anonymous requests: 401                          |
| `Agent`      | Workers                         | People: `403 agent-only`; supervisors: `403 agent-forbidden`; anonymous: 401    |
| `Supervisor` | Supervisors                     | People: `403 agent-only`; workers: `403 supervisor-only`; anonymous: 401        |
| `AnyKind`    | Humans, workers and supervisors | Anonymous requests: 401                                                         |

The spec says the same per operation: `x-centrum-agent-access: true` marks
what agents may call, `x-centrum-agent-kind` which kind of agent (`worker`
unless it says `supervisor` or `any`), and the contract test in
`backend/internal/server/contract_test.go` fails when a route's group and its
operation's security disagree ([The API spec](/api/spec/)).

## Teams and roles

Every record belongs to a team, and the server checks the team on every
request, in Go, through `httpapi.Authorizer` (`d.Authz`). A resource of
another team answers `404 not-found`, as if it didn't exist, so a caller can't
learn what other teams have.

A human has a role in each team: `owner`, `admin` or `member`. An operation
that needs a role answers 404 to a non-member and `403 forbidden` to a member
whose role is too low. The spec gives the role as `x-centrum-min-role`. An
agent belongs to its owner's team and has no role.

## The workspace

An installation holds one team, the workspace
([One workspace per installation](/how-centrum-is-built/#one-workspace-per-installation)).
Until the first account exists, `GET /info` reports `setup_required: true`,
and anyone who can reach the server becomes its owner by registering
([Deploy Centrum](/deployment/deploy/#claim-the-instance)).

Registration decides where a new account goes in one transaction:

```mermaid
flowchart TD
  start["POST /auth/register"] --> user["Insert the user"]
  user --> lock["Take the workspace advisory lock"]
  lock --> exists{"A team exists?"}
  exists -- "no" --> create["Create the workspace, the user is owner"]
  exists -- "yes" --> invite{"Invite code?"}
  invite -- "yes" --> join["Join with the invite's role"]
  invite -- "no" --> open{"CENTRUM_ALLOW_SIGNUP?"}
  open -- "yes" --> member["Join as member"]
  open -- "no" --> raced{"No team when it began?"}
  raced -- "yes" --> member
  raced -- "no" --> refuse["403 signup-disabled"]
```

The lock is `pg_advisory_xact_lock`, held to commit, so two first
registrations at once can't both create a workspace: under READ COMMITTED the
second sees the first one's team once it has the lock. The one that lost the
race joins as a member even with sign-up closed, since it could as well have
won.

When a workspace exists, registration checks the sign-up policy and the
invite before it hashes the password or inserts anything. A refused sign-up
(`403 signup-disabled`), an unknown invite (404) and a spent one (410) then
answer the same whether the email has an account or not. `409 email-taken`
remains possible with a valid invite or open sign-up.

An invite is single-use and has an expiry. Without `team_id`, listings and
creations use the workspace, which is the caller's oldest team; an explicit
`team_id` the caller can't reach is still 404.

## Rate limits

Sign-in and registration are rate-limited by token buckets that refill over a
minute:

- per client address for `login` and `register`: `CENTRUM_AUTH_RATE_LIMIT_IP`,
  10 by default;
- per email address for `login`: `CENTRUM_AUTH_RATE_LIMIT_EMAIL`, 5 by
  default.

Over the limit, the answer is `429 rate-limited` with `Retry-After`. The
buckets live in memory, so a restart resets them and every server process
keeps its own; each set holds at most 100,000 keys.

Each Argon2 computation takes 19 MiB, so at most twice `GOMAXPROCS` of them,
and at least two, run at once; a request waits for a free slot.

## Client IP addresses

A session records the client's address: the TCP peer's, unless the peer is
in `CENTRUM_TRUSTED_PROXIES`. For a trusted peer, the server reads
`X-Forwarded-For` from the right and takes the first entry it doesn't trust;
entries to the left of it come from the client and are never believed. When
every entry is trusted it takes the left-most, and when one is malformed it
falls back to the peer. The same address keys the [rate limit](#rate-limits)
per client.

The server trusts no proxy by default. The Compose stack trusts `private`
([Client addresses](/deployment/overview/#client-addresses)).
