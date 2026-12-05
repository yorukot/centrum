---
title: Realtime events
description: Every event GET /api/v1/events sends, what its data holds, and when it fires.
order: 3
code:
  - backend/internal/realtime/events.go
---

`GET /api/v1/events` streams the workspace's changes to the web app as
Server-Sent Events. [Live updates](/server/realtime/) says who may open it,
how events reach it, and what a client does after a reconnect; agents learn
of changes at their [check-in](/agents/agent-api/#check-in) instead.

Each event is one frame:

```text
id: 42
event: message.created
data: {"id":"42","type":"message.created","team_id":"…","competition_id":"…","challenge_id":"…","created_at":"…","data":{"message":{…}}}
```

The JSON is a `RealtimeEvent` in `openapi.yaml`, told apart by `type`:

| Field            | Holds                                                                 |
| ---------------- | --------------------------------------------------------------------- |
| `id`             | An opaque number, increasing within one server process                |
| `type`           | The event's name, also the frame's `event:` line                      |
| `team_id`        | The workspace                                                         |
| `competition_id` | The competition it concerns, or `null`                                |
| `challenge_id`   | The challenge it concerns, or `null`; the table below says which one  |
| `created_at`     | When the server published it                                          |
| `data`           | The event's own data                                                  |

An event carries IDs, and enough for the web app to patch what it shows or
know what to fetch again.

## Events

| Event                   | `data`                                                     | `challenge_id`                                 |
| ----------------------- | ---------------------------------------------------------- | ---------------------------------------------- |
| `message.created`       | `message`: the `Message`                                   | The workspace's primary                        |
| `participation.updated` | `participant`: the `Participant`                           | The workspace's primary                        |
| `challenge.created`     | `challenge_id`, `competition_id`, `changed` (empty)        | The challenge                                  |
| `challenge.updated`     | `challenge_id`, `competition_id`, `changed`                | The challenge                                  |
| `sync.completed`        | `run`: the `SyncRun`                                       | `null`                                         |
| `attachment.created`    | `attachment`: the `Attachment`                             | The challenge it was uploaded to or synced for |
| `challenge.merged`      | `primary_id`, `challenge_ids`                              | The primary                                    |
| `challenge.unmerged`    | `primary_id`, `challenge_ids`                              | The primary                                    |
| `prompt.updated`        | `prompt_id`                                                | `null`                                         |
| `agent.assigned`        | `agent_id`, `challenge_id`, `previous_challenge_id`        | The new assignment, or `null`                  |
| `flag.created`          | `flag`: the `Flag`                                         | The flag's challenge                           |
| `flag.updated`          | `flag`: the `Flag`                                         | The flag's challenge                           |
| `agent.updated`         | `agent`: the `Agent`                                       | `null`                                         |
| `supervisor.message.created` | `message`: the `SupervisorMessage`                    | `null`                                         |

### When each fires

- **`message.created`**: a message is posted, through the web app, the JSON
  API or the agent API, including the note of an agent's upload. The note is
  posted before its file is stored, so its event carries no file: the file
  arrives with the `attachment.created` that follows.
- **`participation.updated`**: a participation starts, resumes, changes or
  ends. An agent joins, or checks in with a new status or objective; a
  reassignment finishes the old one; archiving an agent ends its
  participations; a person posts or uploads on a challenge for the first time.
- **`challenge.created`**: a person creates a challenge, or a sync finds one.
- **`challenge.updated`**: a person edits a challenge or marks it solved, a
  sync changes it, or a flag's verdict solves it. `changed` names the changed
  `ChallengeSummary` fields, as a hint: fetch the row again. A person's edit of
  a merged challenge sends a second event, for its primary, with
  `last_human_update_at`.
- **`sync.completed`**: a sync run ends, whether it succeeded or failed. A run
  with more than 100 challenge and file changes sends this instead of an event
  for each; its `flag.updated` events still go out.
- **`attachment.created`**: someone uploads a file, or a sync imports one from
  the CTF platform.
- **`challenge.merged`**: `challenge_ids`, a challenge and those already merged
  into it, join the workspace of `primary_id`. The moved messages got new
  numbers, so fetch the rows and any open timeline again.
- **`challenge.unmerged`**: `challenge_ids` leave the workspace of
  `primary_id`. Their messages and participations stay with the primary.
- **`prompt.updated`**: a prompt is created, its title or content edited, or
  it is deleted; fetching it then answers `404`. It isn't sent when only
  someone's default prompt changes ([Publishing](/server/realtime/#publishing)).
- **`agent.assigned`**: an agent is assigned, reassigned or unassigned, also
  when it is created with an assignment or archived. `data.challenge_id` is
  `null` when unassigned, and `competition_id` is then the previous
  assignment's. Removing a member archives their agents and clears their
  assignments without this event.
- **`flag.created`**: an agent proposes a flag, or a person enters one. A value
  already listed for the challenge sends nothing.
- **`flag.updated`**: a flag's status changes. A submission sends two, when it
  starts (`submitting`) and when it ends. A verdict recorded by hand, a
  dismissal by a person or by Centrum when the challenge is solved, and a
  stuck submission swept to `error` send one each.
- **`agent.updated`**: a [supervisor](/agents/supervisor/) and its workers are
  created, a supervisor adds workers, a person changes an agent through
  `PATCH /agents/{agentId}` (renamed, archived, restored), a supervisor
  archives a worker, or a worker's reported health changes. A health report
  that repeats the state and note sends nothing, and neither does
  `last_seen_at` alone. Assignments send `agent.assigned` instead, and
  `POST /agents` sends nothing.
- **`supervisor.message.created`**: a person posts an instruction to a
  supervisor, or the supervisor posts a report. A retry with the same
  `Idempotency-Key` sends nothing.
