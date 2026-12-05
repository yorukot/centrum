---
title: Color
description: The color tokens, what each is for, the two themes, and the hues Centrum generates for categories and avatars.
order: 1
code:
  - frontend/src/lib/styles/tokens.css
  - frontend/src/app.css
  - frontend/src/lib/utils/hash.ts
  - frontend/src/lib/stores/theme.svelte.ts
  - frontend/src/app.html
---

Every color in Centrum is a semantic token in
`frontend/src/lib/styles/tokens.css`, with a light and a dark value.
Components never use a raw color; they use the token's Tailwind utility, such
as `bg-surface` or `text-muted`. Tailwind's default palette is removed, so
only these colors exist.

Colors are OKLCH, so hue and lightness stay perceptually consistent. Hover
backgrounds and borders are translucent, so they adapt to whatever surface
they sit on.

## Themes

Light, Dark and System, which follows the operating system and is the
default. People choose in Settings → Appearance, in the account menu, or with
Change theme… and Toggle dark mode in the palette. The choice is saved in this
browser (`centrum:theme`), and a script in `frontend/src/app.html` applies it
before the first paint. `?theme=light`, `dark` or `system` overrides it for
one page load without saving it, for screenshots and reviews.

The theme is a `data-theme` attribute on `<html>`, and any element may set its
own to theme what's inside it, as `/design` does. That works because
`frontend/src/app.css` maps the tokens in `@theme inline`, which keeps each
utility pointing at the variable rather than at a copied value. Transitions
are suspended while the theme switches, so colors swap at once.

## Neutrals

The grays are faintly cool (hue 286).

| Token                                 | Utility                                 | For                                                           |
| ------------------------------------- | --------------------------------------- | ------------------------------------------------------------- |
| `--bg`                                | `bg-bg`                                 | The content and the sidebar, which share it                   |
| `--bg-subtle`                         | `bg-bg-subtle`                          | Group headers, side panels, the page behind everything        |
| `--bg-muted`                          | `bg-bg-muted`                           | Code, keys, inset wells                                       |
| `--surface`                           | `bg-surface`                            | Popovers, menus, dialogs                                      |
| `--surface-hover`, `--surface-active` | `bg-surface-hover`, `bg-surface-active` | A row or item under the pointer; pressed, or the current page |
| `--input-bg`                          | `bg-input`                              | Text fields                                                   |
| `--control`, `--control-border`       | `bg-control`, `border-control-border`   | Secondary buttons, select triggers, segmented controls        |
| `--border`, `--border-strong`         | `border-border`, `border-border-strong` | Dividers and outlines                                         |
| `--text`                              | `text-fg`                               | Text                                                          |
| `--text-muted`                        | `text-muted`                            | Secondary text                                                |
| `--text-faint`                        | `text-faint`                            | Hints, counts, timestamps, placeholders                       |

In the dark theme, `--bg-subtle` is darker than `--bg`, and surfaces get
lighter as they rise.

## Accent

The accent is a muted indigo (hue 277). `--accent` fills primary buttons and
the open-flag count in the sidebar; `--accent-hover` is its hover;
`--accent-fg` is text on it; `--accent-subtle` tints a background;
`--accent-text` colors links and accent text, darker than `--accent` in the
light theme and lighter in the dark one. The focus ring (`--focus-ring`) and
text selection (`--selection-bg`) are the accent, translucent.

## Feedback

| Token                                             | For                                             |
| ------------------------------------------------- | ----------------------------------------------- |
| `--danger`                                        | Errors, destructive menu items, what is blocked |
| `--danger-solid`, `--danger-hover`, `--danger-fg` | Destructive buttons: fill, hover, text          |
| `--success`                                       | A correct flag, a finished import or sync       |
| `--warning`                                       | Warnings, and a stalled challenge               |
| `--info`                                          | Information                                     |

## Colors that carry meaning

| Set             | Tokens                                                                                                    | Shows                                               |
| --------------- | --------------------------------------------------------------------------------------------------------- | --------------------------------------------------- |
| Progress        | `--status-unsolved` (gray), `--status-in-progress` (amber), `--status-solved` (green)                     | No one, In progress, Done; Stalled uses `--warning` |
| Official solve  | `--status-official` (indigo)                                                                              | A solve the CTF confirmed                           |
| Reported status | `--reported-working` (blue), `-idle` (gray), `-blocked` (red), `-finished` (purple)                       | What a participant says it is doing, never verified |
| Freshness       | `--freshness-recent` (green), `-stale` (amber), `-unknown` (gray)                                         | When Centrum last heard from an agent               |
| Health          | `--info` (starting), `--success` (running), `--warning` (stuck, crashed), `--text-faint` (the rest)       | A worker's process, as its supervisor reported it   |
| Message kind    | `--kind-discussion` (gray), `-finding` (amber), `-progress` (blue), `-blocker` (red), `-request` (purple) | A message's kind, on its icon and its bar           |

Progress states also have their own glyphs, and the others come with a word,
an icon or both ([Icons](/design/icons/)). On a challenge, only `blocked` is
red ([Attention](/product/challenges/#attention)).

## Generated hues

Categories and avatars take their hue from a string. Only their lightness and
chroma are tokens, set per theme: `--category-l` and `--category-c` for
categories and agents, `--avatar-l` and `--avatar-c` for people, and
`--avatar-fg` for initials.

- A category's hue is picked by hand for the well-known CTF categories, such
  as web, pwn, rev, crypto, forensics, misc and osint, with their usual
  synonyms, so they stay well apart. Categories come from the provider and can
  be anything, so every other category gets a hue hashed from its name.
- A person's avatar is a circle of initials on a hashed hue, and an agent's a
  rounded square with a bot glyph, tinted with its hue. The hue comes from the
  user's or agent's ID, so it survives a rename.

The hash is FNV-1a of the lowercased string, modulo 360, in
`frontend/src/lib/utils/hash.ts`.
