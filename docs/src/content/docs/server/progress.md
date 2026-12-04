---
title: Progress and attention
description: How the server records activity and presence, and works out a challenge's progress state and attention reasons from them and the clock.
order: 6
code:
  - backend/internal/challenge/summary.go
  - backend/internal/store/queries/challenge.sql
  - backend/internal/activity/
  - backend/internal/participation/
  - backend/internal/domain/domain.go
  - backend/internal/competition/overview.go
---

Nobody sets a challenge's progress state. The server computes it from what
happens on the challenge, with the reasons it needs a person, each time a
list is read, and never stores either. The app shows what it gets, so the
rules live in one place. [Challenges](/product/challenges/#progress-states)
has the states and reasons as people see them.

Every row of `GET /competitions/{competitionId}/challenges` and of the
overview carries `progress_state`, `attention` and `last_progress_at`,
computed in one query, `ChallengeListSummaries` in
`backend/internal/store/queries/challenge.sql`.

## Meaningful progress

`challenges.last_progress_at` is the time of the latest meaningful activity.
It is stored on the workspace's primary, so challenges merged into one share
it. The `activity` package moves it forward in the transaction that records
the activity, and only for these:

- every message, from anyone, a question included;
- `attachment.uploaded`;
- `participation.joined`, `participation.status_changed` and
  `participation.objective_changed`;
- `agent.assigned` and `agent.unassigned`;
- `flag.proposed`, `flag.submitted` and `flag.dismissed`.

Leaving a challenge, heartbeats, polling, a check-in that changes nothing,
challenge edits, merges and everything a sync records don't count.
`domain.ActivityKind.Progress` holds the list.

## Activity and presence

Centrum sees only requests to its API. It can't see a person's terminal or
debugger, so it shows a challenge's last human update, the last time a person
did something in Centrum, and never claims to know when someone last worked
on it. An agent that polls its inbox is alive, not necessarily getting
anywhere. So each of these times moves for its own reason, and none stands in
for another:

| Time                                      | Moves when                                                                                     |
| ----------------------------------------- | ---------------------------------------------------------------------------------------------- |
| `challenges.last_human_update_at`         | A person acts on the challenge: a message, an upload, a flag, an edit, a merge, an assignment |
| `challenges.last_agent_activity_at`       | An agent acts on it: a message, an upload, a flag, joining, leaving, a new status or objective |
| `challenges.last_finding_at`              | Anyone posts a `finding`                                                                       |
| `challenges.last_progress_at`             | Meaningful progress, above                                                                     |
| `challenge_participants.last_activity_at` | The participant acts, as above                                                                 |
| `last_seen_at`, of a participant          | The participant acts, and, for an agent, any request on the challenge                          |

An agent's request never moves `last_human_update_at`, even one made for its
owner, and viewing a challenge moves nothing. The challenge times live on the
workspace's primary, like `last_progress_at`. Sync records its activities as
the system and moves none of them.

`activity.Recorder` applies these rules. `Record` appends an activity, and
`Touch` applies the rules without one, as posting a message does; both run in
the caller's transaction. A new activity kind goes into
`domain.ActivityKind` and the `ActivityKind` schema of `openapi.yaml`
together, with its `data`.

Presence is separate from activity. An agent's request on a challenge, such
as a poll or a heartbeat, moves only its participation's `last_seen_at`, at
most once every 15 seconds per agent and challenge: `d.Authz` does it when it
loads the challenge. The agent's own `last_seen_at` moves with any request it
makes ([Agent tokens](/server/authentication/#agent-tokens)).

An agent's freshness is computed when it is read, never stored: `recent` when
it was seen within `CENTRUM_STALE_AFTER`, `stale` when longer ago, and
`unknown` when it was never seen. A stale agent isn't necessarily stopped: it
may be running a long command without calling Centrum
([Wording](/design/wording/#say-what-centrum-saw)). An active agent, as the
list and the overview count them, is a current participant that reports
`working` and is `recent`.

## The progress state

The query evaluates each row against its workspace, the merged challenges'
primary, in this order:

```mermaid
flowchart TD
  row["Challenge row"] --> solved{"Its own status or official status solved?"}
  solved -- "yes" --> done["done"]
  solved -- "no" --> recent{"Workspace's last_progress_at within CENTRUM_STALL_AFTER?"}
  recent -- "yes" --> active["active"]
  recent -- "no" --> attached{"An agent attached to the workspace?"}
  attached -- "yes" --> stalled["stalled"]
  attached -- "no" --> idle["idle"]
```

`done` is per challenge; the other states belong to the workspace. An agent
is attached while it takes part and isn't `finished`, or while it isn't
archived, is assigned to any challenge of the workspace, and hasn't joined.

## Attention reasons

A row that is done, or missing from the provider, has no reasons. Otherwise
the query adds each that holds for the workspace:

| Reason                 | Weight | Holds when                                                                                                                       |
| ---------------------- | ------ | -------------------------------------------------------------------------------------------------------------------------------- |
| `flag_pending`         | 16     | A flag of any challenge in the workspace is `pending`, `rate_limited` or `error`                                                 |
| `blocked`              | 8      | A current agent participant reports `blocked`, or a `blocker` message is newer than its sender's latest status change or leave |
| `unanswered_request`   | 4      | The workspace's newest `request` message is at least `CENTRUM_UNANSWERED_REQUEST_AFTER` old, and nobody but its sender posted since |
| `assigned_not_started` | 2      | An agent was assigned at least `CENTRUM_STALL_AFTER` ago and has no current participation                                       |
| `stalled`              | 1      | The state is `stalled`                                                                                                           |

The attention sort orders rows by the sum of their weights. Each weight is
larger than all the smaller ones together, so the most urgent reason
dominates. A person reporting `blocked` can't happen, since people have no
participation controls, so `blocked` counts agents and blocker messages.

A blocker message from a person stays open for good, since a person has no
status to change. This is a known gap.

## Time moves the state

The cutoffs are query parameters, computed from `Deps.Now` by
`challenge.TimesAt`, so a test moves the read clock instead of waiting:

- `now - CENTRUM_STALE_AFTER`, for active agent counts;
- `now - CENTRUM_STALL_AFTER`, for `active` and `assigned_not_started`;
- `now - CENTRUM_UNANSWERED_REQUEST_AFTER`, for `unanswered_request`.

A state can change with no write at all, so no event announces it: a
question nobody picks up turns `active` into `idle` after 30 minutes. The app
refetches on a timer as well as on events. `GET /info` reports the three
thresholds and the sync interval in seconds.

## Filters and sorts

`progress_state`, repeatable or comma-separated, and `needs_attention`
filter in SQL. The `attention`, `progress_state` and `last_progress` sorts
run in Go, like the list's other sorts; the `progress_state` sort goes
`active`, `stalled`, `idle`, `done`.

## The overview

`GET /competitions/{competitionId}/overview` builds on the same rows:

- `progress` counts every present challenge once, merged ones included.
- `attention` and `working_on` hold one row per workspace: the primary when it
  is present and not done, otherwise the first member that is. `attention` is
  ordered by urgency, `working_on` by `last_progress_at`, newest first.
- `active_human_count` counts the people with meaningful activity within
  `CENTRUM_STALL_AFTER`.
