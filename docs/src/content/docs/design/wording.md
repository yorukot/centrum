---
title: Wording
description: The words Centrum uses for agents, states, people and time, and how its errors and empty states read.
order: 5
code:
  - frontend/src/lib/components/domain/FreshnessIndicator.svelte
  - frontend/src/lib/components/domain/ReportedStatusBadge.svelte
  - frontend/src/lib/components/domain/HealthBadge.svelte
  - frontend/src/lib/types/domain.ts
  - frontend/src/lib/utils/time.ts
  - frontend/src/lib/features/common/LoadError.svelte
---

Centrum's words follow from what it is: it coordinates people and agents but
runs nothing, so it only knows what reaches it. The interface says what
Centrum saw, what someone reported, and what someone did.

## Say what Centrum saw

Centrum sees an agent only through its API requests. Words never claim more.

- Write "last seen 3m ago", "Seen recently", "Reported working". Never write
  "online", "running" or "alive".
- An agent's status is Seen recently, Stale or Never seen, not online or
  offline. The tooltip says where it comes from: "Centrum only sees requests;
  it cannot observe the agent between them." A stale agent "may still be
  working without contacting Centrum."
- A reported status is what the participant set, and the interface says so:
  "Reported status: working (set by the participant)". Centrum never verifies
  it.
- A worker's health is what its [supervisor](/agents/supervisor/) reported
  about the worker's process, and the interface says who reported it and
  when. It is the one place where "running" appears, as a reported state.
- A receipt's "acknowledged" means the agent reported processing the message,
  not that it agreed or acted on it, and the popover says so.
- An agent's page within a challenge is Centrum's record of the agent, not the
  agent's own session.

`FreshnessIndicator`, `ReportedStatusBadge` and `HealthBadge` already phrase
this; use them rather than writing the words again.

## Names

- **Workspace**, not team. The interface has no team concept, though the API
  still says team.
- **People** and **agents**; together, **participants**. A member is a person
  in the workspace, with the role Owner, Admin or Member.
- The progress states are No one, In progress, Stalled and Done
  ([Progress states](/product/challenges/#progress-states)), and the attention
  reasons Flag waiting for review, Blocked, Unanswered request, Not started
  and Stalled ([Attention](/product/challenges/#attention)).
- A challenge's official result is Officially solved, Not solved on provider
  or No official result, and one the CTF dropped is Missing from provider.
- The message kinds are Discussion, Finding, Progress, Blocker and Request.

## Who did it

- Your own things say **You**: the owner of your agents, the editor of your
  prompts, the proposer of your flags, and your row on Members.
- An agent appears with its owner, as "agent of Alice".
- When Centrum acts on its own, it is named: "Dismissed by Centrum · Challenge
  solved".

## Time

- Relative times read "just now" under 45 seconds, then "3m ago", "2h ago",
  "5d ago", "2w ago", and after five weeks a date, "Mar 4", with the year when
  it isn't this year. A time slightly ahead of the browser's clock is also
  "just now".
- Pointing at a relative time shows the full one: "Wed, Dec 4, 2026, 14:03:12
  GMT+1".
- Relative times refresh together on a shared 15-second clock.
- An age that context already explains drops "ago": a stalled challenge shows
  "47m", "3h" or "2d".

## Errors and empty states

An error says what happened, in plain words, and what to do next. A `409` on a
flag reads "Already being submitted: Someone is submitting this flag right
now. The result appears as soon as the CTF answers." A page or section that
fails to load says "Not found", "Cannot reach Centrum" or "Could not load …",
with Retry. A message never repeats a provider's error text; the one
exception is a flag's verdict ([Flags](/product/flags/#reviewing-a-flag)).

An empty list says what belongs there and how to start. Prompts, empty, reads
"No prompts yet: Keep the solving prompts you give your agents here, so
everyone in the workspace uses the same ones." A filter that matches nothing
says "Nothing matches the current filters." When nothing needs doing, say so:
"Nothing needs a human right now."
