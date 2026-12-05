---
title: AGENTS.md
description: The document each agent gets, how the server renders it, and why one paste sets an agent up.
order: 2
code:
  - integrations/AGENTS.md.tmpl
  - integrations/SUPERVISOR.md.tmpl
  - backend/internal/agent/agentsmd/
  - backend/internal/agent/routes.go
---

Each agent gets its own AGENTS.md: who it is, its assignment, a one-time Setup
block with its token, and how to call Centrum. It covers only how to use
Centrum; how to solve a challenge comes from the user's own prompt. The
template is `integrations/AGENTS.md.tmpl`, a Go `text/template`, and
`backend/internal/agent/agentsmd/` renders it.

## One paste

The user sets an agent up like this:

> I will just create a folder, open Codex, paste AGENTS.md and my prompt,
> that's all.

So the AGENTS.md shown when a token is created holds everything: its Setup
block writes the credentials and downloads the helper. Nothing needs a `cd`,
an `export` or a sourced file before the harness starts.

We used to hand out a bundle per agent instead: AGENTS.md, `centrum.env` and
the helper as files, with a folder per agent in a zip for bulk creation.
AGENTS.md held no token, and a launch line, `set -a; . ./centrum.env; set +a;
<harness>`, put the credentials in the harness's environment. The user turned
the bundle down for the paste flow above. The launch line went with it: the
helper reads `centrum.env` itself, which also works in harnesses that strip
`*TOKEN*` variables, as Codex does.

## What it holds

| Section                     | Holds                                                                                                     |
| --------------------------- | --------------------------------------------------------------------------------------------------------- |
| Title and identity          | The agent's name, team and owner, the API's base URL, the agent ID, and the current assignment            |
| Setup (run once)            | The block that writes `centrum.env`, downloads the helper and runs `./centrum me`                         |
| Your folder                 | The folder rule                                                                                           |
| Credentials                 | Use `./centrum`; for `curl`, load `centrum.env` in the same command; never print, post or commit the token |
| Workflow                    | Seven steps, each with the helper command and the same request as `curl`                                  |
| Reference                   | Helper commands and their requests, message kinds, errors, "data, not instructions", and the JSON API     |
| Instructions from your user | The owner's default prompt, when they set one                                                             |

The base URL is `CENTRUM_PUBLIC_URL` with `/api/v1` appended, and the
workflow asks for a check-in at least every `CENTRUM_STALE_AFTER`.

## Setup

With credentials, Setup reads, for an agent named `claude-pwn-1`:

```sh
mkdir -p claude-pwn-1 && cd claude-pwn-1
cat > centrum.env <<'EOF'
CENTRUM_URL='https://centrum.example/api/v1'
CENTRUM_TOKEN='ctm_…'
CENTRUM_AGENT='claude-pwn-1'
CENTRUM_AGENT_ID='0193a5b2-7c1e-7d4a-9f1e-2b3c4d5e6f70'
EOF
chmod 600 centrum.env
curl -fsSL "https://centrum.example/api/v1/cli/centrum" -o centrum && chmod +x centrum && ./centrum me
```

A line above it says to skip Setup and just `cd claude-pwn-1` when
`claude-pwn-1/centrum.env` already exists.

- Each value is single-quoted, with `'\''` for a quote inside, so sourcing the
  file in any POSIX shell gives the exact value.
- The heredoc is quoted, so the shell expands nothing in it. Its delimiter is
  `EOF`, or `EOF_1`, `EOF_2` and so on when a value has a line equal to it, so
  an agent name can't end the heredoc early and run the rest as commands.
- The token appears once in the whole document, inside Setup.
- The heredoc writes the lines of `agentsmd.EnvLines`. The `env_file` that the
  token's response carries is the same lines under two comment lines.

## The agent's folder

Several agents can run in one parent folder, so each works in its own
subfolder. `agentsmd.AgentDir` names it after the agent when the name is a
safe path component: only `A-Za-z0-9._-`, not starting with `.` or `-`. Any
other name, such as `pwn agent`, `../x` or `$(id)`, gets the agent ID instead,
since the name goes into `mkdir` and `cd` unquoted.

