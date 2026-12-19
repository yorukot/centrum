---
title: Logo
description: The seven-blade mark, its colors in each theme, the Audiowide wordmark, and the files that hold them.
order: 3
code:
  - frontend/src/lib/components/shell/Logo.svelte
  - frontend/static/favicon.svg
  - frontend/static/fonts/
  - docs/brand/centrum-icon.svg
  - docs/brand/centrum-banner.png
---

Centrum's logo is a mark of seven blades around an indigo core, drawn on a
256-unit grid, and the wordmark "Centrum" set in Audiowide.

## The mark

Three blades take the soft tone and four the strong one. The two blade tones
swap with the theme, so the dark blades stay visible on dark surfaces. The
core keeps the brand indigo, a little lighter in the dark theme.

| Part          | Light     | Dark      |
| ------------- | --------- | --------- |
| Soft blades   | `#b1b4c2` | `#5e6170` |
| Strong blades | `#25252a` | `#e6e7ec` |
| Core          | `#5761ce` | `#6670dc` |

These are fixed values in the logo's files, not color tokens.

## Files

- `frontend/src/lib/components/shell/Logo.svelte` draws the mark, and the
  wordmark beside it with `wordmark`. `size` is the mark's size in pixels, 20
  by default. It follows the page's theme.
- `frontend/static/favicon.svg` is the favicon. It follows the operating
  system's color scheme, not the theme chosen in Centrum.
- `docs/brand/centrum-icon.svg` is the mark alone, in its light colors.
- `docs/brand/centrum-banner.png` pairs the dark theme's mark and wordmark
  over a night harbor in the repository's README.

The mark appears at the top of the sidebar (22 px, with the wordmark, linking
home), above the sign-in and registration forms (36 px), on the error page
(32 px), and in the header of `/design`.

## The wordmark

The wordmark is "Centrum" in Audiowide, at weight 400, with 0.02em letter
spacing. Its size is 73% of the mark's, and the gap between them 42%.
Audiowide appears nowhere else.

The font is self-hosted at `frontend/static/fonts/audiowide-400.woff2`, under
the SIL Open Font License 1.1, whose text sits next to it.
`frontend/src/app.html` preloads it, and the font face uses
`font-display: block`, so the wordmark waits for Audiowide rather than showing
in Inter first.

The maintainer chose Audiowide after rejecting two other faces: Syne, as
"ugly, doesn't fit our theme", and Geist SemiBold, as "not cool enough".
