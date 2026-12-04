---
title: Flag submission
description: How the server stores proposed flags, moves them between statuses, and sends one to the CTF exactly once.
order: 7
code:
  - backend/internal/flags/
  - backend/internal/agentapi/flags.go
  - backend/internal/competition/provider/ctfd/flags.go
  - backend/internal/store/queries/flag.sql
  - backend/migrations/00500_flags.sql
---

Agents propose flags, and only a person sends one to the CTF. A person
submits a flag through Centrum, records its verdict by hand, or dismisses it.
The `flags` package holds the human side and the operations; agents propose
through `POST /me/flags` in `backend/internal/agentapi/flags.go`, and the CTFd
attempt is in `backend/internal/competition/provider/ctfd/flags.go`.
[Flags](/product/flags/) shows the review queue, and
[Agent security](/agents/security/#agents-cant-submit-flags) says why agents
can't submit and how their proposals are rate-limited.

## A flag

A flag belongs to one challenge, not to its workspace, and
`(challenge_id, value)` is unique, so a value is proposed once and, once
judged, never sent again. Flags are never deleted.

- The value is trimmed, one line without control characters, 1 to 1000
  characters, and compared exactly, case included.
- The note is Markdown, at most 4000 characters, and a result or dismissal
  message at most 500.
- Exactly one of `proposed_by_agent_id` and `proposed_by_user_id` is set, and
  `checked_by`, `provider` or `manual`, is set exactly for the verdicts.
  Check constraints in the `00500_flags` migration hold both.

Proposing a value the challenge already lists writes nothing and returns the
existing flag, in whatever status, with `duplicate: true`. Two proposals of
the same value at once both insert with `ON CONFLICT (challenge_id, value) DO
NOTHING` and read the row back, so both get the one flag.

Flag values are never written to the logs.

## Statuses

Every change of status is one conditional `UPDATE` in
`backend/internal/store/queries/flag.sql` that names the statuses it may start
from. When two people act at once, one update matches and the other matches
no row, and its caller learns why: `409 flag-submitting` while a submission is
in flight, `409 flag-checked` once there is a verdict.

```mermaid
stateDiagram-v2
  [*] --> pending: proposed or entered
  pending --> submitting: FlagBeginSubmit
  rate_limited --> submitting: FlagBeginSubmit
  error --> submitting: FlagBeginSubmit
  dismissed --> submitting: FlagBeginSubmit
  submitting --> checked: FlagFinishSubmit, a verdict
  submitting --> rate_limited: FlagFinishSubmit
  submitting --> error: FlagFinishSubmit, or FlagFailStale
  pending --> checked: FlagSetVerdict, by hand
  pending --> dismissed: FlagDismiss, or FlagDismissOpen
  checked --> [*]
```

In the diagram, `checked` stands for the three verdicts: `correct`,
`incorrect` and `already_solved`. `rate_limited` and `error` go wherever
`pending` goes, and a verdict by hand can also start from `dismissed`.

| Group       | Statuses                                       | Means                                                          |
| ----------- | ---------------------------------------------- | -------------------------------------------------------------- |
| Open        | `pending`, `rate_limited`, `error`             | Waits for a person; raises `flag_pending` ([Progress](/server/progress/#attention-reasons)) |
| Submittable | The open statuses and `dismissed`              | `FlagBeginSubmit` and `FlagSetVerdict` may start from them     |
| Checked     | `correct`, `incorrect`, `already_solved`       | Final                                                          |
| Solves      | `correct`, `already_solved`                    | The challenge is solved                                        |

## Submitting

Centrum can submit a flag when its competition is on CTFd, its integration
signs in some way other than `none` and has credentials, and its challenge has
an `external_id`. `can_submit_flags` on a competition and on a challenge says
so. Otherwise `submitFlag` answers `409 not-submittable`, and a person records
the verdict by hand; when Centrum can submit, `setFlagVerdict` answers
`409 provider-managed`, so the two never mix.

```mermaid
sequenceDiagram
  participant P as Person
  participant S as Server
  participant DB as Postgres
  participant C as CTFd
  P->>S: POST /flags/{flagId}/submit
  S->>DB: FlagBeginSubmit, to submitting
  alt Another submission won
    DB-->>S: No row
    S-->>P: 409 flag-submitting or flag-checked
  else This one won
    S->>C: One attempt, outside any transaction
    C-->>S: Verdict, or a failure
    S->>DB: Lock the workspace, FlagFinishSubmit, record flag.submitted
    S-->>P: The flag
  end
```

1. `FlagBeginSubmit` moves the flag to `submitting`. Only one caller can win
   it, so a flag is never sent twice.
2. From then on the outcome must be recorded whatever the client does, so the
   request's context is detached from the client and given 60 seconds.
   Closing the tab doesn't lose the outcome.
3. The provider is called outside any transaction, once, and never retried.
4. `FlagFinishSubmit` records the outcome under the workspace's lock, only if
   the flag is still `submitting`, with a `flag.submitted` activity. A verdict
   that solves also marks the challenge solved officially, as a sync solve
   does.

The status a submission ends in:

| The CTF                                                           | Status           | Message                                                                       |
| ----------------------------------------------------------------- | ---------------- | ----------------------------------------------------------------------------- |
| Correct, incorrect or already solved                              | The verdict      | The CTF's message on one line, or "Correct", "Incorrect", "Already solved"    |
| Asked to slow down                                                | `rate_limited`   | "The CTF asked to slow down", with the wait when it gave one                  |
| Timed out, or couldn't be reached                                 | `error`          | Says the outcome is unknown: check the CTF before submitting again            |
| Refused the attempt, or anything else                             | `error`          | Centrum's own text for the failure                                            |

Only a verdict keeps text from the CTF, on one line and at most 500
characters. For `rate_limited` and `error` the message is Centrum's, never
the provider's ([Errors](/server/sync/#errors)).

### The CTFd attempt

The adapter posts `{"challenge_id": <int>, "submission": value}` to
`/api/v1/challenges/attempt`. In token mode `Authorization: Token` is enough,
since CTFd skips its CSRF check for tokens. In session and password modes the
adapter first gets `/challenges` without following redirects and reads the
session's nonce into `CSRF-Token`; in password mode a redirect to `/login`
there signs in again once. The attempt goes through a client that follows no
redirects.

CTFd's `data.status` is read whatever the HTTP status:

| CTFd                                      | Result                                              |
| ----------------------------------------- | --------------------------------------------------- |
| `correct` or `already_solved`, with 200   | The verdict                                         |
| `incorrect`, with 200                     | `incorrect`                                         |
| `incorrect`, with 403                     | Forbidden: no tries left, so the value wasn't judged |
| `paused`                                  | Forbidden                                           |
| `ratelimited`, or a bare 429              | Rate limited, with `Retry-After`                    |

`none` mode can't submit, so the adapter reports it unsupported.

## Interrupted submissions

A restart in the middle of a submission leaves the flag `submitting`. The
`flag-sweep` service, at start and every minute, turns a flag that has been
`submitting` for more than 5 minutes into `error`: "The submission was
interrupted, so the outcome is unknown. Check the CTF before submitting
again." If the submission was still running after all, its
`FlagFinishSubmit` matches no row, and it returns the flag as the sweep left
it.

## Verdicts by hand and dismissals

`setFlagVerdict` records `correct` or `incorrect` with `checked_by: manual`
for a flag Centrum can't submit. A correct verdict by hand marks the
challenge solved in Centrum, not officially.

`dismissFlag` dismisses an open flag with an optional message. A dismissed
flag stays submittable.

However a challenge becomes solved, by a flag, a sync, a verdict by hand or
Mark solved, `flags.DismissOpen` dismisses its open flags in the same
transaction: `dismissed_by` stays empty and the message is "Challenge solved".

## What the proposing agent learns

`report_due` marks a flag whose outcome its proposing agent hasn't been told:
a verdict, from the CTF or by hand, or a dismissal by a person. The agent's
next check-in claims and reports them ([The agent API](/agents/agent-api/)).
A new submission clears it, and so does a dismissal because the challenge was
solved, since the check-in already reports the solve.

## Events

Every change publishes `flag.created` or `flag.updated` with the flag after
commit, and a submission publishes once more when it moves to `submitting`
([Events](/api/events/)).
