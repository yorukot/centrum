---
title: Use another reverse proxy
description: Put Centrum behind your own proxy, either in front of Caddy or in its place.
order: 7
code:
  - compose.yaml
  - deploy/Caddyfile
---

Whatever proxy you use, it must keep three rules:

- Everything goes to the server, which serves the app and the API on one
  origin. Don't move the API off `/api`; no other prefix works.
- Responses aren't buffered. `GET /api/v1/events` is a Server-Sent Events
  stream that sends a comment every 25 seconds and lasts as long as a tab.
- `text/event-stream` isn't compressed.

There are two ways to do it.

## Keep Caddy behind your proxy

This changes the least.

1. In `.env`, leave `CENTRUM_SITE_ADDRESS=:80`, bind Caddy to loopback, and
   set the public address:

   ```sh
   CENTRUM_HTTP_PORT=127.0.0.1:8081
   CENTRUM_HTTPS_PORT=127.0.0.1:8443
   CENTRUM_PUBLIC_URL=https://centrum.example.com
   ```

2. Apply it with `docker compose up -d`.
3. Point your TLS-terminating proxy at `http://127.0.0.1:8081`, and turn off its
   response buffering. The server sends `Strict-Transport-Security` since the
   public URL is `https://`.
4. So that sessions record clients' addresses rather than your proxy's, add
   your proxy to Caddy's global
   [`trusted_proxies`](https://caddyserver.com/docs/caddyfile/options#trusted-proxies)
   option in `deploy/Caddyfile`, and reload Caddy
   ([Volumes](/deployment/reference/#volumes)). If your proxy's address
   isn't private, add it to `CENTRUM_TRUSTED_PROXIES` too.

## Replace Caddy

1. Publish the server on loopback and turn Caddy off, in a
   `compose.override.yaml` beside `compose.yaml`, which Compose loads by
   itself:

   ```yaml
   services:
     centrum:
       ports: ['127.0.0.1:8080:8080']
     caddy:
       profiles: ['disabled']
   ```

2. Send everything to the server. With nginx:

   ```nginx
   location / {
       proxy_pass http://127.0.0.1:8080;
       proxy_http_version 1.1;
       proxy_set_header Host $host;
       proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
       proxy_set_header Connection "";
       proxy_buffering off;              # SSE; the API also sends X-Accel-Buffering: no
       proxy_read_timeout 1h;
       client_max_body_size 101m;        # a little above CENTRUM_MAX_UPLOAD_BYTES
   }
   ```

3. Apply it with `docker compose up -d`.

Published ports reach the server from Docker's bridge gateway, a private
address, so the default `CENTRUM_TRUSTED_PROXIES=private` believes the
`X-Forwarded-For` that nginx sets.

## Check it

The app loads at `CENTRUM_PUBLIC_URL`, signing in keeps you signed in, and a
message posted in one tab shows up in another without a reload. If it shows
up only after a reload, the proxy still buffers or compresses the event
stream.
