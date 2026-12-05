---
title: Deploy on Dokploy
description: Run the Centrum image on Dokploy, with a Dokploy database, a domain over HTTPS and a volume for files.
order: 3
code:
  - Dockerfile
  - .dockerignore
---

[Dokploy](https://dokploy.com) builds and runs containers behind its own
Traefik proxy, which holds ports 80 and 443 and gets the certificates. Centrum
is one image that serves both the app and the API, so Dokploy runs it as one
Application next to a Dokploy Postgres database, without Caddy and without
the Compose file ([One image](/deployment/overview/#one-image)).

## Create the database

In the project, create a PostgreSQL database. Its Connection section shows an
"Internal Connection URL": copy it for `DATABASE_URL`. Add `?sslmode=disable`
if it has no query, since the connection stays on Dokploy's internal network.

## Create the application

1. Create an Application from the repository, and choose the "Dockerfile"
   build type, with "Dockerfile Path" `Dockerfile` and "Docker Context Path"
   `.`. To report a version in `GET /api/v1/info`, add the build argument
   `VERSION` under "Build Time Arguments" on the Environment tab.
2. On the Environment tab, set the server's variables
   ([Configuration](/server/configuration/)):

   ```sh
   DATABASE_URL=<the Internal Connection URL>
   CENTRUM_SECRET_KEY=<openssl rand -base64 32>
   CENTRUM_PUBLIC_URL=https://centrum.example.com
   CENTRUM_TRUSTED_PROXIES=private
   ```

   The image sets `CENTRUM_ENV=production`, `CENTRUM_ADDR=:8080` and
   `CENTRUM_DATA_DIR=/data` itself. Keep a copy of the secret key apart from
   your backups ([The secret key](/deployment/overview/#the-secret-key)).
   Traefik reaches the container from Dokploy's private network, so
   `private` lets the server believe the `X-Forwarded-For` it sets
   ([Client addresses](/deployment/overview/#client-addresses)).
3. Under Advanced → Volumes/Mounts, add a "Volume Mount" with "Mount Path"
   `/data`. It holds the uploaded artifacts and the cached CTFd files; without
   it they are lost at every deploy.
4. Under Domains, add the host with "Container Port" `8080`, "HTTPS" on, and
   the "Let's Encrypt" certificate provider. Point the DNS name at the machine
   first, or the certificate isn't issued.
5. Deploy.

The server applies the migrations when it starts. Claim the instance at once,
as on any installation ([Claim the instance](/deployment/deploy/#claim-the-instance)).

## Keep the event stream whole

`GET /api/v1/events` is a stream that lasts as long as a tab. Dokploy's
Traefik routes it as it is; don't add a middleware that compresses or buffers
`text/event-stream`. The web app's files come precompressed from the server.

## Check it

`<CENTRUM_PUBLIC_URL>/api/v1/health` answers `{"status":"ok"}`, and a message
posted in one tab shows up in another without a reload. If it shows up only
after a reload, something in front of the server buffers or compresses the
event stream.

To upgrade, deploy the new commit. To back up, dump the database with
Dokploy's backups or `pg_dump`, and copy the `/data` volume
([Back up and restore](/deployment/backups/)).