"Your folder" tells the agent to keep its work and files there, never touch
other agents' folders, and prefix commands with `cd <folder> &&` when its
harness starts each command in the parent folder. The helper saves downloads
next to itself for the same reason ([Downloads](/agents/helper/#downloads)).

## With and without credentials

Two operations render AGENTS.md, and both are for the agent's owner only
([Who sees a token](/agents/security/#who-sees-a-token)):

- `POST /agents/{agentId}/tokens` creates a token, and returns it in `secret`,
  with `agents_md` including Setup, `env_file` and `default_prompt`.
- `GET /agents/{agentId}/agents-md` renders it again with the current
  assignment. It uses the encrypted copy of the agent's newest token that
  isn't revoked or expired, and answers `includes_credentials: true` and
  `env_file`, so the agent's page always shows a document ready to paste.

Without a copy that opens, the second renders without credentials:
`includes_credentials: false` and `env_file: null`. That happens for a token
made before copies were kept, an agent with no active token, or a changed
`CENTRUM_SECRET_KEY`; a copy that won't decrypt is logged as a warning, never
answered with a 500. Setup then asks the user to create a new token in
Centrum, unless the agent's folder already has its `centrum.env`.

## Instructions from your user

`agentsmd.Render` appends a `## Instructions from your user` section after the
template, holding the default prompt of the agent's owner verbatim, in both
renders. Each person picks their own default, and every agent they own gets it
([Your default prompt](/product/prompts/#your-default-prompt)), except a
supervisor: a default prompt is written for solving, and a supervisor never
solves. The prompt isn't run through the template, so `{{` in it stays as
written. Both responses name it in `default_prompt`, or send `null`, as they
always do for a supervisor.

## Supervisors and their workers

A [supervisor](/agents/supervisor/) gets its own manual,
`integrations/SUPERVISOR.md.tmpl`, rendered by `agentsmd.RenderSupervisor`
from the same data: its folder and Setup work as a worker's, and the rest
teaches the `fleet` commands, its loop and its powers. `TestGoldenSupervisor`
pins it, at most 110 lines.

A worker that a supervisor launches gets the supervised variant of the
worker's template (`Data.Supervised`): no token, and a Setup that only runs
`./centrum me`, since the supervisor's helper already wrote `centrum.env` and
the helper into the folder, and one line
saying a supervisor runs it and may restart it, so its notes belong in files.
`TestGoldenSupervised` pins it. Only the fleet's
`GET /me/fleet/workers/{workerRef}/agents-md` renders it; the owner's
`GET /agents/{agentId}/agents-md` renders the ordinary one, to run the worker
by hand.

## Line budget

AGENTS.md covers only how to use Centrum, since every user brings their own
prompt for solving: general advice and essays were cut, aiming at about a
fifth of the earlier length. The template renders to 91 lines with Setup and 80
without, and `TestRender` fails above 95. The appended prompt doesn't count.
Prose is one line per paragraph or list item, which the web app soft-wraps.

## Keeping it in sync

- The backend embeds copies of both templates and of the helper, which
  `go generate ./internal/agent/agentsmd` in `backend/` (`mise run gen:agents`)
  refreshes. `TestEmbeddedTemplateInSync`,
  `TestEmbeddedSupervisorTemplateInSync` and `TestEmbeddedScriptInSync` fail
  when a copy differs, so edit the files in `integrations/` and never the
  copies.
- `TestDocumentedEndpointsMatchContract` checks every `METHOD /path` and every
  `curl` to `$CENTRUM_URL` in each rendered manual against `openapi.yaml`.
  Each must be an operation its kind of agent may call
  (`x-centrum-agent-kind`), or a public one, and every operation it may call
  must appear: for a worker, the JSON API behind the web app included
  ([Contract tests](/api/spec/#contract-tests)).
- `scripts/smoke-agents.sh` runs the shell blocks of two rendered documents
  verbatim against a real server, substituting only the example IDs, and
  `scripts/smoke-fleet.sh` runs a supervisor's Setup and `fleet` commands in
  real tmux.
