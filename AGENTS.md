# AGENTS.md

Instructions for coding agents working in this repository. Read
[README.md](README.md) first: it has the quick start and the main tasks. This
file adds what an agent needs and can't easily get from the code or the
README. `backend/AGENTS.md`, `frontend/AGENTS.md`, and `docs/AGENTS.md` add
the rules for each part.

Centrum is a self-hosted collaboration platform for CTF teams of humans and AI
agents. It gives each challenge one shared workspace, where people and agents
see who works on what, post findings and hand each other requests. Agents join
over plain HTTP, guided by a generated AGENTS.md. Centrum coordinates
collaboration and runs nothing: a person starts each agent, or runs a
supervisor, an agent that launches and watches the others on that person's
machine. The one thing the server holds open is a network tunnel to a CTFd
behind a VPN (`docs/src/content/docs/server/tunnels.md`).

## The repository

| Path | What it holds |
| --- | --- |
| `backend/` | The Go API: chi, pgx, sqlc and goose. `cmd/server`, one package per domain in `internal/`, and the migrations |
| `frontend/` | The web app: a SvelteKit 2 and Svelte 5 single-page app, with Tailwind CSS 4 and Lucide icons |
| `openapi.yaml` | The API contract (OpenAPI 3.1), for the backend, the web app and agents |
| `integrations/` | The templates of every agent's AGENTS.md, a worker's and a supervisor's, and the optional `centrum` helper script |
| `docs/` | The internal docs site (Astro): how Centrum is built and why, with a reference of the API |
| `scripts/` | A seeded local CTFd, demo data, and end-to-end smoke tests |
| `practice/` | A small practice CTF for testing Centrum end to end. It holds flags and solutions: keep agents under test out of it |
| `Dockerfile`, `compose.yaml`, `deploy/` | The production image (the Go server with the web app embedded) and the Compose stack: PostgreSQL, Centrum, and Caddy |
| `compose.dev.yaml` | The development PostgreSQL |
| `mise.toml` | The pinned tools and every task: `mise tasks` lists them |
| `.agents/`, `skills-lock.json` | The agent skills, and where each was installed from (see [Agent skills](#agent-skills)) |

| Doc | What it covers |
| --- | --- |
| [The docs site](docs/src/content/docs/index.md) | How Centrum is built, and why: every page, in `docs/src/content/docs/`. `mise run dev:docs` serves it |
| [How Centrum is built](docs/src/content/docs/how-centrum-is-built.md) | How the parts fit together, and why each choice that spans them was made |
| [Writing pages](docs/src/content/docs/writing.md) | Where a page goes and how to write it |
| [backend/AGENTS.md](backend/AGENTS.md) | The Go server's rules for agents |
| [frontend/AGENTS.md](frontend/AGENTS.md) | The web app's stack, rules, and code conventions |
| [docs/AGENTS.md](docs/AGENTS.md) | The docs site's stack and rules |
| [integrations/AGENTS.md.tmpl](integrations/AGENTS.md.tmpl) | The manual every worker agent receives |
| [integrations/SUPERVISOR.md.tmpl](integrations/SUPERVISOR.md.tmpl) | The manual a supervisor receives |
| [README.md](README.md) | What Centrum does, how to run it, and its tasks |

## Before you report a change as done

Run tasks through mise, so the pinned versions are used.

1. Read your diff again and delete every check for a state that can't happen
   (see "Check at the boundary, trust inside" under [Rules](#rules)).
2. If you changed a source of generated code, run `mise run gen`.
3. Run `mise run lint` and `mise run test`, and `mise run build:docs` after a
   change to the docs site. Report failures as they are.

Don't use `mise run pre-push` for this: its `check:gen` fails until the
generated files are committed.

## Agent skills

Skills live in `.agents/skills/`, one folder each, for every coding agent.
There is no `.claude/` directory.

- Most agents, such as Codex and Cursor, read `.agents/skills/` themselves.
- Claude Code reads only `.claude/skills/`. Instead, `mise.toml` sets
  `CLAUDE_CODE_PLUGIN_DIRS` to `.agents/`, and Claude Code loads it as a plugin
  named `.agents`, with skills named `.agents:<name>`, such as
  `.agents:golang-testing`. Start Claude Code in a shell where mise is
  activated, or with `mise x -- claude`.

Add and update skills with the `skills` CLI, which records each skill's source
in `skills-lock.json`:

```sh
npx skills add <owner/repo> --skill <name> --agent codex --yes
npx skills update -p -y
```

`--agent codex` stands for every agent that reads `.agents/skills/`. Don't add
`--agent claude-code`: it writes the skill to `.claude/skills/` as well. The
exceptions are the `kiss` and `writing-docs` skills: they were written by
hand, have no entry in `skills-lock.json`, and you change them by editing
their files in `.agents/skills/`.

Most skills are general advice written for other projects. When one conflicts
with this repository's docs (README.md, the AGENTS.md files, and the pages of
the docs site), follow the docs. For example, golang-testing suggests testify
and mocks, which this project doesn't use, and supabase-postgres-best-practices
covers Supabase features, such as row-level security, that this project
doesn't have.

## Engineering philosophy: KISS

Prefer the simplest maintainable solution that fully satisfies the actual
requirements. Minimize unnecessary abstractions, dependencies, layers,
configuration, and speculative future-proofing, but never sacrifice
correctness, security, or clarity for shorter code. Apply the `kiss` skill for
non-trivial implementation, architecture, refactoring, and code review
decisions.

## Docs

The docs live on the docs site, as Markdown pages in
`docs/src/content/docs/`, one folder for each part of Centrum: `agents/`,
`api/`, `database/`, `deployment/`, `design/`, `product/` and `server/`, with
"How Centrum is built" (`how-centrum-is-built.md`) above them. README.md and
the AGENTS.md files stay where they are. A code comment points at a page by
its path from the repository's root, and at a section by its heading:
`(docs/src/content/docs/agents/helper.md, "Downloads")`. The other way, a
page lists the code it explains in its `code` frontmatter, so searching the
docs for a path finds the pages about it:
`grep -rl 'internal/agentapi' docs/src/content/docs`.

For non-trivial changes or design investigations, apply the `writing-docs`
skill (`.agents/skills/writing-docs/SKILL.md`). Before you change behavior,
read the pages about the code you change. When its behavior or design changes,
update them in the same change: say why it is built this way, what that costs,
and what failed, not how you wrote it. Don't write docs for trivial changes,
and don't invent reasons for past decisions. Handoff notes, research notes and
reports go in the git-ignored `tmp/`, never in git; a skill that writes into
the working directory writes there too.

Record a decision only after the maintainer agrees to it (see
[Decisions](#decisions)).

## Rules

- **Design the API in the spec first.** `openapi.yaml` is the contract for the
  backend and the web app: change it, then the code on both sides, in the
  same change.
  - The backend's request and response types in `backend/internal/api/` are
    written by hand, and `backend/internal/api/contract_test.go` fails when a
    struct and the schema of the same name differ.
    `backend/internal/server/contract_test.go` checks that every operation is
    routed, with the access its `security` and `x-centrum-agent-kind`
    say.
  - The web app's types are generated from the spec: run `mise run gen:api`.
  - An endpoint that agents call is documented in
    `integrations/AGENTS.md.tmpl`, or `integrations/SUPERVISOR.md.tmpl` for a
    supervisor's, too, and
    `backend/internal/agent/agentsmd/contract_test.go` checks it against the
    spec.
- **Never edit generated files**, and commit them with their sources.
  `mise run gen` regenerates them all, and `mise run check:gen` fails when a
  committed one is out of date with its source:

  | Generated | From | Task |
  | --- | --- | --- |
  | `backend/internal/store/*.go` | `backend/migrations/` and `backend/internal/store/queries/` | `gen:db` |
  | `frontend/src/lib/api/schema.d.ts` | `openapi.yaml` | `gen:api` |
  | `backend/internal/agent/agentsmd/AGENTS.md.tmpl`, `SUPERVISOR.md.tmpl` and `centrum.sh` | `integrations/AGENTS.md.tmpl`, `integrations/SUPERVISOR.md.tmpl` and `integrations/scripts/centrum.sh` | `gen:agents` |

  The server embeds the last three copies; its tests fail when a copy differs
  from its source.
- **Register every problem type.** An error's type is
  `urn:centrum:problem:<slug>`. Add a new slug as a `Problem…` constant, with
  its title, in `backend/internal/httpapi/problem.go`, and list it in the
  description of the `Problem` schema in `openapi.yaml`.
- **Change the schema with a new migration.** Goose never runs an applied
  migration again, so an edit to one never reaches a database that has run
  it. Add a migration with a working Down section instead, as
  [Change the schema](docs/src/content/docs/database/change-the-schema.md)
  says. Only comments in an applied migration may change.
- **Format files as `.editorconfig` says:** 2-space indentation, but tabs in
  Go, the Caddyfile and `.svelte`, `.ts`, `.js` and `.json` files; LF line
  endings, a final newline, and no trailing whitespace outside Markdown.
- **The repository is English only:** code, comments, docs, commit messages
  and the text of the UI.
- **Check at the boundary, trust inside.** Check data where it comes in: a
  request (decoding it, then the domain's rules), the configuration (at
  startup), a response from an outside service such as a CTFd, an uploaded
  file, and what the browser stores or reads from the URL. The web app's
  `Persisted`, for example, checks what it reads back from `localStorage`.
  Inside, trust what the types, the spec, the database's constraints, and the
  callers already guarantee. Before you add a check, read the callers.
  - Don't write a fallback, such as a default value or an early return, for a
    state that can't happen. If it happens, it's a bug: a panic or a thrown
    error finds it sooner than a value that hides it.
    `httpapi.MustPrincipal` panics on a route that has no principal, instead
    of answering for nobody.
  - Don't test a defensive branch with input that can't occur: the test keeps
    the branch alive.
  - `backend/AGENTS.md` and `frontend/AGENTS.md` give more examples.
- **Don't guard against what isn't there.** Add no lint rule, ignore entry, or
  setting whose only job is to block something removed or never used, such as
  a ban on a library we dropped: if it comes back, it's because we decided so.
  `.editorconfig`, for example, has no section for a Makefile, since the
  repository has none. Don't propose checks against editing applied
  migrations either; the maintainer watches that. Keep a guard only for what
  comes back by itself, such as `runes: true` in `frontend/svelte.config.js`,
  which turns the `export let` and `$:` that agents reach for into compile
  errors.

## Decisions

Every design decision in this project is discussed with the maintainer before
it is made. When a task needs a decision that the docs and the code don't
settle, such as a new dependency, a new pattern, or a change to a convention,
stop and ask. Don't choose a default yourself.

Every rule in these docs can change, including the ones in this file. A rule
records the best choice so far, not a fixed law. Don't defend a design only
because a rule says so: when a rule makes something worse, say what it costs
and propose a change. Change a rule only after the maintainer agrees.

## Commits

- Commit or push only when you are asked to.
- Use [Conventional Commits](https://www.conventionalcommits.org/): `feat:`,
  `fix:`, `docs:`, `chore:`, and so on, with an optional scope such as
  `feat(frontend):`. Write the summary in the imperative mood, in 72
  characters or less.
- Put one logical change in each commit.
- Don't add trailers: no `Co-Authored-By`, no "Generated with" line.
- Never skip the pre-push hook with `git push --no-verify`. If the hook fails,
  fix the cause, or report the failure and stop.

## Keeping the docs current

When a change makes something in a doc wrong, such as a task, a rule, or a
behavior, update that doc in the same change. The docs are README.md, the
AGENTS.md files, and the pages of the docs site (see [Docs](#docs)).
