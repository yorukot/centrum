---
title: Writing pages
description: Where a page goes, what kind of page it is, and how to write it.
order: 2
icon: pencil
code:
  - docs/src/content.config.ts
  - docs/src/lib/nav.ts
  - docs/src/lib/mermaid.ts
---

Every page is a Markdown file in `docs/src/content/docs`. Its path is its
address: `agents/helper.md` is `/agents/helper/`. A folder is a group in the
sidebar, which folds; a new folder needs its group's name and icon in
`docs/src/lib/nav.ts`.

## Where a page goes

Folders follow the parts of Centrum, such as `agents/`, `server/` and
`database/`. A page goes in the folder of what it explains. Each thing is said
on one page, and other pages link to it.

A page does one of three jobs:

| Kind        | The reader wants   | Its title                                         | It holds                                                  |
| ----------- | ------------------ | ------------------------------------------------- | --------------------------------------------------------- |
| Explanation | To understand why  | What it explains: "How an agent joins and works"  | The problem, the design, why, what it costs, what failed  |
| Reference   | To look up a fact  | The thing: "Problem types"                        | Facts in the same shape each time, often in a table       |
| How-to      | To get a task done | The task, verb first: "Add a problem type"        | Numbered steps, then how to check the result              |

A page that does two jobs is two pages: steps move to a how-to, a list of
values to a reference, and each links to the other. Write a tutorial, which
teaches a newcomer step by step, only when one is asked for.

## Explain why

The code shows what Centrum does; a page says what the code can't. Write the
reason for a choice beside the thing it explains, not in a separate log. For
each choice a reader wouldn't guess, say why it is this way and what it costs.
When something was tried or turned down and someone could suggest it again,
say why it failed.

> A competition provider's HTTP client checks each address as it connects,
> redirects included, not the URL it was given, so a CTFd host can't resolve
> to a public address when it is checked and to a private one when it is
> called. It costs the proxy: provider clients ignore `HTTPS_PROXY`, since
> through a proxy the check would only see the proxy's address.

Say which numbers were measured and which are only expected.

When a choice changes, rewrite the page to say what is true now. Keep the old
way only when someone could fall into it again, in a sentence: "We used to …;
it failed because …". Git keeps the rest, so a page has no dates or statuses.

## Write short

Every sentence should tell the reader something they need. Length isn't the
goal, and neither is covering everything.

- Start with what the reader came for. Don't announce what a page or a section
  is about to say.
- Write for the team. Don't explain what an engineer here already knows, or
  code that reads plainly.
- Use plain, exact words, the active voice, and the present tense: "the server
  sends", not "is sent by the server" or "will send".
- Give a paragraph one subject, and prefer the short sentence.
- Leave out filler and praise, such as "robust", "seamless", "simply" and
  "powerful".
- Use prose to explain, a list for things of one kind, and a table to compare
  things on the same points.
- Add a heading only where a reader would look for one. Don't end a page with
  a summary of it.
- Use bold sparingly, and no callout boxes or separators.
- Show an example when it says the thing faster than a rule.

Not this:

> The frontend leverages a robust routing layer to seamlessly communicate
> with the backend API, ensuring a consistent experience across environments.

But this:

> The web app calls the API on its own origin: Caddy sends `/api/*` to the
> backend.

## Frontmatter

Each page starts with its title. The title is the page's heading, so the page
itself starts with its first paragraph.

```yaml
---
title: The centrum helper
description: One sentence under the title, also shown in search.
order: 3
code:
  - integrations/scripts/centrum.sh
  - backend/internal/agent/agentsmd/
---
```

| Field         | Use                                                    |
| ------------- | ------------------------------------------------------ |
| `title`       | The page's heading and its name in the sidebar         |
| `description` | Optional: one sentence under the title                 |
| `order`       | Optional: its place among its siblings, lowest first   |
| `icon`        | Only at the top of the sidebar: a Lucide icon's name   |
| `code`        | Optional: the files and folders the page explains      |

Pages without an `order` follow those with one, by title. A page at the top of
the sidebar, outside every folder, needs an `icon`; a page in a folder takes
none, since its group has one. An icon's name is Lucide's, in kebab-case, as
on [lucide.dev](https://lucide.dev/icons/); the build fails on a name Lucide
doesn't have.

### The code a page explains

`code` is how an agent, or anyone, finds the pages about the code they're
about to change: they search the docs for its path, as `writing-docs` says.
List what someone changing that code should read this page for, and nothing
else.

- Write each path from the repository's root. End a folder with `/`; a file
  has none.
- Prefer a folder when the page covers all of it, and files when it covers a
  few. Leave out generated files: list their sources, such as
  `backend/internal/store/queries/` rather than the Go that sqlc writes from
  it.
- A page about something not built yet, or about no code, has no `code`.

The build checks that every path exists. When code moves or goes away,
`mise run build:docs` fails until the pages about it follow, so update the
page's text in the same change.

## Headings

Use `##` for a page's sections and `###` inside them: "On this page" lists
both. Write headings in sentence case.

## Code

Fenced code is colored with the design tokens. Name the language after the
fence.

```go
// NewProblem builds a problem with the default title for slug.
func NewProblem(status int, slug, detail string) Problem {
	title, ok := problemTitles[slug]
	if !ok {
		title = http.StatusText(status)
	}
	return Problem{Type: ProblemTypePrefix + slug, Title: title, Status: status, Detail: detail}
}
```

Press <kbd>Ctrl</kbd> <kbd>K</kbd> or <kbd>/</kbd> to search.

Write a path in the repository as code, from the repository's root:
`backend/internal/agentapi/`. The site can't link to the code, and a full path
lets a search for it find the page.

## Links

Link to another page by its address, and to one of its sections by the
heading's anchor: [Frontmatter](/writing/#frontmatter). The link's text is the
page's title or what it holds, never "here".

## Diagrams

A `mermaid` block becomes a diagram, drawn in the design system's colors. Draw
one when it shows something prose hides, and draw what the code does, with its
error paths:

| Question                                               | Diagram           |
| ------------------------------------------------------ | ----------------- |
| What happens, and where it branches                    | `flowchart`       |
| Who calls whom, and in what order                      | `sequenceDiagram` |
| What states a thing has, and how it moves between them | `stateDiagram-v2` |
| How tables relate                                      | `erDiagram`       |

Keep a diagram to about 12 nodes, and split one that grows past that. The site
colors a diagram, so don't style one. It has rules for the four kinds above;
before a page uses another kind, add its rules to `docs/src/lib/mermaid.ts`.

```mermaid
flowchart LR
  spec[openapi.yaml] -->|contract tests| backend[Go backend]
  spec -->|mise run gen:api| frontend[Web app]
  spec -->|contract test| agentsmd[AGENTS.md template]
  spec --> docs[API page]
```

## Quotes

> A quote or an excerpt sits beside a rule, in muted text.
