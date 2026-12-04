---
title: Space, shape and motion
description: The sizes of the shell, rows and controls, the radii and shadows, and how things move and show focus.
order: 6
code:
  - frontend/src/app.css
  - frontend/src/lib/styles/tokens.css
  - frontend/src/lib/components/shell/Page.svelte
  - frontend/src/lib/components/ui/ListRow.svelte
  - frontend/src/lib/components/ui/Button.svelte
  - frontend/src/lib/components/ui/menu/styles.ts
---

Centrum is dense: 13 px text, 36 px rows, controls of 24 to 32 px, and
spacing on a 4 px grid.

## The shell

| Part                        | Size   | Where it's set                                 |
| --------------------------- | ------ | ---------------------------------------------- |
| Sidebar                     | 224 px | `--sidebar-width`, `w-sidebar`                 |
| Collapsed sidebar, the rail | 52 px  | `SidebarRail.svelte`                           |
| Page header                 | 44 px  | `--header-height`, `h-header`                  |
| Page toolbar                | 40 px  | `Page.svelte`, for filters and display options |
| Side panel                  | 300 px | `Page.svelte`, on challenge and agent pages    |

Every app page is a `Page`: the header with its breadcrumbs and actions, an
optional toolbar, the content, and an optional side panel, which hides on
screens narrower than 1024 px. Below 768 px, the sidebar becomes an overlay
that closes when you navigate.

## Rows and controls

- A list row is 36 px (`--row-height`, `h-row`), or 32 px in a compact list. A
  group header is 36 px too, and sticks while its group scrolls.
- Buttons are 24, 28 or 32 px tall (`xs`, `sm`, `md`), and icon-only buttons
  square at the same sizes. Text fields are 28 or 32 px. A menu item is 32 px.
- Badges are pills, 20 or 24 px tall; chips and filter chips are 20 or 24 px
  with the default radius.

## Radius

| Utility        | Radius | For                                             |
| -------------- | ------ | ----------------------------------------------- |
| `rounded-xs`   | 2 px   | Unused so far                                   |
| `rounded-sm`   | 4 px   | Keys, small parts inside a control              |
| `rounded-md`   | 6 px   | The default: buttons, fields, chips, menu items |
| `rounded-lg`   | 8 px   | Menus, popovers, settings sections              |
| `rounded-xl`   | 12 px  | Dialogs, the command palette                    |
| `rounded-full` |        | Badges, a person's avatar                       |

## Elevation

Only what floats above the page casts a shadow. The shell is flush: the
sidebar and the content share one background, split by the sidebar's 1 px
border. Tailwind's default shadows are removed, leaving three:

- `shadow-popover` for menus, popovers and selects;
- `shadow-dialog` for dialogs and the palette, over a dimming `--overlay`;
- `shadow-xs`, 1 px deep, for raised controls such as secondary buttons and
  fields. The dark theme has none, and its popover and dialog shadows add a
  faint highlight along the top edge.

## Motion

Motion is short, and eases out fast (`--ease-out-expo`,
`cubic-bezier(0.16, 1, 0.3, 1)`).

| Animation   | Length | For                           |
| ----------- | ------ | ----------------------------- |
| `pop-in`    | 120 ms | Menus, popovers, selects      |
| `fade-in`   | 120 ms | Overlays, tooltips            |
| `dialog-in` | 160 ms | Dialogs, the command palette  |
| `sheet-in`  | 200 ms | Sheets, the sidebar overlay   |
| `toast-in`  | 200 ms | Toasts                        |
| `shimmer`   | 1.6 s  | Skeletons while content loads |

When the operating system asks for reduced motion, every animation and
transition finishes at once.

## Focus and hover

Keyboard focus shows a 2 px ring in `--focus-ring`, 1 px outside the element.
Custom controls that hide the browser's outline use `focus-ring`, and rows and
items that fill their container use `focus-ring-inset`, which draws it inside.

Hover tints are translucent (`--surface-hover`, `--surface-active`). On a
control with its own background, `overlay-hover` and `overlay-active` lay the
tint over it rather than replacing it. Scrollbars are thin, and their thumb
shows more strongly on hover.
