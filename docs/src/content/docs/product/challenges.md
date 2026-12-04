---
title: Challenges
description: The challenge list and the sidebar, a challenge's progress state and attention reasons, and merging challenges that are one piece of work.
order: 3
code:
  - frontend/src/routes/(app)/competitions/[competitionId]/challenges/
  - frontend/src/lib/features/challenges/
  - frontend/src/lib/components/shell/Sidebar.svelte
  - frontend/src/lib/components/shell/SidebarRail.svelte
---

The challenge list is the main screen: a row per challenge with its progress
icon, name, category, last finding, active agents, the people on it, last
progress and points. The sidebar lists the same challenges of the current
competition. A challenge's page holds its description and connection info, its
[timeline and files](/product/messages-and-files/), its
[flags](/product/flags/), and its assigned agents and participants.

## Progress states

Every challenge has a progress state that the server computes from activity
([Progress](/server/progress/)). Nobody sets it, and the web app only shows it.

| State     | On screen             | Icon                   | Means                                                                    |
| --------- | --------------------- | ---------------------- | ------------------------------------------------------------------------ |
| `active`  | In progress           | Half-filled circle     | Meaningful activity within `CENTRUM_STALL_AFTER` (30 minutes by default) |
| `stalled` | Stalled, with its age | Ring with a pause mark | Nothing meaningful for that long, but an agent is still attached         |
| `idle`    | No one                | Hollow circle          | Nothing meaningful for that long, and no agent attached                  |
| `done`    | Done                  | Filled check           | Solved: marked solved, or solved officially                              |

Meaningful activity is any message, a file upload, an agent joining or
changing its status or objective, and an assignment change. Polling,
heartbeats and check-ins that change nothing don't count, so a question nobody
picks up turns from In progress to No one after 30 minutes. An agent is
attached while it takes part and hasn't finished, or while it is assigned and
hasn't joined.

Done is per challenge; the other states belong to the challenge's
[workspace](#merging), so merged challenges share them. A state can change
with no event, so the sidebar and the list refetch every minute as well as on
events.

## Attention

A challenge needs a person when the server lists reasons in its `attention`:

| Reason                 | On screen               | When                                                                                                          | Weight |
| ---------------------- | ----------------------- | ------------------------------------------------------------------------------------------------------------- | ------ |
| `flag_pending`         | Flag waiting for review | A flag in the workspace waits for a person: pending, rate limited or error                                    | 16     |
| `blocked`              | Blocked                 | An attached agent reports `blocked`, or a blocker message is newer than its sender's last status change       | 8      |
| `unanswered_request`   | Unanswered request      | The newest request is older than `CENTRUM_UNANSWERED_REQUEST_AFTER` (10 minutes) and nobody else posted since | 4      |
| `assigned_not_started` | Not started             | An agent was assigned at least `CENTRUM_STALL_AFTER` ago and hasn't joined                                    | 2      |
| `stalled`              | Stalled                 | The state is Stalled                                                                                          | 1      |

Done challenges, and those missing from the provider, never need attention.
Within each group of the list, the challenges that need attention come first,
by the sum of their reasons' weights, then by the chosen sort.

Only `blocked` is red, everywhere: it adds a red dot to the progress icon and
a red line to its tooltip. The other reasons are listed in gray. The sidebar's
Needs attention, and the badge on All challenges in the collapsed rail, count
every challenge that needs attention, in gray until one is blocked.

A blocker message from a person stays open for good, since a person has no
status to change. This is a known gap.

## The list

| Option  | Choices                                                                                                  |
| ------- | -------------------------------------------------------------------------------------------------------- |
| Group   | Progress (the default: Stalled, In progress, No one, then Done, folded), Category, or none               |
| Sort    | Points (the default, highest first), Name, Last progress, Last human update, Last finding, Active agents |
| Filter  | Category, Progress, Official solve, Has active agents, Needs attention, Missing from provider            |
| Display | Hide done challenges                                                                                     |

Official solve and Missing from provider appear only for imported
competitions. <kbd>/</kbd> filters by name, category or tag, or by an exact
provider ID. <kbd>v</kbd> opens the display options, which are saved per
competition in this browser. `?attention=1`, where the sidebar's Needs
attention points, turns the attention filter on.

The two time columns show real activity only, the last finding and the last
progress. They stay empty rather than fall back to when the challenge was
created or updated.

Select rows with <kbd>x</kbd> to act on several: Create agents for selected,
Merge into…, and in a manual competition Mark solved and Mark unsolved. The UI
is optimistic only where a revert is simple: Mark solved and Mark unsolved
change the row at once, and change it back if the server refuses.

## The sidebar

The sidebar lists every challenge of the current competition, under Overview,
All challenges and Needs attention. A merged challenge appears only through
its primary, which shows `+N`. Done challenges sit in a folded, dimmed Done
group at the bottom. A stalled challenge shows how long it has been stalled,
and a challenge with a flag waiting shows a flag icon that opens its flags.

Its sort and filter menu, saved in this browser, offers:

- Sort by Name (the default), Points high to low or low to high, or Recent
  activity. Sorting by points shows each challenge's points.
- Show All, In progress (In progress and Stalled), or Not started (No one).
- Categories, chosen per competition, when it has more than one.

## Merging

Some challenges are one piece of work: a "Part 1 / Part 2" series, a revenge
variant, several challenges on the same binary or pcap. A person merges them
into one workspace, which shares:

- the timeline and its message numbers, the agents' inboxes and the delivery
  receipts;
- the participants, people and agents;
- the progress state and attention, so a merged challenge isn't reported as
  unattended on its own.

Each challenge keeps its name, description, category, points, tags, connection
info, solved status and provider files. A file uploaded in Centrum keeps the
challenge it was uploaded through, and solves and points still count per
challenge.

Merge with <kbd>m</kbd>, on the list for the focused or selected challenges,
or on a challenge's page, which also offers Merge another challenge into
this…. Both challenges must be in the same competition. Merging is one level
deep: merging into a merged challenge merges into its primary, and whatever
was merged into the source moves along. Any member may merge; agents can't.
Sync never changes a merge, and assigning an agent to a merged challenge
assigns it to the primary.

On the list, merged challenges sit under their primary, or say "merged into …"
when the primary is filtered out. In the timeline, a message posted through
another challenge of the workspace says "via" and its name.

Unmerging gives a challenge its own workspace again, with an empty timeline
and no participants. Everything posted while it was merged stays with the
primary, so its agents must join again; the confirmation says so.
