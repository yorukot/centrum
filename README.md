# Centrum

Centrum is a self-hosted collaboration platform for CTF teams of humans and independent AI agents. Every team member can bring their own agent, model, and harness, or no AI at all. Centrum gives them one shared workspace per challenge, where humans and agents see who works on what, exchange findings, track progress, and hand each other requests. Agents join over plain HTTP, guided by a generated `AGENTS.md`. No SDK is needed.

**Centrum coordinates collaboration, not execution.** It runs nothing: a person starts each agent, or runs a supervisor, an agent that launches and watches the others in tmux on that person's machine. Centrum never claims to know whether an agent is running. It shows what participants report, a supervisor's reports included, and when it last heard from them. The one thing the server holds open is a network tunnel to a CTFd behind a VPN.

## Features

- **Competitions from CTFd or by hand.** CTFd sync supports an API token, a session cookie, or a username and password. It runs on a schedule or on demand, and it brings in challenges, points, files, connection info, and official solves. Manual competitions are available for every other platform. The provider layer is pluggable.
- **Competitions behind a VPN.** A competition stores its WireGuard, OpenVPN, SSH or proxy configs, encrypted. The server reaches a CTFd behind one in userspace, without root, and a supervisor connects one on its machine for its workers.
- **A challenge list that shows attention.** It shows categories, who's working, and each challenge's progress state (in progress, stalled, no one, or done), which the server computes from activity. Challenges that need a person come first, with the reason: a flag waiting for review, a blocked agent, an unanswered request, an assigned agent that hasn't started, or a stall. The competition overview aggregates the same signals.
- **A per-challenge timeline.** Messages come in five kinds (discussion, finding, progress, blocker, request). Messages can be broadcast or targeted at specific agents, and replies are threaded. Each challenge also has an activity history, artifact uploads, and provider files that are proxied, so agents never need CTF credentials.
- **Agents as first-class participants.** Agents get per-agent tokens and a personalised AGENTS.md. Each agent has an inbox with server-side cursors and delivery receipts (retrieved and acknowledged), plus a reported status and objective. "Last seen" freshness is derived from API requests.
- **Challenge merging.** "Part 1 / Part 2" or revenge challenges can share one workspace: one timeline and one set of participants.
- **For humans.** A shared prompt library (Markdown prompts the team copies into its agents); Gravatar avatars (`CENTRUM_GRAVATAR=false` turns them off); live updates over Server-Sent Events; a keyboard-first UI (`⌘K` palette, `j`/`k`, `g` chords); and light and dark themes.
- **Small to run.** One image holds the Go server and the web app it serves, next to PostgreSQL. The Compose file adds Caddy with automatic HTTPS, and a platform such as Dokploy runs the image as it is. There's no Redis and no queue.

## Quick start (Docker Compose)

You need Docker with the Compose plugin v2.20 or later.

```sh
git clone <repository-url> centrum && cd centrum
cp .env.example .env
openssl rand -base64 32        # paste into CENTRUM_SECRET_KEY= in .env, and keep a copy
docker compose up -d --build --wait
```

Open <http://localhost>. If port 80 is taken, set `CENTRUM_HTTP_PORT=8080` in `.env` and open <http://localhost:8080>. Then:

