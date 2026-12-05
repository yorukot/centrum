# AGENTS.md: web app

Rules for `frontend/`. The root [AGENTS.md](../AGENTS.md) applies too.
[README.md](README.md) has the page map and the component inventory.

## Stack

SvelteKit 2 as a single-page app (`ssr = false`, built by adapter-static and served by the Go server),
Svelte 5, TypeScript 5.9, Vite 8, Tailwind CSS 4, bits-ui 2, openapi-fetch,
Lucide icons (`@lucide/svelte`), and marked with DOMPurify for Markdown. The
package manager is pnpm, pinned in `mise.toml` and in `packageManager` in
`package.json`.

## Newer than your training data

These versions are recent, and older patterns don't work here. When you aren't
sure about an API, read the installed package in `node_modules`, or use the
svelte-code-writer skill (`.agents/skills/`).

- **Svelte 5 runes only:** `$state`, `$derived`, `$effect`, and `$props`.
  `svelte.config.js` forces runes mode, so `export let` and `$:` are compile
  errors. Events are attributes, such as `onclick`, not `on:click`, and
  content is passed as snippets (`{#snippet}`, `{@render}`), not slots.
  `{@attach}` adds behavior to an element, as `Markdown.svelte` does.
- **`$app/state`, not `$app/stores`:** `page` is an object (`page.url`), not a
  store (`$page`).
- **Reactive collections** come from `svelte/reactivity`, such as `SvelteSet`
  and `SvelteMap`. ESLint's `svelte/prefer-svelte-reactivity` reports a plain
  `Map` or `Set`, so a transient local one needs a scoped disable comment.
- **Tailwind CSS 4** has no `tailwind.config.js`: the theme is CSS, in the
  `@theme inline` block of `src/app.css`. Tailwind's default palette and
  shadows are removed (`--color-*: initial`, `--shadow-*: initial`), so
  `bg-blue-500` and `shadow-md` don't exist.
- **Icons come from `@lucide/svelte`**, not `lucide-svelte`. The root layout
  sets their defaults once, with `setLucideProps` from
  `@lucide/svelte/context`.
