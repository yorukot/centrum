---
title: Deploy Centrum
description: Start an installation with Docker Compose, claim it, and serve it on a domain over HTTPS.
order: 2
code:
  - compose.yaml
  - .env.example
  - deploy/Caddyfile
  - mise.toml
---

This page runs the Compose stack on a machine of your own. On a platform that
brings its own proxy and certificates, follow
[Deploy on Dokploy](/deployment/dokploy/) instead.

You need Docker Engine 24 or later with the Compose plugin 2.20 or later
(`docker compose version`). The build downloads Go modules, npm packages and
base images, so the machine needs internet access while it builds. For HTTPS
you also need a DNS name that points at the machine, with ports 80 and 443
reachable from the internet. [How a deployment fits together](/deployment/overview/)
explains what starts.

## Start it

1. Get the code and create `.env` from the example:

   ```sh
   git clone <your fork or this repository> centrum && cd centrum
   cp .env.example .env
   ```

2. Make a secret key and paste it into `.env` as `CENTRUM_SECRET_KEY`:

   ```sh
   openssl rand -base64 32
   ```

   Keep a copy apart from your backups
   ([The secret key](/deployment/overview/#the-secret-key)).

3. Set `POSTGRES_PASSWORD` in `.env`, for example to the output of
   `openssl rand -hex 24`. Use hex, since the password goes into a URL. It
   only takes effect when the database volume is created, so set it now.
4. Build and start the stack:

   ```sh
   docker compose up -d --build --wait
   ```

   `--wait` returns when every service is healthy, usually within a minute of
   the build. `mise run up` does the same after checking that `.env` exists.

## Claim the instance

Open `CENTRUM_PUBLIC_URL`, by default `http://localhost`, and register at
once. The first account creates the workspace, named `CENTRUM_WORKSPACE_NAME`,
and becomes its owner. Until then anyone who can reach the instance can do
the same, so don't share the address before you have registered. To keep it
private meanwhile, bind Caddy to loopback with
`CENTRUM_HTTP_PORT=127.0.0.1:80`, or block it with a firewall.

Everyone else joins with an invite link from an owner or admin
([The workspace](/product/workspace/)), or freely when
`CENTRUM_ALLOW_SIGNUP=true`.

## Serve a domain over HTTPS

1. Set the domain in `.env`:

   ```sh
   CENTRUM_SITE_ADDRESS=centrum.example.com
   CENTRUM_PUBLIC_URL=https://centrum.example.com
   ```

   Keep `CENTRUM_HTTP_PORT=80` and `CENTRUM_HTTPS_PORT=443`: the ACME
   challenges arrive on those ports. The session cookie becomes `Secure`,
   since the public URL starts with `https://`.

2. Apply it:

   ```sh
   docker compose up -d
   ```

Caddy gets a certificate from Let's Encrypt or ZeroSSL and renews it,
redirects HTTP to HTTPS and serves HTTP/3, and the server adds
`Strict-Transport-Security`.
To give the CA a contact email, add a global options block at the top of
`deploy/Caddyfile`, as its comments show.

## Check it

`docker compose ps` lists the three services as healthy, and
`<CENTRUM_PUBLIC_URL>/api/v1/health` answers `{"status":"ok"}`.
`GET /api/v1/info` reports the version and `setup_required: false` once the
instance is claimed. When something fails,
[Troubleshooting](/deployment/reference/#troubleshooting) lists the usual
causes.

`mise run logs` follows the logs, and `mise run down` stops the stack and
keeps its data.
