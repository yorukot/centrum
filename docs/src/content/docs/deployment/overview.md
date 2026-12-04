---
title: How a deployment fits together
description: The four containers of a Centrum installation, what each holds, and the limits and risks that come with them.
order: 1
code:
  - compose.yaml
  - deploy/Caddyfile
  - backend/Dockerfile
  - frontend/Dockerfile
  - .env.example
---

An installation is four containers that Docker Compose runs from
`compose.yaml` in the repository's root. Caddy is the only one that publishes
ports; the backend, the frontend and Postgres are reachable only on the
Compose network. Competition sync and the other background work run inside
the backend.

```mermaid
flowchart LR
  user["Browsers and agents"] -- "80, 443, 443/udp" --> caddy["caddy"]
  caddy -- "/api/*" --> backend["backend :8080"]
  caddy -- "everything else" --> frontend["frontend :3000"]
  backend --> postgres[("postgres")]
  backend --> data[("backend_data")]
  backend -- "HTTPS" --> ctfd["CTFd"]
```

| Service    | Image                                      | Runs                                                                                     |
| ---------- | ------------------------------------------ | ---------------------------------------------------------------------------------------- |
| `caddy`    | `caddy:2.11-alpine`                        | The edge proxy and automatic HTTPS, configured by `deploy/Caddyfile`                     |
| `backend`  | Built from `backend/Dockerfile`            | The Go server, which applies the migrations when it starts ([How the server is built](/server/structure/)) |
| `frontend` | Built from `frontend/Dockerfile`           | SvelteKit's Node server, which serves the app's page shell and assets                     |
| `postgres` | `postgres:18.4`                            | The only datastore                                                                       |

[Deploy Centrum](/deployment/deploy/) starts one, and the
[Deployment reference](/deployment/reference/) lists its settings, volumes
and checks.

## One origin

The app and the API must share one origin, because the session cookie and
`/api/v1` are same-origin. Caddy puts them together: `/api/*` goes to the
backend, the rest to the frontend, which doesn't proxy `/api` itself.
`GET /api/v1/events` is a stream that lasts as long as a tab, so Caddy flushes
`/api/*` at once and never compresses `text/event-stream`
([Live updates](/server/realtime/)). Another proxy in front, or in Caddy's
place, needs the same ([Use another reverse proxy](/deployment/reverse-proxy/)).

`CENTRUM_PUBLIC_URL` is the address of that origin, and it must be reachable
by the agents too: every AGENTS.md points them at `<CENTRUM_PUBLIC_URL>/api/v1`,
and invite links start with it. With the default, `http://localhost`, agents
on other machines can't reach the server. The frontend gets the same address
as its `ORIGIN`.

## One backend

Some state lives in the backend's memory: the sign-in and flag rate limits,
and the broker that sends live updates to the browsers connected to it. The
Compose stack runs one backend. A restart resets the rate limits, and open
tabs reconnect and refetch.

## The secret key

`CENTRUM_SECRET_KEY` encrypts two things with AES-256-GCM: each competition's
provider credentials (CTFd tokens, session cookies and passwords), and a copy
of each active agent token, which the agent's page shows in its AGENTS.md.
Signing in doesn't need the key: sessions and agent tokens are checked by
their SHA-256 hashes. Compose refuses to start without it, and so does the
server in production.

There is no command to rotate the key. When it changes or is lost:

- Every sync of a CTFd competition fails with "the stored provider
  credentials cannot be decrypted (CENTRUM_SECRET_KEY changed); enter them
  again", until someone enters the credentials again in Settings, then
  Integrations.
- Agent tokens keep working, but each agent's page shows its AGENTS.md without
  credentials until its token is rotated.
- Manual competitions and all collaboration data are unaffected.

Rotating the key on purpose is the same: set the new key, restart, and enter
the credentials again. Keep the key with the backups, but apart from them: a
dump without the key loses the encrypted values, and a dump stored with the
key exposes them ([Back up and restore](/deployment/backups/)).

## The setup window

Until the first account exists, anyone who can reach the instance can
register and becomes the workspace's owner. `GET /api/v1/info` reports
`setup_required: true` until then. Register at once after the first start, or
keep the instance private until you have: bind it to loopback or put it
behind a firewall ([Claim the instance](/deployment/deploy/#claim-the-instance)).

## Client addresses

Every request reaches the backend through Caddy, so the TCP peer the backend
sees is always Caddy. Caddy replaces any `X-Forwarded-For` the client sent
with the real address, and `compose.yaml` sets
`CENTRUM_TRUSTED_PROXIES=private`, so the backend believes that header. It
records the address on each session and limits sign-in attempts by it: when
it can't see real addresses, everyone shares one rate-limit budget.
[Client IP addresses](/server/authentication/#client-ip-addresses) has the
rule.

If you publish the backend's port straight to clients, set
`CENTRUM_TRUSTED_PROXIES=none`, or a client on a private network could choose
the address it is recorded with. A proxy in front of Caddy, such as a CDN or
a load balancer, has to be trusted too
([Keep Caddy behind your proxy](/deployment/reverse-proxy/#keep-caddy-behind-your-proxy)).

## Images

The backend image runs on `alpine:3.25` rather than distroless: busybox
`wget` gives the container a real health check, since the server has no
health-check command, and `sh` helps debugging. It runs as uid 10001, and
embeds `integrations/AGENTS.md.tmpl`, which Compose passes as a second build
context. The frontend image runs `node:26-alpine` as `node`, uid 1000.

Building the frontend image takes the most memory of anything here. On a
1 GB machine, add swap or build the images elsewhere and push them to a
registry.

## Headers

Caddy sets `X-Content-Type-Options: nosniff`,
`Referrer-Policy: strict-origin-when-cross-origin`, `X-Frame-Options: DENY`,
and `Strict-Transport-Security` only on HTTPS, and drops `Server`.

It sets no Content-Security-Policy yet. The app's page shell has inline
scripts, the theme bootstrap in `app.html` and SvelteKit's start script, so a
policy needs SvelteKit's `kit.csp` hashes first. That is a planned follow-up
with the frontend, not built yet. Artifact downloads carry their own `sandbox` policy.

Gravatar is on by default, so browsers load avatars from gravatar.com, which
learns the SHA-256 of each email address shown and the viewer's IP address.
`CENTRUM_GRAVATAR=false` turns it off, and the app shows initials. The API
never returns other people's email addresses.

## Sizing

Measured idle on a test deployment, the four containers take about 110 MiB of
memory together: the backend and Postgres about 32 MiB each, Caddy and the
frontend about 22 MiB each. Load comes from polling agents, open tabs,
each holding one event stream, and the provider sync.

For a team of up to about 30 people and a few dozen agents, the recommended
machine has 1 to 2 vCPUs, 2 GB of memory and 10 to 20 GB of disk. Most of the
disk goes to artifacts and cached challenge files; the database stays at tens
of megabytes for a large event.