- **bits-ui 2:** a `child` snippet gets `props` to spread on your own element
  (see [Gotchas](#gotchas)).
- **ESLint 10** reads the flat config, `eslint.config.js`.

## Rules

- **Everything renders in the browser** (`ssr = false` in
  `src/routes/+layout.ts`). The Node server serves the app's shell and static
  files, and doesn't proxy `/api`. In production, Caddy serves it and the API
  on one origin; in development, Vite proxies `/api` to `CENTRUM_BACKEND_URL`
  (default `http://127.0.0.1:8080`).
- **API calls go through `$lib/api`**, as [The API layer](#the-api-layer)
  says. Its types are generated from `openapi.yaml`: run `mise run gen:api`
  after the spec changes, and never edit `src/lib/api/schema.d.ts`.
- **Trust what is already guaranteed** (see "Check at the boundary, trust
  inside" in the root AGENTS.md). Don't use `?.` or `??` on a value whose type
  can't be null, and don't check the shape of a successful response: the spec
  types it. Check what can come from elsewhere: `toProblem()` checks an error
  body with `isProblem()`, because a proxy in front of the API can answer with
  something that isn't problem details, and `Persisted` takes a `validate`
  function for what it reads back from `localStorage`.
- **Follow [Wording](../docs/src/content/docs/design/wording.md)** for every
  word the interface shows: Centrum never claims that an agent is running.
- **Follow [the design system](../docs/src/content/docs/design/overview.md)**,
  the `design/` pages of the docs site. [Color](../docs/src/content/docs/design/color.md)
  lists every token with its utility,
  [Typography](../docs/src/content/docs/design/typography.md) the type scale,
  and [Space, shape and motion](../docs/src/content/docs/design/space-and-shape.md)
  the sizes, radii, shadows, and focus rings.
  [The design system in code](#the-design-system-in-code) adds what only the
  code needs.
- **Wrap every app page in `<Page>`** (`$lib/components/shell/Page.svelte`),
  with `breadcrumbs` and, as needed, `heading`, `actions`, `toolbar`, and
  `aside`. It renders the 44px header, sets `<title>`, and lays out the 40px
  toolbar and the right aside. Settings pages use
  `<SettingsPage title description>` with `SettingsSection` and
  `SettingsRow`.
- **Keyboard first.** Every list gets `useListNavigation`. Every important
  action gets a palette command and, where it makes sense, a shortcut, shown
  in tooltips (`<Button tooltip shortcut>`) and menus
  (`<DropdownMenu.Item shortcut>`). [The keyboard system](#the-keyboard-system)
  has the API, and the docs site's
  [Keyboard](../docs/src/content/docs/product/keyboard.md) every shortcut.
- **Times** use `<RelativeTime date>`. It ticks from one shared 15-second
  clock (`clock.now`) and shows the absolute time in a tooltip.
- **`agents_md` is a secret.** Never store it (in a store or `localStorage`)
  or log it, and drop it when its dialog closes. On plain HTTP the browser has
  no clipboard API, so `copyText` (`$lib/utils/clipboard.ts`) falls back to a
  hidden textarea inside the open dialog (outside it, bits-ui's focus trap
  steals focus and nothing is copied) and `execCommand('copy')`. When that
  fails, the preview opens with its text selected and a "Press ⌘C" hint.
- **Look up the platform first.** Before you build UI, CSS, or browser-side
  logic, search the modern-web-guidance skill (`.agents/skills/`) for a native
  feature, such as `<dialog>`, popover, or anchor positioning, before you add
  JavaScript or a dependency. A component in `$lib/components/ui/` or a rule
  of the design system still wins over a guide.
- **Internal links are plain `href`s.** ESLint's
  `svelte/no-navigation-without-resolve` is off: the app is served at `/`,
  and the UI kit takes hrefs as props.

## Where code goes

```
src/
  app.html                 applies the saved theme before the first paint
  app.css                  Tailwind's entry: the @theme mapping, base styles, utilities
  lib/
    styles/tokens.css      every color and shadow token, for both themes
    styles/markdown.css    prose styles for <Markdown>
    components/
      ui/                  the generic kit, with no domain knowledge
      domain/              Centrum's own display components, such as status badges
      shell/               the sidebar, the page header, Page and SettingsPage, the logo
    keyboard/              the shortcut registry, the command palette, list navigation
    api/                   the openapi-fetch client, problem details, the SSE client, schema.d.ts
    stores/                app (session, workspace), theme, selection (current competition), sidebar, Persisted<T>
    features/              a page's building blocks, one folder per area:
      challenges/          progress states, the list model, display options, rows, toolbar, merging, the form dialog, actions
      challenge/           the detail page: timeline data, messages, activity, composer, files, properties
      agents/              creating agents (one or many), the AGENTS.md handoff, tokens, rotation
      assignments/         assigning and unassigning, and their pickers
      prompts/             the prompt editor dialog, list and copy helpers
      flags/ competitions/ teams/ common/
    types/domain.ts        enum unions, constant arrays, and labels from the spec
    utils/                 cn, time formatting, the shared clock, debounce, Resource, markdown, dom
  routes/
    +layout.svelte         global providers: tooltips, keyboard, toasts, theme
    +error.svelte          the status page (retry, go home)
    (app)/                 the signed-in shell, sidebar and content; / redirects home
    (auth)/                /login, /register, /invite/[code], /join
    design/                the design system's review page (not in the navigation; made-up data only)
```

## The design system in code

[Where it lives](../docs/src/content/docs/design/overview.md#where-it-lives)
says where the tokens, the components, and the `/design` page are, and how to
add a token.

- **Merge classes with `cn()`** (`$lib/utils`): `clsx` with `tailwind-merge`,
  extended with the theme's own names, so `shadow-popover` isn't taken for a
  color. When you add a size, shadow, or spacing name to the theme, add it to
  `src/lib/utils/cn.ts` too.
- **Utilities beyond the tokens**, from `app.css`: `focus-ring`,
  `focus-ring-inset`, `overlay-hover`, and `overlay-active`
  ([Focus and hover](../docs/src/content/docs/design/space-and-shape.md#focus-and-hover)),
  `tabular` ([Numbers](../docs/src/content/docs/design/typography.md#numbers)),
  and `no-scrollbar`.
- **The theme** is `theme` from `$lib/stores`. Read `theme.preference`
  (`'light' | 'dark' | 'system'`, saved in `localStorage['centrum:theme']`) or
  `theme.resolved`, and set it with `theme.preference = 'dark'`.
  `theme.cycle()` steps through the preferences. The script in `app.html`
  applies the theme before the first paint, and a `data-theme` attribute
  themes a subtree, as `/design` and the Appearance previews do.

## The API layer

`$lib/api` holds the typed client for `/api/v1`. `Schema<'ChallengeSummary'>`
is the type of any schema in the spec.

```ts
import { api, unwrap, ApiError, notifyError, type Schema } from '$lib/api';

// Typed calls; the base URL is /api/v1, credentials are included, X-Centrum-Client: web is sent.
const page = await unwrap(
	api.GET('/competitions/{competitionId}/challenges', {
		params: { path: { competitionId }, query: { category: 'Web' } }
	})
);

// unwrap() throws ApiError (RFC 9457 problem details) on failure; { toast: true } also shows a toast.
try {
	await unwrap(api.POST('/challenges/{challengeId}/messages', { params, body }), { toast: true });
} catch (e) {
	if (e instanceof ApiError && e.is('validation')) fieldErrors = e.fieldErrors;
}
```

- **`ApiError`** has `problem` (the full problem details), `status` (0 for a
  network error), `code` (the problem's `type` without
  `urn:centrum:problem:`, such as `validation`, `not-found`, or `csrf`),
  `fieldErrors` (`{ field: message }`), and `is(code)`. Its `message` is the
  problem's `detail` or `title`. `notifyError(error, title?)` shows a toast
  for any error.
- **CSRF:** every request sends `X-Centrum-Client: web`, and a JSON body gets
  `application/json`. For an upload, pass a `FormData` body and let the
  browser set the multipart boundary: don't set `Content-Type` yourself.
- **A 401** from any endpoint except `/auth/*`, `/invites/*`, `/info`, and
  `/health` redirects to `/login?redirect=…`.
- **Realtime:** `realtime.connect(teamId)` opens `GET /api/v1/events`, the
  workspace's events (`team_id` is optional and isn't sent). The `(app)`
  layout connects once. `realtime.on('message.created', (e) => …)` returns
  its unsubscribe function, so it works directly in an `$effect`.
  `realtime.state` (`idle | connecting | open | reconnecting | closed`) and
  `realtime.lastEventAt` are reactive. After an error it reconnects with
  jittered exponential backoff (1 to 30 seconds), and at once when the page
  becomes visible or the network comes back. There is no replay, so register
  `realtime.onReconnect(refetch)` to reload what you show. The events include
  `challenge.merged` and `challenge.unmerged`, `agent.assigned`,
  `prompt.updated`, and `flag.created` and `flag.updated` (the full `Flag`;
  the layout refetches the open count and toasts agents' proposals).
  `realtime.listen([...])` can deliver names that aren't in
  `RealtimeEventType` to `onAny` handlers.
- **The current competition** is `selection.competitionId`
  (`$lib/stores/selection.svelte.ts`, saved). Switch it with
  `app.selectCompetition(id)`, which also reloads what depends on it.

### Session state

`app` (`$lib/stores/app.svelte.ts`) holds the signed-in user, the workspace
(`app.workspace`: its id, its name, and your role), the server's info, the
workspace's active competitions, and the current competition's categories and
challenges (the sidebar's list).

- There is one workspace per installation and no team switching. The API
  still calls it a team, but `team_id` is optional everywhere and the web app
  never sends it: `app.teamId` is used only in `/teams/{teamId}` paths.
  `workspaceOf(me)` (`$lib/api/workspace.ts`) reads `workspace` from
  `GET /me`, and is null when you aren't a member.
- `src/routes/(app)/+layout.ts` calls `app.load(fetch)` once. A 401 goes to
  `/login?redirect=…`, and a user outside the workspace goes to `/join`.
  `app.home` is the current competition's challenge list, or `/competitions`;
  `/` redirects there.
- The `(app)` layout connects realtime for `app.teamId`. It refreshes the
  sidebar's list (debounced) on `challenge.*`, `participation.updated`,
  `message.created`, `agent.assigned`, merge, and sync events, and every
  minute, and reloads everything after a reconnect.
- `app.thresholds` gives `stall_after_seconds` and
  `unanswered_request_after_seconds` from `GET /info`, for the interface's
  text.
- Pages read `app.workspace`, `app.competition`, `app.isAdmin`, and so on, and
  call `app.selectCompetition(id)`, `app.refreshCompetitions()`,
  `app.refreshChallenges()`, or `app.refreshMe()` after a change.
  `app.reset()` runs on login and logout.

### Loading data in pages

- **`Resource<T>`** (`$lib/utils/resource.svelte.ts`) has `data`, `error`,
  `loading`, `reload({ silent })`, `set`, and `clear`. It drops stale
  responses and runs the fetcher untracked, so an effect reruns only for what
  it reads itself:

  ```ts
  const challenges = new Resource(() => unwrap(api.GET('/competitions/{competitionId}/challenges', …)).then((r) => r.items));
  $effect(() => { void competitionId; untrack(() => { challenges.clear(); void challenges.reload(); }); });
  ```

  Call `reload({ silent: true })` for a background refresh, such as after a
  realtime event: it keeps the current rows on screen and ignores a failed
  refresh.

- **`LoadError`** (`$lib/features/common`) is the error state of a page or a
  section, with friendly words for 404, 501, and network errors, and a Retry
  button. Pair it with `Skeleton` or `SkeletonList` while loading, and
  `EmptyState` for an empty list.
- **Realtime in a page:** subscribe in an `$effect`, debounce refetches with
  `debounce()` from `$lib/utils`, and always add `realtime.onReconnect(...)`.
- **Links to a message** are `/challenges/{challengeId}?message={messageId}`,
  built by `copyChallengeLink(id, messageId)`. Timeline items have
  `id="message-{id}"`: the page loads older pages until the message is there,
  scrolls to it, highlights it, and removes the parameter.
- **Optimistic updates** are used only where undoing one is simple: Mark
  solved and Mark unsolved in the list. Sends show the server's response; the
  composer sends an `Idempotency-Key` per draft, so a retry after a timeout
  can't post twice.

### Merging

The merge fields are in the spec: read them directly. Summaries have
`merged_into_id`, `workspace_challenge_id`, and `merged_count`; the detail has
`merged_into` and `merged_challenges`; messages have `origin_challenge_id`.
`$lib/features/challenges/merge.ts` has `mergeChallenge` and
`unmergeChallenge`, which retry a `409 conflict` from a concurrent merge, and
`onMergeEvent(handler)` for `challenge.merged` and `challenge.unmerged`.

## The keyboard system

`$lib/keyboard`. `KeyboardRoot`, in the root layout, installs one `keydown`
listener and the palette and help dialogs.

- **Bindings:** `'mod+k'` (⌘ on macOS, Ctrl elsewhere), `'shift+x'`, `'g c'`
  (a sequence: the second key must come within 1.5 seconds), `'?'`, `'['`,
  `'escape'`, `'arrowdown'`. An array gives alternatives:
  `['j', 'arrowdown']`. `formatBinding()` and `<Kbd keys>` draw each
  platform's key caps.
- **Scopes:** shortcuts register in the `'app'` scope by default. A dialog
  pushes `'modal'`, which pauses the app's shortcuts while it is open; use
  `useShortcutScope(name, () => active)` for your own modal surface.
  Shortcuts are ignored while you type in an input and while a menu or a
  listbox has focus, unless `allowInInput` is set.
- **Imperative API:** `shortcuts.register(opts)` and
  `commands.register(list)` return an unregister function. `palette.show()`
  and `shortcutHelp.show()` open the dialogs.

```svelte
<script lang="ts">
	import { useShortcut, useCommands, useListNavigation } from '$lib/keyboard';
	import { Link } from '@lucide/svelte';

	// A shortcut lives while the component is mounted. Pass a function to make it reactive.
	useShortcut({
		keys: 'c',
		description: 'Compose message',
		group: 'Challenge',
		handler: () => composer?.focus()
		// allowInInput?: boolean, scope?: string ('app' default, '*' = always),
		// when?: () => boolean, hidden?: boolean; return false from handler to decline.
	});

	// Commands appear in ⌘K. A command with `shortcut` is also bound globally.
	useCommands(() => [
		{
			id: 'challenge.copy-link',
			label: 'Copy challenge link',
			group: 'Challenge',
			icon: Link,
			keywords: ['url', 'share'],
			shortcut: 'shift+l',
			when: () => !!challenge,
			run: () => copyLink()
		}
		// href: '/x' navigates; children: () => Command[] opens a nested page (as "Change theme…" does).
		// Also available: priority, hint, placeholder, bindShortcut: false.
	]);

	// Lists: j/k/↑/↓, Home/End, Enter opens, x toggles selection, shift+x selects a range, Esc clears.
	const nav = useListNavigation({
		items: () => rows, // only the rows that are visible (respect collapsed groups)
		getId: (row) => row.id,
		onOpen: (row) => goto(`/challenges/${row.id}`)
	});
</script>

{#each rows as row (row.id)}
	<ListRow {...nav.rowProps(row)} onclick={() => nav.focus(row.id)}>…</ListRow>
{/each}
<!-- nav.focusedItem, nav.selected (SvelteSet), nav.selectedItems, nav.isSelected(id) -->
```

## Gotchas

- `page.url.pathname` is typed against the routes that exist, so comparing it
  with a route that doesn't exist yet fails `svelte-check`. Create the route
  first, or compare with a `string` variable.
- The `props` of a bits-ui `child` snippet include `data-state`. Buttons style
  `data-[state=open]` as pressed, which is right for a menu's trigger. On
  `Dialog.Close` and `Popover.Close`, spread the props, then set
  `data-state={undefined}`.
- Inside a bits-ui item, the `children` prop collides with the item's own
  `children` snippet. That is why menu checkbox and radio items render a
  `labelContent` snippet inside.
- In dev, Tailwind adds the utilities of a new file only when an existing
  module changes. When a new file's classes are missing, save a file that
  imports it, or restart the dev server. Production builds scan everything.
- `localhost` resolves to `::1` first on some machines, so the proxy defaults
  to `127.0.0.1:8080`. `CENTRUM_BACKEND_URL` overrides it.
- The `/api` proxy forces `Accept-Encoding: identity` and `no-transform`, so
  Server-Sent Events aren't buffered or compressed. Keep that if you change
  `vite.config.ts`.

## Checks

`mise run lint:web` runs svelte-check, which fails on warnings, Prettier, and
ESLint, and `mise run fmt:web` formats. The web app has no tests yet.
