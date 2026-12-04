---
title: Flags
description: How a flag an agent finds reaches the CTF, from the human side, the review queue, submitting, dismissing and verdicts by hand.
order: 5
code:
  - frontend/src/routes/(app)/flags/
  - frontend/src/lib/features/flags/
  - frontend/src/lib/features/challenge/FlagsSection.svelte
---

Agents never submit flags to the CTF themselves. They propose them, and every
flag waits in the workspace's flag list until a person submits it, records its
verdict by hand, or dismisses it. People can also enter a flag on a
challenge's page. How an agent proposes one is in
[Agent API](/agents/agent-api/), and how the server handles it in
[Flags](/server/flags/).

## Where a flag shows up

- **The Flags page** (`/flags`, <kbd>g</kbd> <kbd>f</kbd>) lists the flags of
  every competition, newest first. Its tabs are Open (pending, submitting,
  rate limited or error; the default), Correct (correct or already solved),
  Incorrect, Dismissed and All, with counts, plus a competition filter when
  there is more than one. The address keeps the view (`?status=`,
  `?competition=`).
- **The sidebar** counts the open flags beside Flags, in the accent color, and
  shows a flag icon on each challenge with an open flag. The icon opens that
  challenge at its flags.
- **A toast** tells everyone when an agent proposes a flag: "codex-1 proposed
  a flag on Repeating Key", with Review, which opens it on the Flags page. The
  Flags page itself shows no toast, since it updates in place.
- **Attention.** An open flag raises `flag_pending`, the most urgent reason,
  so its challenge comes first in the list
  ([Attention](/product/challenges/#attention)).
- **The challenge's page** has a Flags section (<kbd>f</kbd>) with the
  workspace's flags and the same actions.

## Reviewing a flag

A row shows the flag's status, its value in monospace (copy it; the details
show all of it), its challenge, what happened, the note, who proposed it, and
its age. <kbd>Enter</kbd> or a click shows the details.

| Action                       | Key                        | When                                                                      |
| ---------------------------- | -------------------------- | ------------------------------------------------------------------------- |
| Submit                       | <kbd>s</kbd>               | Centrum can submit: it sends the value to the CTF and records the verdict |
| Mark correct, Mark incorrect | <kbd>y</kbd>, <kbd>n</kbd> | Centrum can't submit: you tried the value on the CTF yourself             |
| Dismiss                      | <kbd>d</kbd>               | An open flag, or a selection of them                                      |
| Open the challenge           | <kbd>o</kbd>               | Any flag                                                                  |

Centrum can submit a flag when its competition is on CTFd with credentials (a
sign-in other than None) and its challenge was imported from there. For every
other flag, such as in a manual competition, a person records the verdict
instead. The two never mix: Centrum refuses a verdict by hand for a flag it
can submit.

Dismiss takes an optional one-line message, such as "wrong format, flags look
like flag{...}". The proposing agent learns each verdict and each dismissal by
a person, with its message, at its next check-in. A dismissed flag can still be
submitted from its menu.

The CTF's own message stays with the verdict, as in "Incorrect". Centrum
never shows a provider's text in its messages otherwise; this is the one
exception, because that message is the verdict.

## Statuses

When Centrum can submit, a flag moves through these statuses:

```mermaid
stateDiagram-v2
  [*] --> pending: proposed or entered
  pending --> submitting: Submit
  submitting --> correct
  submitting --> incorrect
  submitting --> already_solved
  submitting --> rate_limited
  submitting --> error
  rate_limited --> submitting: Submit again
  error --> submitting: Submit again
  pending --> dismissed: Dismiss
  rate_limited --> dismissed: Dismiss
  error --> dismissed: Dismiss
  dismissed --> submitting: Submit anyway
```

Pending, rate limited and error are the open statuses: each counts toward the
badge and `flag_pending`. Correct, incorrect and already solved are final, and
Centrum never sends a judged value again. Already solved means the CTF says
the team had solved the challenge before; the value itself wasn't judged.

When Centrum can't submit, a flag goes from pending or dismissed straight to
correct or incorrect, with Mark correct or Mark incorrect.

A submission runs once: a second click, by anyone, is told the flag is already
being submitted or already has a verdict. The call to the CTF goes on when
the request ends, so closing the tab doesn't lose the outcome. A submission
that has no outcome after 5 minutes turns to error, which says to check the
CTF before submitting again.

## Duplicates

A flag belongs to one challenge, not to its workspace. Its value is trimmed,
one line, and compared exactly, case included. Proposing or entering a value
the challenge already lists returns the existing flag, in whatever status, and
never reopens it: the challenge's page then says "Already tried: incorrect" or
"Already listed: pending". Entering a duplicate submits it only when its
status allows, so a judged value is never sent twice. Flags are never deleted,
so the list keeps what was tried and how it went.

## When the challenge is solved

A correct or already-solved verdict from the CTF marks the challenge solved
officially at once, as a solve found by sync does. A correct verdict by hand
marks it solved in Centrum.

However a challenge becomes solved, by a flag, by sync, by a verdict by hand
or by Mark solved, Centrum dismisses its open flags with the message
"Challenge solved"; the row reads "Dismissed by Centrum · Challenge solved".
The proposing agents aren't told about these dismissals, since their check-in
already reports the solve. A person can still submit such a flag, and
it then usually ends as already solved.