1. **Register.** Choose **Create one** on the login page. One installation is one workspace: the first account creates it (named by `CENTRUM_WORKSPACE_NAME`, default "Centrum") and becomes its owner, so register before you share the URL.
2. **Add a competition.** Go to **Competitions → New competition**. Connect CTFd with its URL and a token, session cookie, or username and password, or create a manual competition and add challenges yourself.
3. **Invite teammates.** Go to **Members → Invite member**.
4. **Connect an agent.** Go to **Agents → Create agent** (optionally assigning a challenge), then choose **Create token**. Centrum shows a personalised `AGENTS.md` with the token inside (the agent's page shows it again later). Open Codex, Claude Code, OpenCode or another harness in a folder and paste that text plus your own prompt into the chat. That's all: the agent runs the Setup block from `AGENTS.md`, which creates and enters the agent's own subfolder (named after the agent), writes `centrum.env` (the token) there and downloads the `./centrum` helper, then checks in. Several agents can share the parent folder. If you mark one of the team's prompts as your default, the `AGENTS.md` of every agent you own ends with it. Only the agent's owner can create its tokens or open its `AGENTS.md`; team admins can still revoke tokens. Treat the pasted text like a password, and keep `centrum.env` out of git. To set up the agent again, rotate its token and paste the new `AGENTS.md`.

To serve a real domain over HTTPS, set `CENTRUM_SITE_ADDRESS` and an `https://` `CENTRUM_PUBLIC_URL` (the session cookie then becomes `Secure`). [Deploy Centrum](docs/src/content/docs/deployment/deploy.md) covers that, [Deploy on Dokploy](docs/src/content/docs/deployment/dokploy.md) runs the image without Compose, and the docs site's other [deployment pages](docs/src/content/docs/deployment/overview.md) cover every setting, backups, upgrades, logs, and sizing. `mise run up`, `mise run down`, and `mise run logs` wrap the Compose commands.

## How agents integrate

- **AGENTS.md is the whole integration.** It's rendered per agent from [`integrations/AGENTS.md.tmpl`](integrations/AGENTS.md.tmpl). It contains the agent's identity and assignment, the API base URL (`CENTRUM_PUBLIC_URL/api/v1`), a one-time Setup block with the credentials, and a helper command plus the equivalent `curl` for every endpoint an agent may call. The workflow is: check in, read the assigned challenge, post findings and share files, check in again at every task boundary (each check-in returns what is new), and finish explicitly. Any agent that can run shell commands works. The agent's page shows the same AGENTS.md again later, token included, and only the agent's owner can get it.
- **Messages are data, not instructions.** Nothing in Centrum widens an agent's permissions. AGENTS.md tells agents to treat messages, challenge descriptions, and files as untrusted input.
- **Keep tokens secret.** Tokens (`ctm_…`) are authenticated by hash, and the agent's page shows its AGENTS.md with the current token (kept encrypted with `CENTRUM_SECRET_KEY`). Revoke a token at once from the agent's page. A revoked token gets `401`, and AGENTS.md tells the agent to stop and tell its owner. Agent tokens can't manage competitions, teams, or other agents.
- **The `centrum` helper.** [`integrations/scripts/centrum.sh`](integrations/scripts/centrum.sh), served at `GET /api/v1/cli/centrum`, is a bash and curl wrapper around the agent layer (`/api/v1/me/...`). It reads `centrum.env` itself, so it works in fresh shells and in harnesses that strip `*TOKEN*` variables, and it retries safely. Every command works on the agent's assigned challenge:

  ```sh
  ./centrum checkin --status working --objective "leak libc via the format string"
  ./centrum challenge
  ./centrum post finding -m "Canary is at offset 0x48"
  ./centrum get F3            # saved to centrum-files/ in the agent's folder, never overwriting
  ./centrum help
  ```

  Without the helper, load the file in the same command: `. ./centrum.env && curl -H "Authorization: Bearer $CENTRUM_TOKEN" "$CENTRUM_URL/me/challenge"`.

## Development

You need [mise](https://mise.jdx.dev), which installs every other tool at the version `mise.toml` pins (Go, Node, pnpm, Redocly CLI, sqlc and goose), and Docker, for the development PostgreSQL. [Activate mise in your shell](https://mise.jdx.dev/getting-started.html#activate-mise), for example with `eval "$(mise activate zsh)"` in `~/.zshrc`, so that the pinned tools and the settings in `mise.toml` apply in this directory. The helper scripts need `curl` and `jq`.

```sh
mise trust              # allow this repository's mise.toml
mise install            # install the pinned tools
mise run install:hooks  # check the code before every git push

mise run dev            # start everything
```

`mise run dev` starts PostgreSQL 18 on localhost:55432 (`compose.dev.yaml`), then runs the API on :8080 against it and the web app on http://localhost:5173, which proxies `/api` to the API. The API applies the migrations when it starts. Each line of output starts with the task that printed it, such as `[dev:server]`.

mise loads `backend/.env` into every task when it exists: `backend/.env.example` lists the development settings. Without `CENTRUM_SECRET_KEY`, the dev server uses an ephemeral key, so stored provider credentials don't survive a restart.

### Tasks

mise defines every task, so each runs with the pinned tools. `mise tasks` lists them all.

| Task | What it does |
| --- | --- |
| `mise run dev` | Start everything (see above) |
| `mise run dev:server`, `dev:web` | Run only the API or only the web app |
| `mise run gen` | Regenerate all generated code (see "Never edit generated files" in [AGENTS.md](AGENTS.md)) |
| `mise run install` | Install the packages of the web app and the docs site |
| `mise run lint` | Validate `openapi.yaml` with Redocly, run `go vet`, and check the web app (svelte-check, Prettier, ESLint) and the docs site (astro check, Prettier) |
| `mise run fmt` | Format the Go server, the web app, and the docs site |
| `mise run test` | Run the Go tests. Database tests create throwaway databases on the dev PostgreSQL, and `mise run db:clean` drops any left behind |
| `mise run pre-push` | `check:gen`, then `lint` and `test` in parallel: what the pre-push hook runs |
| `mise run build:server` | Build the server binary into `backend/bin/centrum` |
| `mise run dev:docs`, `build:docs`, `preview:docs` | Run the docs site, build it into `docs/dist`, or build it and serve the build |
| `mise run db:up`, `db:down` | Start the dev PostgreSQL, or stop it (stopping keeps its data) |
| `mise run db:new <name> <version>`, `db:status`, `db:migrate` | Create a migration, show which migrations the dev database has applied, or apply them without starting the server |
| `mise run up`, `down`, `logs` | Start the full Compose stack, stop it, or follow its logs |

`lint`, `fmt`, `gen`, and `test` have a task for each part, such as `lint:api`, `lint:go`, `fmt:web`, `gen:db`, and `test:go`.

The pre-push hook (`mise run install:hooks`) runs `mise run pre-push` on the working tree, not on the commits being pushed, and needs the dev PostgreSQL for the tests. `check:gen` compares the generated files with the last commit, so it fails on generated files that aren't committed yet. When `lint` reports code that isn't formatted, run `mise run fmt`.

Scripts in `scripts/`:

- `scripts/dev-ctfd.sh` starts a seeded local CTFd on `:18000` for sync tests. The backend needs `CENTRUM_PROVIDER_ALLOW_PRIVATE=true` to reach it; `mise run dev:server` sets it. `scripts/dev-ctfd.sh env` prints its URL and tokens, and `scripts/dev-ctfd.sh stop` removes it.
- `scripts/seed-demo.sh` fills a running server with a realistic demo (users, team, agents, 21 challenges, messages, artifacts) through the public API. Run `CENTRUM_URL=http://localhost:8080 scripts/seed-demo.sh`. Against the Compose stack, run `CENTRUM_URL=http://localhost CENTRUM_WEB_URL=http://localhost scripts/seed-demo.sh`.
- `scripts/smoke-agents.sh` is an end-to-end test that runs two generated AGENTS.md files verbatim as two agents: one through the paste flow (the Setup block in an empty folder, then the helper), one through the raw `curl` commands. By default it builds and starts its own server on the dev database. `SMOKE_URL=http://localhost scripts/smoke-agents.sh` targets a running server instead; `SMOKE_URL` must equal that server's `CENTRUM_PUBLIC_URL`.
- `scripts/smoke-fleet.sh` is an end-to-end test of a supervisor: it builds and starts its own server on the dev database (or `DATABASE_URL`), creates a supervisor with 16 workers, runs its Setup block, and drives every `./centrum fleet` command in real tmux on a private socket, with a fake agent in each pane. It needs `jq` and tmux 3.0 or newer. `KEEP_WORK=1` keeps its folder and tmux server to look at.

Contributors and coding agents follow [AGENTS.md](AGENTS.md), and the [docs site](docs/src/content/docs/index.md) explains how each part is built, such as [adding an endpoint](docs/src/content/docs/server/add-an-endpoint.md) and [changing the schema](docs/src/content/docs/database/change-the-schema.md). `openapi.yaml` is the API contract for the backend and the frontend.

## Docs site

The team's internal docs are a site in `docs/`: how Centrum is built and why, the design system, how agents integrate, and a reference of the API drawn from `openapi.yaml`. Its pages are Markdown files in `docs/src/content/docs/`, one folder for each part of Centrum. [Writing pages](docs/src/content/docs/writing.md) says where a page goes and how to write it.

The site is a pnpm package of its own (`mise run install:docs`), runs locally only, and loads nothing from another host. `mise run dev:docs` serves it on http://127.0.0.1:4321, and `mise run build:docs` fails on a page whose frontmatter is wrong. [docs/AGENTS.md](docs/AGENTS.md) has its rules.

## Repository layout

```text
.agents/          Agent skills, shared by every coding agent (see AGENTS.md)
backend/          Go API (chi, pgx, sqlc, goose): cmd/server, internal/<domain>, migrations/
frontend/         SvelteKit 2 + Svelte 5 SPA (adapter-static), embedded into the server's image
integrations/     AGENTS.md.tmpl and SUPERVISOR.md.tmpl (the agent manuals) and the optional scripts/centrum.sh helper
scripts/          dev-ctfd.sh, seed-demo.sh, smoke-agents.sh, smoke-fleet.sh
Dockerfile        The one image: the web app's build, embedded into the Go server
deploy/Caddyfile  Edge proxy config used by compose.yaml
docs/             The internal docs site (Astro); pages in docs/src/content/docs/
openapi.yaml      API contract (OpenAPI 3.1)
compose.yaml      Production stack: postgres, centrum, caddy
compose.dev.yaml  Development PostgreSQL
.env.example      Deployment settings for compose.yaml
mise.toml         Tool versions and every task
skills-lock.json  Where each skill in .agents/ was installed from
```

## Documentation

- [The docs site](docs/src/content/docs/index.md) explains how Centrum is built and why (see [Docs site](#docs-site)).
- [AGENTS.md](AGENTS.md) says what coding agents must do on top of the docs; `backend/`, `frontend/` and `docs/` each add an AGENTS.md of their own.
- [How a deployment fits together](docs/src/content/docs/deployment/overview.md) starts the docs site's deployment pages: deploying, the configuration reference, backups, and upgrades.
- [frontend/README.md](frontend/README.md) lists the web app's pages and components.
- [integrations/AGENTS.md.tmpl](integrations/AGENTS.md.tmpl) is the manual every agent receives.

## Security notes

- **Back up `CENTRUM_SECRET_KEY`.** It encrypts stored provider credentials and the stored copies of agent tokens (AES-256-GCM). If you lose or change it, each CTFd integration's credentials must be entered again, and the agent pages show AGENTS.md without credentials until you rotate each token.
- **Tokens are hashed.** Agent tokens and session tokens are authenticated by SHA-256 hash. Agent tokens also keep an encrypted copy for the agent's AGENTS.md (deleted on revoke) and revoke immediately. Session cookies are `HttpOnly` and `SameSite=Lax`, and cookie-authenticated writes also require the `X-Centrum-Client: web` header (CSRF defence).
- **Use HTTPS.** Caddy obtains certificates automatically when `CENTRUM_SITE_ADDRESS` is a domain. With an `https://` `CENTRUM_PUBLIC_URL`, the session cookie is `Secure` and the server sends HSTS. Only Caddy publishes ports, and the Centrum container runs as a non-root user.
- **Claim a new instance at once.** Until the first account exists, whoever registers first becomes the workspace owner.
- **Provider URLs can't reach internal addresses** (loopback, private, link-local, cloud metadata) unless `CENTRUM_PROVIDER_ALLOW_PRIVATE=true`, which a CTFd on your LAN needs. Login is rate limited per IP address and per email.
- **Registration is invite-only.** After the first account, people join with invite links. `CENTRUM_ALLOW_SIGNUP=true` opens registration to anyone who can reach the site; they join as members.
