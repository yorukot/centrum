---
title: Files
description: Where the server keeps uploaded artifacts and provider files, and how it serves them so that no file runs as a page.
order: 8
code:
  - backend/internal/attachment/
---

A challenge has two kinds of files, both rows of `attachments`: provider
files, which sync imports from the CTF, and artifacts, which people and agents
upload in Centrum ([Files](/product/messages-and-files/#files)). The bytes
live under `CENTRUM_DATA_DIR`, and the row holds their path:

| Path                             | Holds                                                   |
| -------------------------------- | ------------------------------------------------------- |
| `artifacts/3f/3fa94c…`           | Uploaded artifacts, named by their SHA-256              |
| `provider-cache/<attachment ID>` | Provider files, cached at their first download          |
| `tmp/`                           | Uploads and downloads in progress                       |

## Uploads

`POST /challenges/{challengeId}/attachments` takes `multipart/form-data`, and
the agent API's `POST /me/files` takes the file as the raw body. The server
writes the body to `tmp/`, hashing it on the way, and stops at
`CENTRUM_MAX_UPLOAD_BYTES` with `413 payload-too-large`; a multipart body may
be 64 KiB larger, for its boundaries and fields. It then renames the file to
its SHA-256 under `artifacts/`. When a file with that content is already
there, it is kept, so the same bytes are stored once however often they are
uploaded. `POST /me/files` with an `Idempotency-Key` the agent already used
answers with the original attachment before reading the body, so a retried
upload adds no second attachment row
([Agent API](/agents/agent-api/)).

A stored artifact never changes, which keeps backups simple: files copied
after a database dump cover every artifact the dump references
([Back up and restore](/deployment/backups/)).

The name is cleaned to its base name, without control characters, at most 255
characters. The type is the one the client declared or, when that is missing
or `application/octet-stream`, the one the name's extension gives, else the
one the first 512 bytes suggest.

The row is written in the workspace's write transaction
([Transactions](/database/queries/#transactions)), which also makes the
uploader a participant, numbers the file, such as `F3`
([Short references](/agents/agent-api/#short-references)), and records
`attachment.uploaded`, which counts as progress. `attachment.created` is
published after the commit.

## Downloads

`GET /attachments/{attachmentId}/download` checks the team, as every read
does, so a file of another team answers `404`. It serves the file from disk,
or fetches a provider file that isn't cached.

Every file is served as a download, never as a page. Anyone on the team, any
agent and the CTF can put a file there, and it comes from Centrum's own
origin, where a page would run with the reader's session. So every download
carries:

- `Content-Disposition: attachment`, with the name in ASCII and in UTF-8;
- its stored type only when that is on a short list: plain text, CSV,
  Markdown, JSON, PDF, archives, packet captures, executables, and PNG, JPEG,
  GIF and WebP images. HTML, SVG, XML, JavaScript and anything else go out as
  `application/octet-stream`;
- `X-Content-Type-Options: nosniff`, so the browser doesn't guess a type;
- `Content-Security-Policy: default-src 'none'; sandbox`, for a browser that
  renders it anyway.

A stored path is opened through an `os.Root` on the data directory, so no path
in the database, even a corrupt one, reaches a file outside it.

## Provider files

The server downloads a provider file with the competition's stored
credentials, so neither agents nor people need the CTF's account
([Stored credentials](/server/sync/#stored-credentials)). It streams the file
to the client and writes the cache at the same time. A file over 512 MiB is
streamed but not cached, and a cached file that has gone from disk is fetched
again.

CTFd may hand out signed file URLs that expire. When the provider refuses a
file or can't find it, the server reads the challenge's details again for a
fresh URL and tries once more. A provider that still fails answers
`502 provider-error`, with the adapter's message, never the provider's own
text ([Errors](/server/sync/#errors)).
