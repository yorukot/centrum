---
title: Typography
description: The typefaces, the dense type scale, and how titles, numbers and Markdown are set.
order: 2
code:
  - frontend/src/app.css
  - frontend/src/lib/styles/markdown.css
  - frontend/src/lib/components/ui/Markdown.svelte
---

Centrum sets everything in Inter, and code, keys, flag values and tokens in
JetBrains Mono. Both are variable fonts, bundled with the app through
Fontsource. The wordmark's Audiowide appears only in the
[logo](/design/logo/#the-wordmark).

## Inter

Body text turns on Inter's alternates `cv02`, `cv03` and `cv04`, an open 4, 6
and 9, because they read better at 12 to 13 px, the sizes most of the
interface uses. Code, keys and preformatted text turn these features off.

## The scale

The scale is dense: 13 px body, 12 px secondary text, 11 px labels, and 20 to
24 px titles.

| Utility     | Size / line height | For                                 |
| ----------- | ------------------ | ----------------------------------- |
| `text-2xl`  | 24 / 32 px         | The title of a page about one thing |
| `text-xl`   | 20 / 28 px         | A smaller page title                |
| `text-lg`   | 16 / 24 px         | A section title                     |
| `text-base` | 14 / 20 px         | Emphasis, dialog titles             |
| `text-sm`   | 13 / 20 px         | Body, the default                   |
| `text-xs`   | 12 / 16 px         | Secondary text                      |
| `text-2xs`  | 11 / 16 px         | Labels, keys, badges                |

Text is regular, `font-medium` (500) for labels, section titles and the
current page in the breadcrumbs, and `font-semibold` (600) for page titles.
Titles tighten their letter spacing: `tracking-[-0.018em]` at 24 px and
`tracking-[-0.012em]` at 20 px.

## Titles

A list page, such as the challenge list or Agents, has no title of its own:
the 44 px header shows the breadcrumbs, and the last crumb is the page. A page
about one thing starts with a 24 px title: a competition's overview, a
challenge, an agent within a challenge, a settings page, New competition. An
agent's page and the sign-in pages use 20 px.

## Numbers

The `tabular` utility turns on tabular figures, so the digits of counts,
points and times line up in columns and don't shift as they change. It keeps
Inter's alternates on.

## Markdown

Messages, challenge descriptions, prompts and flag notes render through
`frontend/src/lib/components/ui/Markdown.svelte` with the `.markdown` styles,
at the same 13 px as the rest of the interface, with a line height of 1.6.

- Headings are semibold: 18 px for the first level, 16 and 14 px for the next
  two, and 13 px in the muted color below that.
- Links use `--accent-text`, underlined.
- Inline code is mono on `--bg-muted`; code blocks are 12 px, on
  `--bg-muted`, with a copy button that appears on hover or focus.
- Tables are 12 px, with headers on `--bg-subtle`.
