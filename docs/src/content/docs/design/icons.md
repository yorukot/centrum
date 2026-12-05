---
title: Icons
description: The Lucide icons Centrum uses, what each stands for, and the few glyphs it draws itself.
order: 4
code:
  - frontend/src/routes/+layout.svelte
  - frontend/src/lib/components/ui/types.ts
  - frontend/src/lib/components/domain/messageKind.ts
  - frontend/src/lib/features/flags/FlagStatusBadge.svelte
  - frontend/src/lib/features/challenges/ProgressStateIcon.svelte
  - frontend/src/lib/components/domain/FreshnessIndicator.svelte
---

Centrum's icons come from Lucide, through `@lucide/svelte`. Centrum draws a
few glyphs itself, for the states that need a shape of their own.

## Defaults

The root layout gives every Lucide icon a 16 px size and a 1.75 stroke, a
little lighter than Lucide's default of 2. A place that needs a smaller icon,
such as a badge, sizes it with a `size-*` class. Icons take the color of their
text.

Every component's `icon` prop takes an `IconComponent`, the type in
`frontend/src/lib/components/ui/types.ts`. A Lucide icon fits it as is; a
custom icon accepts the same props.

## What each icon stands for

The sidebar, the palette and the breadcrumbs use the same icon for each place.

| Icon                | Stands for                                         |
| ------------------- | -------------------------------------------------- |
| `Flag`              | A competition: the current one, Switch competition |
| `Trophy`            | All competitions                                   |
| `FlagTriangleRight` | Flags: the page, and a flag waiting on a challenge |
| `LayoutDashboard`   | A competition's overview                           |
| `ListTodo`          | All challenges                                     |
| `CircleAlert`       | Needs attention; in red, an error                  |
| `Bot`               | Agents, and an agent                               |
| `Network`           | Supervisors, and a supervisor                      |
| `AppWindow`         | A tmux window of a supervisor's workers            |
| `Users`             | Members                                            |
| `NotebookText`      | Prompts                                            |
| `Settings`          | Settings                                           |
| `PanelLeft`         | Show or hide the sidebar                           |

`Flag` is a competition, and `FlagTriangleRight` a flag found on a challenge.

### Message kinds

| Kind       | Icon            |
| ---------- | --------------- |
| Discussion | `MessageSquare` |
| Finding    | `Lightbulb`     |
| Progress   | `TrendingUp`    |
| Blocker    | `OctagonAlert`  |
| Request    | `HandHelping`   |

Each takes its kind's color ([Color](/design/color/#colors-that-carry-meaning)).

### Flag statuses

Each status has its own glyph, not only its own color.

| Status         | Icon            |
| -------------- | --------------- |
| Pending        | `CircleDot`     |
| Submitting     | A spinner       |
| Rate limited   | `Hourglass`     |
| Error          | `TriangleAlert` |
| Correct        | `CircleCheck`   |
| Already solved | `BadgeCheck`    |
| Incorrect      | `CircleX`       |
| Dismissed      | `Ban`           |

The open statuses, pending, rate limited and error, sit on a warning tint.

## Glyphs Centrum draws

- **Progress states**, in `ProgressStateIcon.svelte`: a 14 px glyph in a 16 px
  slot. A hollow circle is No one, a half-filled circle In progress, a ring
  with a pause mark Stalled, and a filled check Done. A blocked challenge adds
  a red dot on the glyph's corner.
- **Freshness**, in `FreshnessIndicator.svelte`: an 8 px dot beside "last seen
  …", filled green when an agent was seen recently, filled amber when it is
  stale, and a hollow gray ring when it was never seen.
- **Avatars**: a person is a circle of initials, or their Gravatar, and an
  agent a rounded square with the `Bot` glyph
  ([Color](/design/color/#generated-hues)).
