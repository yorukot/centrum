---
title: Overview
description: How Centrum is built, and why.
order: 0
icon: book-open
---

This is the team's own site, for reading how Centrum is built: the technical
decisions and their reasons, the design system, how the product's screens
behave, and how agents work with Centrum.
[How Centrum is built](/how-centrum-is-built/) says how the parts fit
together, and each part has a group in the sidebar:

| Part                                | What it covers                                                                               |
| ----------------------------------- | -------------------------------------------------------------------------------------------- |
| [Agents](/agents/overview/)         | How an agent joins and works: its AGENTS.md, the `centrum` helper, the agent API, and tokens |
| [API](/api/spec/)                   | How `openapi.yaml` is the contract, the errors the API sends, and its live events            |
| [Database](/database/overview/)     | The schema, its migrations and queries, and how to change it                                 |
| [Deployment](/deployment/overview/) | The containers of an installation, and how to deploy one                                     |
| [Design](/design/overview/)         | The design system: color, type, the logo, icons, space and wording                           |
| [Product](/product/overview/)       | How the product behaves, screen by screen, and why                                           |
| [Server](/server/structure/)        | How the Go server is built: sign-in, configuration, sync, live updates, progress and flags   |

The [API](/api/) page lists every endpoint of the API, drawn from
`openapi.yaml`. It is a reference only: it sends no requests.

The site runs on your machine: `mise run dev:docs` starts it on
http://127.0.0.1:4321. Press <kbd>Ctrl</kbd> <kbd>K</kbd> or <kbd>/</kbd> to
search it.

To add or change a page, see [Writing pages](/writing/).
