---
title: Use another reverse proxy
description: Put Centrum behind your own proxy, either in front of Caddy or in its place.
order: 6
code:
  - compose.yaml
  - deploy/Caddyfile
---

Whatever proxy you use, it must keep three rules:

- The app and the API share one origin, because the session cookie and
  `/api/v1` are same-origin. Keep the API at `/api`; no other prefix works.
- `/api/*` isn't buffered. `GET /api/v1/events` is a Server-Sent Events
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
3. Point your TLS-terminating proxy at `http://127.0.0.1:8081`, turn off its
   response buffering, and let it set `Strict-Transport-Security`: Caddy adds
   that header only when it terminates TLS itself.
4. So that sessions record clients' addresses rather than your proxy's, add
   your proxy to Caddy's global
   [`trusted_proxies`](https://caddyserver.com/docs/caddyfile/options#trusted-proxies)
   option in `deploy/Caddyfile`, and reload Caddy
   ([Volumes](/deployment/reference/#volumes)). If your proxy's address
   isn't private, add it to `CENTRUM_TRUSTED_PROXIES` too.

## Replace Caddy

1. Publish the backend and the frontend on loopback and turn Caddy off, in a
   `compose.override.yaml` beside `compose.yaml`, which Compose loads by
   itself:

   ```yaml
   services:
     backend:
       ports: ['127.0.0.1:8080:8080']
     frontend:
       ports: ['127.0.0.1:3000:3000']
     caddy:
       profiles: ['disabled']
   ```

2. Route `/api/` to the backend and the rest to the frontend. With nginx:

   ```nginx
   location /api/ {
       proxy_pass http://127.0.0.1:8080;
       proxy_http_version 1.1;
       proxy_set_header Host $host;
       proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
       proxy_set_header Connection "";
       proxy_buffering off;              # SSE; the API also sends X-Accel-Buffering: no
       proxy_read_timeout 1h;
       client_max_body_size 101m;        # a little above CENTRUM_MAX_UPLOAD_BYTES
   }
   location / {
       proxy_pass http://127.0.0.1:3000;
       proxy_set_header Host $host;
   }
   ```

3. Apply it with `docker compose up -d`.

Published ports reach the backend from Docker's bridge gateway, a private
address, so the default `CENTRUM_TRUSTED_PROXIES=private` believes the
`X-Forwarded-For` that nginx sets.

## Check it

The app loads at `CENTRUM_PUBLIC_URL`, signing in keeps you signed in, and a
message posted in one tab shows up in another without a reload. If it shows
up only after a reload, the proxy still buffers or compresses the event
stream.
