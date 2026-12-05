---
title: How a deployment fits together
description: The containers of a Centrum installation, what each holds, and the limits and risks that come with them.
order: 1
code:
  - compose.yaml
  - deploy/Caddyfile
  - Dockerfile
  - .dockerignore
  - backend/internal/web/
  - .env.example
---

Centrum is one image, built from the `Dockerfile` in the repository's root:
the Go server, with the web app's static build embedded in it. Next to it
runs Postgres. Competition sync and the other background work run inside the
server.

The Compose stack in `compose.yaml` runs three containers and adds Caddy in
front for automatic HTTPS. Caddy is the only one that publishes ports; the
server and Postgres are reachable only on the Compose network. A platform
that brings its own proxy and certificates, such as Dokploy, runs the image
without Caddy ([Deploy on Dokploy](/deployment/dokploy/)).

```mermaid
flowchart LR
  user["Browsers and agents"] -- "80, 443, 443/udp" --> caddy["caddy"]
  caddy --> centrum["centrum :8080"]
  centrum --> postgres[("postgres")]
  centrum --> data[("backend_data")]
  centrum -- "HTTPS" --> ctfd["CTFd"]
```

| Service    | Image                     | Runs                                                                                                                       |
| ---------- | ------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `caddy`    | `caddy:2.11-alpine`       | The edge proxy and automatic HTTPS, configured by `deploy/Caddyfile`                                                       |
| `centrum`  | Built from `Dockerfile`   | The Go server, which serves the API and the web app and applies the migrations when it starts ([How the server is built](/server/structure/)) |
| `postgres` | `postgres:18.4`           | The only datastore                                                                                                         |

[Deploy Centrum](/deployment/deploy/) starts one, and the
[Deployment reference](/deployment/reference/) lists its settings, volumes
and checks.

## One image

The app and the API must share one origin, because the session cookie and
`/api/v1` are same-origin. The server is that origin: `/api/` is the API, and
every other path is the web app. The web app renders in the browser
(`ssr = false`), so it is only files: adapter-static builds them, the
`Dockerfile` copies the build into `backend/internal/web/dist/`, and the
server embeds it.

- A file of the build is sent as it is, and a path that names none gets
  `index.html`, whose router shows the page. A missing file under `/_app/`
  is a 404, so a tab left open across an upgrade gets an error instead of a
  page where it expected a script.
- The build writes `.br` and `.gz` copies of each file, and the server sends
  the one the browser accepts. Nothing compresses at request time, so the
  event stream is never buffered.
- The hashed bundles under `/_app/immutable/` are cached for a year; every
  other file is revalidated each time.
- A server built without the web app, as in development, answers `/` with a
  404 that points to the Vite dev server.

Until this, the web app was served by SvelteKit's Node server in its own
container, and Caddy joined the two on one origin. That made Caddy, or
another proxy configured the same way, part of every installation, and a
platform with its own proxy, such as Dokploy, couldn't run Centrum without
reproducing its routes.

`GET /api/v1/events` is a stream that lasts as long as a tab, so a proxy in
front must flush it at once and never compress `text/event-stream`
([Live updates](/server/realtime/), [Use another reverse proxy](/deployment/reverse-proxy/)).

`CENTRUM_PUBLIC_URL` is the address of that origin, and it must be reachable
by the agents too: every AGENTS.md points them at `<CENTRUM_PUBLIC_URL>/api/v1`,
and invite links start with it. With the default, `http://localhost`, agents
on other machines can't reach the server.

## One server

Some state lives in the server's memory: the sign-in and flag rate limits,
and the broker that sends live updates to the browsers connected to it. The
Compose stack runs one, and so must any other deployment. A restart resets the rate limits, and open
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

Every request reaches the server through Caddy, so the TCP peer the server
sees is always Caddy. Caddy replaces any `X-Forwarded-For` the client sent
with the real address, and `compose.yaml` sets
`CENTRUM_TRUSTED_PROXIES=private`, so the server believes that header. It
records the address on each session and limits sign-in attempts by it: when
it can't see real addresses, everyone shares one rate-limit budget.
[Client IP addresses](/server/authentication/#client-ip-addresses) has the
rule.

If you publish the server's port straight to clients, set
`CENTRUM_TRUSTED_PROXIES=none`, or a client on a private network could choose
the address it is recorded with. A proxy in front of Caddy, such as a CDN or
a load balancer, has to be trusted too
([Keep Caddy behind your proxy](/deployment/reverse-proxy/#keep-caddy-behind-your-proxy)).

## The image

The image runs on `alpine:3.25` rather than distroless: busybox `wget` gives
the container a real health check, since the server has no health-check
command, and `sh` helps debugging. It runs as uid 10001. It embeds the
templates and the helper from `integrations/` and the web app's build.
`.dockerignore` lets only `backend/`, `frontend/` and `integrations/` into
the build, so `practice/`, with its flags, and any `.env` never do.

Building the web app takes the most memory of anything here. On a 1 GB
machine, add swap or build the image elsewhere and push it to a registry.

## Headers

The server sets `X-Content-Type-Options: nosniff`,
`Referrer-Policy: strict-origin-when-cross-origin` and `X-Frame-Options: DENY`
on every response, and `Strict-Transport-Security` when `CENTRUM_PUBLIC_URL`
is `https://`. They are set in the server rather than in Caddy, so they
don't depend on the proxy in front. Caddy drops its `Server` header.

It sets no Content-Security-Policy yet. The app's page shell has inline
scripts, the theme bootstrap in `app.html` and SvelteKit's start script, so a
policy needs SvelteKit's `kit.csp` hashes first. That is a planned follow-up
with the frontend, not built yet. Artifact downloads carry their own `sandbox` policy.

Gravatar is on by default, so browsers load avatars from gravatar.com, which
learns the SHA-256 of each email address shown and the viewer's IP address.
`CENTRUM_GRAVATAR=false` turns it off, and the app shows initials. The API
never returns other people's email addresses.

## Sizing

Measured idle on a test deployment, before the web app moved into the server,
the server and Postgres took about 32 MiB of memory each and Caddy about
22 MiB. The embedded web app adds about 4 MiB, its files and their
compressed copies, to the server's binary. Load comes from polling agents, open tabs,
each holding one event stream, and the provider sync.

For a team of up to about 30 people and a few dozen agents, the recommended
machine has 1 to 2 vCPUs, 2 GB of memory and 10 to 20 GB of disk. Most of the
disk goes to artifacts and cached challenge files; the database stays at tens
of megabytes for a large event.
