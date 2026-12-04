---
title: Deployment reference
description: The Compose stack's settings, volumes, health checks and logs, and the usual causes of a failing deployment.
order: 3
code:
  - compose.yaml
  - .env.example
  - deploy/Caddyfile
---

Compose reads `.env` in the repository's root, and an empty value means the
default. `compose.yaml` passes every server variable on to the backend, except
`CENTRUM_TEST_DATABASE_URL`, which only tests read, and the four it fixes
below. [Configuration](/server/configuration/) explains each of them; this
page has what Compose adds or sets differently.

## Variables only Compose reads

| Variable                 | Default  | Used by        | Meaning                                                                                                                                          |
| ------------------------ | -------- | -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| `CENTRUM_SITE_ADDRESS`   | `:80`    | caddy          | Caddy's site address. `:80` serves plain HTTP for any host name; a domain name turns on automatic HTTPS.                                        |
| `CENTRUM_HTTP_PORT`      | `80`     | caddy          | The host port for HTTP. `127.0.0.1:8081` binds to loopback only; then set `CENTRUM_PUBLIC_URL` too.                                              |
| `CENTRUM_HTTPS_PORT`     | `443`    | caddy          | The host port for HTTPS, on TCP, and HTTP/3, on UDP.                                                                                             |
| `CENTRUM_PROXY_MAX_BODY` | `101MiB` | caddy          | The largest request body on `/api/*`. Keep it a little above `CENTRUM_MAX_UPLOAD_BYTES`, since multipart adds up to 64 KiB. Above it, Caddy answers `413 payload-too-large`. |
| `POSTGRES_PASSWORD`      | `centrum` | postgres, backend | The database password. Applied only when the database volume is created.                                                                    |
| `CENTRUM_VERSION`        | `dev`    | backend build  | The version compiled into the server and reported by `GET /api/v1/info`.                                                                         |

## Values that differ from the server's

| Variable                  | In Compose                                         | Note                                                                                                            |
| ------------------------- | -------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| `CENTRUM_SECRET_KEY`      | Required                                           | Compose stops with "required variable CENTRUM_SECRET_KEY is missing a value"                                    |
| `CENTRUM_PUBLIC_URL`      | `http://localhost:${CENTRUM_HTTP_PORT}`            | The frontend gets it as `ORIGIN` too                                                                            |
| `CENTRUM_TRUSTED_PROXIES` | `private`                                          | Requests reach the backend only through Caddy, on the Compose network ([Client addresses](/deployment/overview/#client-addresses)) |

`compose.yaml` fixes these, and changing them means editing it:

| Variable           | Value                                                                    |
| ------------------ | ------------------------------------------------------------------------ |
| `CENTRUM_ENV`      | `production`                                                             |
| `CENTRUM_ADDR`     | `:8080`                                                                  |
| `DATABASE_URL`     | `postgres://centrum:${POSTGRES_PASSWORD}@postgres:5432/centrum?sslmode=disable` |
| `CENTRUM_DATA_DIR` | `/data`, the `backend_data` volume                                       |

## Volumes

Compose prefixes each volume with the project's name, so `postgres_data` is
`centrum_postgres_data`.

| Volume          | Mounted at                         | Holds                                                                          | Back up                                             |
| --------------- | ---------------------------------- | ------------------------------------------------------------------------------ | --------------------------------------------------- |
| `postgres_data` | `/var/lib/postgresql` in postgres  | All the records                                                                | Yes, with `pg_dump` ([Back up and restore](/deployment/backups/)) |
| `backend_data`  | `/data` in backend                 | `artifacts/`, uploaded files named by their SHA-256; `provider-cache/`, CTFd files downloaded again on demand; `tmp/` | Yes                         |
| `caddy_data`    | `/data` in caddy                   | TLS certificates and the ACME account                                          | Recommended: issuing again may hit the CA's limits |
| `caddy_config`  | `/config` in caddy                 | Caddy's saved runtime configuration                                            | No                                                  |

`docker compose down` keeps the volumes, and `docker compose down -v`
deletes all of them.

`deploy/` is mounted into Caddy as `/etc/caddy`, a folder rather than the
single file, because a single-file mount keeps the old file when an editor
replaces it. After editing `deploy/Caddyfile`, reload it:

```sh
docker compose exec caddy caddy reload --config /etc/caddy/Caddyfile
```

## Health checks

| Service    | Check, inside the container                                         |
| ---------- | ------------------------------------------------------------------- |
| `backend`  | `GET /api/v1/health`, which pings the database within 2 seconds     |
| `frontend` | `GET /`                                                             |
| `postgres` | `pg_isready`                                                        |
| `caddy`    | Caddy's admin API on `127.0.0.1:2019`, which answers once the configuration is loaded |

The backend starts once Postgres is healthy, and Caddy once the backend and
the frontend are. The backend's check passes only after the migrations have
run. From outside, poll `<CENTRUM_PUBLIC_URL>/api/v1/health`: it answers
`{"status":"ok"}`, or `503` when the database can't be reached.

## Logs

```sh
docker compose logs -f backend
```

- The backend writes one line per request with the route, status, duration,
  request ID, and user or agent. Health checks log only at `debug`.
  `CENTRUM_LOG_FORMAT=json` suits a log shipper.
- Caddy writes a JSON access log to stderr, with client addresses.
- Docker keeps at most five files of 10 MB per container.

## Troubleshooting

| Symptom                                                         | Cause                                                                                                                                         |
| --------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `required variable CENTRUM_SECRET_KEY is missing a value`       | `.env` is missing, or `CENTRUM_SECRET_KEY` is empty                                                                                           |
| `Bind for 0.0.0.0:80 failed: port is already allocated`         | Another service uses the port. Set `CENTRUM_HTTP_PORT`, and `CENTRUM_PUBLIC_URL` with it                                                       |
| Signing in works, but you're signed out at once over plain HTTP | The cookie is `Secure`, from an `https://` public URL or `CENTRUM_COOKIE_SECURE=true`, and browsers drop it on `http://` origins other than `localhost` |
| Adding a CTFd fails with "the provider address is not public"   | The CTFd is on a private network or this machine. Set `CENTRUM_PROVIDER_ALLOW_PRIVATE=true` or `CENTRUM_PROVIDER_ALLOWED_NETWORKS`. From inside Compose, the Docker host is a private address too |
| Sign-in answers `429 rate-limited`                              | Too many attempts from one address or for one email; wait for `Retry-After`. If everyone shares one address, check `CENTRUM_TRUSTED_PROXIES` |
| Live updates arrive only after a reload                         | A proxy in front of Caddy buffers or compresses `text/event-stream`                                                                          |
| Agents can't connect to the URL in their AGENTS.md              | `CENTRUM_PUBLIC_URL` isn't reachable from the agents' machines. Fix it, restart the backend, and copy AGENTS.md again from the agent's page   |
| Uploads fail with `413` and "exceeds the proxy limit"           | Raise `CENTRUM_PROXY_MAX_BODY` with `CENTRUM_MAX_UPLOAD_BYTES`                                                                                |
| The certificate isn't issued                                    | DNS doesn't point at the machine, or ports 80 and 443 aren't reachable. `docker compose logs caddy` says which                                |
| Syncs fail with "the stored provider credentials cannot be decrypted" | `CENTRUM_SECRET_KEY` changed. Enter the credentials again ([The secret key](/deployment/overview/#the-secret-key))                       |
