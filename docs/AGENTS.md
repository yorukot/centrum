# AGENTS.md: docs site

Rules for `docs/`, the team's internal docs site. The root
[AGENTS.md](../AGENTS.md) applies too.

## Stack

Astro 7, static output, with Tailwind CSS 4. The API page is Scalar, and
diagrams are Mermaid. The site is a pnpm package of its own, beside
`frontend/` (`mise run install:docs`), and runs locally only:
`mise run dev:docs` serves it on http://127.0.0.1:4321, and
`mise run preview:docs` builds it and serves the build.

Search is ours: `src/pages/search.json.ts` turns every section of every page
into a record, and `src/lib/search.ts` searches them in the browser with
MiniSearch. The dev server and the build run the same code, so search works in
both. Pagefind indexes only the built site, so with it search would be dead in
the dev server, where the site is mostly read.

Moving between pages doesn't reload them: Astro's `ClientRouter` swaps the
page in and keeps the sidebar, search and the theme toggle
(`transition:persist`), and it prefetches a page when its link is hovered.
Reloading each page makes the fonts arrive after the first paint over the
network, and the text jumps as they swap in. So:

- A script that works on the page runs on `astro:page-load`, which fires for
  the first page and each page swapped in, not when its module loads.
- The sidebar is the same element on every page: its current page is styled by
  `aria-current`, which `src/layouts/Doc.astro` moves, and its scroll is
  carried over the swap.
- The API page loads in full, without the router: Scalar mounts once per
  document.

## Where things go

- **Pages** are Markdown files in `src/content/docs/`. A page's path is its
  URL, and a folder is a group in the sidebar, one for each part of Centrum,
  with its name and icon in `src/lib/nav.ts`. A page at the top of the
  sidebar needs an `icon` in its frontmatter: a Lucide icon's name, which
  `src/content.config.ts` checks. A page's `code` lists the paths it
  explains, which `src/content.config.ts` checks exist. "Writing pages"
  (`src/content/docs/writing.md`) says where a page goes and how to write it.
  Apply the `writing-docs` skill when you write one.
- **The layout** is the site's own, in `src/layouts/` and `src/components/`,
  built from the web app's tokens: no docs framework or theme.
- **The API page** (`src/pages/api.astro`) draws `openapi.yaml` from the
  repository's root. It is a read-only reference: Scalar's "Test request"
  button and its API client are off. The API sends no CORS headers, so the
  browser won't let a page on this site's origin read its responses, and
  people authenticate with the session cookie of the web app's origin. A
  tester would only show errors. To try an endpoint, call a running server
  with curl or the `centrum` helper. The examples' server is
  `http://localhost:8080`, where `mise run dev:server` serves the API.

## The docs and the app

The site shares Centrum's brand with the web app, not its layout or its type
scale. It shares the tokens, fonts, icons and logo, and reads them from
`frontend/`. It differs where reading at length differs from working in an
app:

- **One surface.** The header, sidebar and page all sit on `bg`, the app's
  main panel color, split by borders.
- **A reading scale.** Body text is 16/28 and headings are larger, with their
  own names in `src/styles/docs.css` (`text-doc-body`, `text-doc-h2` …),
  because the app's 13px scale is for dense interfaces. The article is 36rem
  wide, which keeps lines of body text near 72 characters.
- **Sans headings, a serif title.** A page's title is Newsreader; its h2 and
  h3 are Inter, the app's sans. Newsreader is the site's own, self-hosted from
  `@fontsource-variable/newsreader`: the app has no serif.

## Rules

- **Follow the web app's design system.** The colors are the tokens in
  `frontend/src/lib/styles/tokens.css`, which `src/styles/docs.css` imports by
  path, never copies. Its Tailwind names are the app's, from
  `frontend/src/app.css`, so classes read the same in both: `bg-surface`,
  `text-muted`, `border-border`. Add a name from `app.css` when you need one.
  Spacing is Tailwind's 4px scale, as in the app. The site's own layout and
  reading names, such as `w-sidebar` and `text-doc-body`, are in `docs.css`.
- **Icons** are Lucide, the app's set: `Icon.astro` draws them from
  `lucide-static`, at the app's size and stroke.
- **The logo** is the app's: `Logo.astro` reads the mark and its colors from
  `frontend/src/lib/components/shell/Logo.svelte`, and the wordmark's
  Audiowide from `frontend/static/fonts/`.
- **Style other tools through their variables**, as `src/styles/docs.css`
  does for Shiki, `src/lib/mermaid.ts` for Mermaid, and
  `src/styles/scalar.css` for Scalar. Don't override their internal classes.
- **Nothing leaves the machine.** Load no script or font from another host,
  and keep Scalar's agent, telemetry and developer tools off. `mise.toml`
  turns off Astro's telemetry.
- **Format with Prettier**, as `prettier.config.js` and `/.editorconfig` say:
  `mise run lint:docs` checks it, and `mise run fmt:docs` fixes it. Pages
  in `src/content/` follow `.editorconfig` only: Prettier would rewrap their
  tables.
- `public/favicon.svg` is a copy of `frontend/static/favicon.svg`.
