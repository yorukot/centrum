---
title: Keyboard
description: Every shortcut, the command palette, and the rules that keep keys from firing while you type.
order: 8
code:
  - frontend/src/lib/keyboard/
  - frontend/src/lib/components/shell/AppCommands.svelte
---

Every list moves with the keyboard, every important action is a command in
the palette, and most have a key. Tooltips and menus show an action's key, and
<kbd>?</kbd> lists the shortcuts of the page you're on.

## How keys behave

- <kbd>⌘</kbd> is <kbd>Ctrl</kbd> outside macOS.
- Typing in a field, or moving through an open menu or list box, owns the
  plain keys, so they don't fire there. <kbd>⌘</kbd> <kbd>K</kbd> works
  everywhere, in a field or a dialog too.
- A sequence such as <kbd>g</kbd> <kbd>c</kbd> needs its second key within
  1.5 s.
- An open dialog, the palette included, pauses the page's shortcuts.
- A page's shortcut wins over a global one with the same key.
- <kbd>/</kbd> focuses the page's filter field. On a page without one, the key
  does nothing.

## Everywhere

| Key                       | Does                        |
| ------------------------- | --------------------------- |
| <kbd>⌘</kbd> <kbd>K</kbd> | Open the command palette    |
| <kbd>?</kbd>              | Show the keyboard shortcuts |
| <kbd>/</kbd>              | Focus the list's filter     |
| <kbd>[</kbd>              | Show or hide the sidebar    |
| <kbd>g</kbd> <kbd>c</kbd> | Go to Competitions          |
| <kbd>g</kbd> <kbd>f</kbd> | Go to Flags                 |
| <kbd>g</kbd> <kbd>a</kbd> | Go to Agents                |
| <kbd>g</kbd> <kbd>m</kbd> | Go to Members               |
| <kbd>g</kbd> <kbd>p</kbd> | Go to Prompts               |
| <kbd>g</kbd> <kbd>s</kbd> | Go to Settings              |

## Lists

Challenges, agents, flags, competitions, prompts, members and a supervisor's
workers share these keys.

| Key                             | Does                                |
| ------------------------------- | ----------------------------------- |
| <kbd>j</kbd> or <kbd>↓</kbd>    | Next item                           |
| <kbd>k</kbd> or <kbd>↑</kbd>    | Previous item                       |
| <kbd>Home</kbd>, <kbd>End</kbd> | First item, last item               |
| <kbd>Enter</kbd>                | Open the item                       |
| <kbd>x</kbd>                    | Select the item                     |
| <kbd>Shift</kbd> <kbd>x</kbd>   | Select a range                      |
| <kbd>Esc</kbd>                  | Clear the selection, then the focus |

Competitions, members and a supervisor's workers can't be selected.

## On a page

| Page            | Key                           | Does                                           |
| --------------- | ----------------------------- | ---------------------------------------------- |
| Challenge list  | <kbd>m</kbd>                  | Merge the focused or selected challenges into… |
| Challenge list  | <kbd>v</kbd>                  | Display options                                |
| Challenge list  | <kbd>⌘</kbd> <kbd>A</kbd>     | Select every visible challenge                 |
| Challenge       | <kbd>c</kbd>                  | Write a message                                |
| Challenge       | <kbd>f</kbd>                  | Enter a flag                                   |
| Challenge       | <kbd>m</kbd>                  | Merge into another challenge                   |
| Composer        | <kbd>⌘</kbd> <kbd>Enter</kbd> | Send                                           |
| Composer        | <kbd>Esc</kbd>                | Cancel an empty reply and leave the field      |
| Agents          | <kbd>c</kbd>                  | Create agents                                  |
| Agents          | <kbd>Shift</kbd> <kbd>c</kbd> | Create a supervisor                            |
| Agents          | <kbd>v</kbd>                  | Display options                                |
| Agents          | <kbd>⌘</kbd> <kbd>A</kbd>     | Select every listed agent                      |
| Supervisor      | <kbd>c</kbd>                  | Write an instruction (its owner)               |
| Flags           | <kbd>s</kbd>                  | Submit the focused flag                        |
| Flags           | <kbd>y</kbd>, <kbd>n</kbd>    | Mark the focused flag correct, incorrect       |
| Flags           | <kbd>d</kbd>                  | Dismiss the focused or selected flags          |
| Flags           | <kbd>o</kbd>                  | Open the flag's challenge                      |
| Flags           | <kbd>⌘</kbd> <kbd>A</kbd>     | Select every listed flag                       |
| Prompts         | <kbd>c</kbd>                  | New prompt                                     |
| Prompt editor   | <kbd>⌘</kbd> <kbd>Enter</kbd> | Save                                           |
| Members         | <kbd>i</kbd>                  | Create an invite link (owners and admins)      |
| New competition | <kbd>⌘</kbd> <kbd>Enter</kbd> | Create the competition                         |

On Flags, <kbd>Enter</kbd> shows a flag's details rather than opening a page.

## The command palette

<kbd>⌘</kbd> <kbd>K</kbd> opens the palette. It lists the app's commands and
those of the page you're on, grouped, and ranks them by how well their label
matches what you type, then by their other words. Among the app's commands are
the Go to commands, Create competition, Create agent, Create supervisor,
Invite member, New prompt, Switch competition…, Change theme…, Toggle sidebar
and Log out. Some commands, such as Switch competition… and Group by…, open a
page of choices; <kbd>Backspace</kbd> in an empty field or <kbd>Esc</kbd> goes
back.

The palette searches commands only, never content: team search was removed
([What stays out](/product/overview/#what-stays-out)).
