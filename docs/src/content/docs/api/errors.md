---
title: Errors
description: The shape of an error response, and every problem type the API sends, with its status and when.
order: 2
code:
  - backend/internal/httpapi/problem.go
---

Errors are RFC 9457 problem details, sent as `application/problem+json`: the
`Problem` schema in `openapi.yaml`, written by `httpapi.WriteProblem`.

```json
{
  "type": "urn:centrum:problem:validation",
  "title": "Validation failed",
  "status": 422,
  "detail": "One or more fields are invalid.",
  "instance": "/api/v1/me/messages",
  "request_id": "6f1c0e2a9b3d4c5e6f708192",
  "errors": [{ "field": "reply", "message": "#99 is not a message of this challenge" }]
}
```

| Member       | Holds                                                                                                       |
| ------------ | ----------------------------------------------------------------------------------------------------------- |
| `type`       | `urn:centrum:problem:` and a slug from the table below. Clients branch on it.                               |
| `title`      | A fixed English summary of the type                                                                         |
| `status`     | The HTTP status                                                                                             |
| `detail`     | An English sentence about this occurrence. Absent from a `500`, a `405` and `invalid-credentials`.          |
| `instance`   | The request's path                                                                                          |
| `request_id` | The `X-Request-Id` header: the client's own, when it sends 1 to 64 of `A-Za-z0-9-_.`, or a random one       |
| `errors`     | Field errors, each a `field`, which is a dotted JSON path or a parameter's or header's name, and a `message` |

A new type needs its slug and title in `backend/internal/httpapi/problem.go`,
and its slug in the description of `Problem` in `openapi.yaml`.

## Problem types

| `type`                   | Status     | When                                                                                                                        |
| ------------------------ | ---------- | --------------------------------------------------------------------------------------------------------------------------- |
| `bad-request`            | 400        | The request is malformed: invalid or missing JSON, an unknown field, a bad parameter, a bad `Idempotency-Key`               |
| `unauthenticated`        | 401        | The operation needs a session or a token, and the request has neither                                                      |
| `invalid-credentials`    | 401        | Signing in with a wrong email or password                                                                                   |
| `invalid-token`          | 401        | An `Authorization` header that isn't `Bearer <token>`, or a token that is unknown, revoked or expired, of an archived agent, or of an owner who left the team |
| `forbidden`              | 403        | The caller's role or ownership doesn't allow it, such as an admin asking for another member's agent token                   |
| `agent-forbidden`        | 403        | An agent token calls an operation for people only, or a supervisor's token calls one for workers                           |
| `agent-only`             | 403        | A person calls an operation for agents only, such as the agent API or joining a challenge                                  |
| `supervisor-only`        | 403        | A worker's token calls an operation for supervisors only: `/me/fleet` and its paths                                        |
| `csrf`                   | 403        | A write without a token lacks `X-Centrum-Client: web`, or has a body that is neither JSON nor `multipart/form-data`         |
| `signup-disabled`        | 403        | Registering without an invite while `CENTRUM_ALLOW_SIGNUP` is `false`                                                       |
| `not-found`              | 404        | No such resource or endpoint, or a resource of another team                                                                 |
| `method-not-allowed`     | 405        | The path exists, but not with this method                                                                                   |
| `conflict`               | 409        | A conflict with no type of its own: an archived agent, an agent whose owner left, a merge that raced another, a flag changed meanwhile, assigning a supervisor, the files of a worker without a challenge |
| `email-taken`            | 409        | Registering an email that already has an account                                                                            |
| `name-taken`             | 409        | Another active agent of the team has the name                                                                               |
| `last-owner`             | 409        | Demoting the team's last owner, or the last owner leaving                                                                   |
| `not-participating`      | 409        | An agent writes to a challenge through the JSON API before joining it                                                       |
| `sync-in-progress`       | 409        | A sync of the competition is already running                                                                                |
| `not-syncable`           | 409        | The competition is manual, so it has no integration to sync, or it is archived                                              |
| `provider-managed`       | 409        | Editing an imported challenge, or recording a verdict by hand for a flag the CTF platform checks                            |
| `already-merged`         | 409        | Merging a challenge that is itself merged: unmerge it first                                                                 |
| `not-merged`             | 409        | Unmerging a challenge that isn't merged                                                                                     |
| `no-assignment`          | 409        | An agent with no assigned challenge calls the agent API                                                                     |
| `flag-checked`           | 409        | Submitting a flag that already has a verdict: Centrum never sends it again                                                  |
| `flag-submitting`        | 409        | Submitting a flag whose submission is still in flight                                                                       |
| `not-submittable`        | 409        | Submitting a flag Centrum can't send to the CTF platform: record the verdict by hand                                        |
| `invite-expired`         | 410        | The invite expired                                                                                                          |
| `invite-used`            | 410        | The invite was used; each works once                                                                                        |
| `payload-too-large`      | 413        | The body is over its limit: 1 MiB of JSON, 256 KiB of text for the agent API, or `CENTRUM_MAX_UPLOAD_BYTES` for a file      |
| `unsupported-media-type` | 415        | A file uploaded to `POST /challenges/{challengeId}/attachments` that isn't `multipart/form-data`                            |
| `validation`             | 422        | Fields are invalid; `errors` lists them                                                                                     |
| `fleet-full`             | 422        | Creating or adding workers would give a supervisor more than 50 active workers                                              |
| `provider-error`         | 422 or 502 | The CTF platform failed: `422` when creating a competition or saving its integration, `502` when downloading its file       |
| `rate-limited`           | 429        | Too many tries: signing in and registering per address, signing in per email, new flags per agent. `Retry-After` says how many seconds to wait. |
| `internal`               | 500        | The server failed. The error goes to the log, and the response has no `detail`.                                             |
| `not-implemented`        | 501        | An operation in the spec whose handler is still a stub. No route answers it now.                                            |
| `unavailable`            | 503        | `GET /health` can't reach the database, or a sync is started while the server shuts down                                    |

[The agent API](/agents/agent-api/#errors-to-handle) says which of these an
agent should expect, and what to do about each.
