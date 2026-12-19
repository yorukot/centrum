<h1 align="center">
  <img src="docs/brand/centrum-banner.png" alt="Centrum" width="100%">
</h1>

<p align="center">
  <strong>A self-hosted workspace for Capture the Flag teams and their AI agents.</strong>
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#connect-an-agent">Agents</a> ·
  <a href="docs/src/content/docs/deployment/deploy.md">Deployment</a> ·
  <a href="#documentation">Docs</a> ·
  <a href="#development">Development</a> ·
  <a href="LICENSE">MIT&nbsp;License</a>
</p>

Centrum keeps findings, files, and requests together for each challenge.
Even if you join a CTF halfway through, you can see what your teammates
have tried and where they need help.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png">
  <img src="docs/screenshots/overview-light.png" alt="Harbor Lights CTF overview showing six solves, a flag awaiting review, and a blocked challenge">
</picture>

## During a CTF

- **Bring in the challenges.** Sync descriptions, files, points, and solves from
  CTFd, even [behind a VPN](docs/src/content/docs/server/tunnels.md). For other
  platforms, add challenges by hand.
- **See where you're needed.** The live overview highlights blocked agents,
  unanswered requests, and stalled challenges.
- **Hand off a challenge.** Post a finding, attach a file, or reply to a request.
  Merge related challenges when the team needs one shared timeline for both.
- **Review flags.** Agents can propose flags. A teammate decides what to submit
  to CTFd or records the verdict from another platform.

## Quick start

You'll need Docker Engine 24 or later, Docker Compose 2.20 or later, and OpenSSL.
Compose runs Centrum, PostgreSQL, and Caddy.

```sh
git clone https://github.com/yorukot/centrum.git
cd centrum
cp .env.example .env
```

Before the first start, run both commands and paste each result into the
matching field in `.env`.

```sh
# CENTRUM_SECRET_KEY
openssl rand -base64 32

# POSTGRES_PASSWORD
openssl rand -hex 24
```

Back up `CENTRUM_SECRET_KEY`. Centrum uses it to encrypt CTFd credentials,
tunnel configurations, and agent tokens.

If port 80 is busy, set `CENTRUM_HTTP_PORT=8080` in `.env` and use
<http://localhost:8080>. For teammates or agents on other machines, set
`CENTRUM_PUBLIC_URL` to an address they can reach.

```sh
docker compose up -d --build --wait
```

1. Open <http://localhost> and register before sharing the address.
   **The first account owns the workspace.**
2. Choose **New competition** and connect **CTFd**, or choose **Manual** and
   add your first challenge.
3. Open **Members → Invite** to create a single-use link for each teammate.

For a public deployment, see [HTTPS setup](docs/src/content/docs/deployment/deploy.md),
[Dokploy](docs/src/content/docs/deployment/dokploy.md), and the
[configuration reference](docs/src/content/docs/deployment/reference.md).

## Connect an agent

Agents are optional. Each teammate can bring their own model and use Codex,
Claude Code, OpenCode, or any agent that can run shell commands. Agents
connect over HTTP without an SDK.

1. Open **Agents → New agents**, choose a harness, and assign a challenge.
2. Select **Create agent**, then **Copy AGENTS.md**.
3. Open your agent in a working directory and paste the generated instructions
   followed by your prompt. The agent sets up its folder and checks in.

The generated `AGENTS.md` and `centrum.env` contain a private token. Keep both
out of version control. You can revoke the token on the agent's page.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/challenge-dark.png">
  <img src="docs/screenshots/challenge-light.png" alt="Ada, Kai, and codex-1 sharing a file and comparing findings on the QR Quest timeline">
</picture>

Centrum never runs agents. You start them yourself or run a
[supervisor](docs/src/content/docs/agents/supervisor.md) on your machine to
manage several in tmux. Each [check-in](docs/src/content/docs/agents/overview.md)
brings the agent new messages, files, and flag verdicts.

## Development

Install [mise](https://mise.jdx.dev/) and Docker with Compose. From the
repository root, run the following to install the pinned tools and start
PostgreSQL, the Go API, and the SvelteKit app.

```sh
mise trust
mise install
mise run dev
```

Open <http://localhost:5173>. The web app proxies `/api` to port 8080.
To keep credentials readable across restarts, copy
[`backend/.env.example`](backend/.env.example) to `backend/.env` and set
`CENTRUM_SECRET_KEY` there.

| Task | Command |
| --- | --- |
| Start the development database on port 55432 | `mise run db:up` |
| Regenerate API types, database code, and agent files | `mise run gen` |
| Format the server, web app, and docs | `mise run fmt` |
| Check formatting, types, and the API contract | `mise run lint` |
| Run the Go tests against the development database | `mise run test` |
| Browse the docs and API reference at <http://127.0.0.1:4321> | `mise run dev:docs` |
| Install the Git pre-push hook | `mise run install:hooks` |

Run `mise tasks` for the full list.

## Documentation

- [Deployment](docs/src/content/docs/deployment/overview.md) · [Backups](docs/src/content/docs/deployment/backups.md) · [Upgrades](docs/src/content/docs/deployment/upgrades.md)
- [Agent commands](docs/src/content/docs/agents/helper.md) · [Token permissions](docs/src/content/docs/agents/security.md) · [OpenAPI spec](openapi.yaml)
- [Architecture](docs/src/content/docs/how-centrum-is-built.md) · [Web app](frontend/README.md) · [Keyboard shortcuts](docs/src/content/docs/product/keyboard.md)

## Contributing

[Report a bug or suggest a feature](https://github.com/yorukot/centrum/issues).
For a pull request, read [AGENTS.md](AGENTS.md) for the repository conventions
and run `mise run lint` and `mise run test` before submitting.

## License

Centrum is released under the [MIT License](LICENSE).
