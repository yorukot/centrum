---
title: Live updates
description: How a change reaches every open browser of the workspace, and what happens when one falls behind.
order: 4
code:
  - backend/internal/realtime/
  - frontend/src/lib/api/events.ts
---

The web app learns about changes from one Server-Sent Events stream per tab,
`GET /api/v1/events`. The server's `realtime` package is an in-process
publish and subscribe broker keyed by team: a domain publishes an event after
its transaction commits, and the broker hands it to every stream open on that
team. Events carry IDs and enough fields for the app to patch what it shows,
or to refetch it. Their types and payloads are in [Events](/api/events/).

```mermaid
sequenceDiagram
  participant H as Handler
  participant DB as Postgres
  participant B as Broker
  participant S as Event stream
  participant A as Web app
  H->>DB: Write in a transaction
  DB-->>H: Committed
  H->>B: Publish to the team
  B->>S: Copy to each subscriber's buffer
  S->>A: id, event and data
  alt The subscriber's buffer is full
    B->>S: Close the subscription
    S-->>A: Stream ends
    A->>S: Reconnect after a backoff
    A->>H: Refetch what it shows
  end
```

## Publishing

A domain publishes only after its transaction commits. `Publish` never
blocks: it puts the event in each subscriber's buffer of 256 events, and a
subscriber whose buffer is full is disconnected, its channel closed.

There is no replay. Event IDs are a counter in the process, and the server
keeps no history, so a browser that reconnects refetches what it displays
instead of asking for what it missed. The counter restarts with the process.

Before delivery the broker runs each event's data through the same avatar
filler as JSON responses, which fills `avatar_url` on every user in it and
returns a copy.

The broker delivers to whole teams, so a change that concerns one person,
such as their default prompt, publishes nothing.

An event reaches only the streams open on the process that published it
([One backend](/deployment/overview/#one-backend)).

## The stream

`GET /events` is for signed-in people; agents get `403 agent-forbidden` and
learn about changes by checking in ([The agent API](/agents/agent-api/)). It
streams the workspace's events, or those of `team_id`, which must be a team
the caller is in, or the answer is 404.

The response is `text/event-stream` with `Cache-Control: no-cache, no-store`
and `X-Accel-Buffering: no`. It starts with `retry: 3000` and a `: connected`
comment, then sends each event as `id`, `event` and `data` lines, with the
event as JSON in `data`.

Every 25 seconds the stream sends a `: ping` comment. On the same tick it
checks that the session still exists and hasn't expired, and that the user
is still in the team, and ends the stream otherwise. Signing out, or being removed from the workspace, stops
the events within 25 seconds.

Streams last as long as the tab, so the HTTP server has no write timeout,
and shutdown closes the broker first to end them
([Shutdown](/server/structure/#shutdown)).

## Proxies must not buffer

An event has to reach the browser when it is written, so every proxy in
between passes the stream through as it comes:

- Caddy, in the Compose stack, flushes `/api/*` at once
  (`flush_interval -1`) and never compresses `text/event-stream`.
- The Vite dev server's proxy never times out `/api`, and asks for an
  uncompressed stream.
- Another reverse proxy needs the same settings
  ([Use another reverse proxy](/deployment/reverse-proxy/)).

## The client

`frontend/src/lib/api/events.ts` holds the one `EventSource` of a tab, opened
for the workspace by the app's layout. Pages subscribe to event types through
it, and to `onReconnect` to refetch what they show.

When the stream breaks, the client closes it and takes over from the
browser's own retry: it waits 1 second, doubling to at most 30 seconds, with
25% jitter either way. It reconnects at once when the browser comes back
online or the tab becomes visible again.
