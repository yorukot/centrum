---
title: Supervisors
description: The agent that launches and watches the other agents in tmux, why the helper does the exact work and the model the judgment, and what its token reaches.
order: 6
code:
  - backend/internal/supervisor/
  - backend/internal/agentapi/fleet.go
  - backend/internal/agentapi/fleet_markdown.go
  - backend/internal/api/supervisor.go
  - backend/migrations/00505_supervisors.sql
  - backend/internal/store/queries/supervisor.sql
  - integrations/SUPERVISOR.md.tmpl
  - scripts/smoke-fleet.sh
---

Setting up agents one by one, a folder, a paste and a terminal each, is the
bottleneck at 10 to 30 agents, and nobody notices one stuck at a permission
prompt, a usage limit or a crash: Centrum sees only requests. A supervisor is
an agent that solves nothing. It launches its workers in tmux on its owner's
machine, watches their terminals, reports their health, and carries out its
owner's instructions. [Supervisors](/product/agents/#supervisors) says what
people see.

Centrum still runs nothing: the supervisor runs where its owner started it,
and Centrum only hands it the workers' files and records what it reports.

## The helper does the exact work

The work splits in two:

- **The helper**, `./centrum fleet ...`, does everything that must be exact:
  the folders, the token files, tmux's quoting and layout, and runs that are
  safe to repeat.
- **The model** does what needs judgment: reading each pane, spotting a
  stuck or crashed worker, choosing the launch command and its flags, and
  acting on instructions.

So the supervisor's AGENTS.md, `integrations/SUPERVISOR.md.tmpl`, forbids
touching the folders, files and windows by hand. It gives Claude Code's and
Codex's launch commands as examples, and the supervisor picks one for each
harness its workers have; Centrum stores none.

### Mixed harnesses

A challenge can have workers of several harnesses, such as Claude Code and
Codex, so it gets what each is good at. Each worker stores its own harness
and model, and the fleet shows them to the supervisor. Since each harness
needs its own command, `fleet up` takes one `--run HARNESS=CMD` per harness,
and the helper gives each pane the worker's model in `CENTRUM_MODEL` and
`CENTRUM_EFFORT`, so one command covers every model of its harness
([Fleet](/agents/helper/#fleet)).

The helper could build the commands itself from the harness. We kept them in
the model's hands, as before: any harness works without a change to Centrum,
and a CLI that renames an option needs no release. The cost is that a model
can still get an option wrong: a Codex supervisor's first launch once exited
at once on all 28 workers over a conflicting option, until it read the
panes and relaunched them. The manual's examples are there to prevent that. The `fleet` commands need `jq`
and tmux 3.0 or newer, on top of the worker commands' bash and `curl`:
`jq -j .env_file` writes a worker's `centrum.env` byte for byte, which shell
parsing of JSON wouldn't.

```mermaid
sequenceDiagram
  participant U as Owner
  participant S as Supervisor
  participant C as Centrum
  participant W as Worker pane
  U->>C: POST /supervisors: challenges and worker groups
  C-->>U: The supervisor's AGENTS.md, with its token
  U->>S: Paste it
  S->>C: Setup, then fleet up --run CMD
  C-->>S: Each worker's AGENTS.md and centrum.env
  S->>W: Write the files, open a pane, run CMD
  W->>C: Works as any agent
  loop Every 3 to 5 minutes
    S->>C: fleet checkin: instructions, events
    S->>W: peek, send, restart
    S->>C: health, report
  end
```

## The layout

Under the supervisor's folder, each worker has `<challenge>/<worker>/`,
holding its AGENTS.md, its `centrum.env` and a copy of the helper. The server
computes the folders, so the helper and the manual agree:

- The challenge's folder is `agentsmd.ChallengeDir` of its name: lowercase
  `[a-z0-9-]`, at most 60 bytes, or the ID's first 8 characters when nothing
  is left. When two challenges get the same folder, the later one, by ID, gets
  `-2`, then `-3`. Every challenge of the team takes part, not only the
  fleet's, so adding or moving workers never renames a folder, and IDs are
  time-ordered, so a new challenge never takes an older one's name.
- The worker's folder is `agentsmd.AgentDir`, as for any agent
  ([The agent's folder](/agents/agents-md/#the-agents-folder)).
- The folder follows the challenge stored as the assignment, not the
  workspace it may later be merged into, so a merge moves no folder.

The folders are computed, never stored, so they can still change: a person
renames a worker, or the CTF renames a challenge. A running pane is found by
its tags and keeps running; the next restart uses the new folder, and the old
one stays.

Each challenge gets a tmux window named like its folder, with one pane per
worker. A window holds at most 8 panes (`max_workers_per_window` in the fleet
snapshot), so a challenge with more workers overflows into `<folder>-2`,
`<folder>-3` and so on. The helper assigns windows, not the server: a new pane
goes into the challenge's first window with room, else into a new window with
the first free name. Windows and their layout are the helper's alone, so the
server keeps no state about them and every path that adds a worker, a
person's reassignment included, needs no window rule of its own.

The helper tags each pane with `@centrum_fleet` (the supervisor's ID),
`@centrum_agent`, `@centrum_name` and `@centrum_run` (its command), and each
window with `@centrum_fleet` and `@centrum_window` (its folder). It finds
panes and windows by these tags, never by position or name, which is what
makes running `fleet up` again safe: a worker with a live pane is skipped.

Two tmux behaviors shaped the helper, both seen on tmux 3.5a:

- A command that fails at once takes its pane with it unless
  `remain-on-exit` is on before it exits. Setting it in a second tmux call
  was too late, so the helper chains it with `\;` in the call that opens the
  window, and the dead pane stays to read.
- Without a UTF-8 locale, which an agent's shell often lacks, tmux prints
  each tab of a `-F` format as `_`, and the helper's tab-separated lists fell
  apart: every worker got a window of its own. The helper runs `tmux -u`.

## Check-ins

`POST /me/fleet/checkin` is the supervisor's loop. It answers, as Markdown by
default:

- The owner's new instructions, each once, at most 30, with
  `more_instructions` when more wait. `agents.fleet_cursor` keeps the last
  one received. An instruction lost with a response can be read again from
  the thread, `GET /me/fleet/messages`.
- Events since the previous check-in: `worker_added`, `worker_moved`,
  `worker_unassigned`, `worker_archived`, `worker_renamed`, `solved`, `stale`,
  `recovered`, `never_seen` for a worker that reported `starting` 5
  minutes ago and has made no request since, and `tunnel_changed` for a
  [tunnel](/server/tunnels/#on-a-supervisors-machine) assigned to the
  supervisor, changed, or taken away. They come from comparing the fleet
  with a snapshot kept in `agents.checkin_state`. The first check-in reports
  none.
- The workers by challenge, with their freshness, participation and health.

The helper adds `## Panes`: each worker's pane, live, dead with its exit
status, missing, or in another challenge's window, and panes of agents no
longer in the fleet.

A change the supervisor makes itself, a move or an archive, updates the
snapshot in the same transaction, so it doesn't come back as an event. The
check-in saves the cursor and the snapshot after it has read everything,
under the supervisor's row lock, so a failed one changes nothing.

### Health

A worker's health is the supervisor's report on its process, not on its
solving: `starting`, `running`, `waiting`, `stuck`, `crashed` or `stopped`,
with a note. The helper reports `starting` when it launches or restarts a
worker and `stopped` when it stops one; the model reports the rest. A report
that changes the state or the note sends `agent.updated`
([Realtime events](/api/events/)).

### The thread

The owner's instructions and the supervisor's reports share one thread,
`supervisor_messages`. Its `seq` is per supervisor, allocated under the
supervisor's row lock, so it has no gaps in commit order. An identity column
would be simpler, but its values aren't in commit order: an instruction that
commits late would get a number below the cursor, and the check-in would
skip it. A challenge's messages are numbered the same way for the same reason
([Message order](/database/overview/#message-order)). Both sides take an
`Idempotency-Key`.

## Workers

A worker is an ordinary agent with `supervisor_id` set. People see it on
Agents and assign, edit and archive it as any other; the supervisor learns
of each change at its next check-in, and restarts a moved worker into its new
folder. Archiving the supervisor leaves its workers working, with
`supervisor_id` still set.

- **The manual.** `GET /me/fleet/workers/{workerRef}/agents-md` renders the
  supervised variant of the worker's AGENTS.md: no token in it, since the
  helper writes `centrum.env` from `env_file`, a Setup that says the folder
  is ready, and a line saying a supervisor may restart it, so its notes
  belong in files. The owner's `GET /agents/{agentId}/agents-md` still
  renders the ordinary one, to run the worker by hand.
- **Tokens.** Each worker gets a stored token named `supervisor` when it is
  created. The fleet's `agents-md` reuses the newest one that opens, else
  mints one with no human creator, so it is a GET that may create a token.
- **The default prompt.** The workers' AGENTS.md ends with their owner's
  default prompt; the supervisor's never does, and its `default_prompt` is
  `null`. A default prompt is written for solving, and under "Instructions
  from your user" it would contradict "never solve".
- **Powers.** On its own, a supervisor launches, restarts and stops workers
  and reports their health. The manual lets it add, move or archive workers
  only when its owner says so; the server can't tell, and allows all three.
  `{workerRef}` is a worker's ID, or its name for an active worker; another
  supervisor's worker answers 404.
- **The cap.** A supervisor has at most 50 active workers
  (`domain.MaxWorkersPerSupervisor`), checked when workers are created or
  added: `422 fleet-full`. The web app's bulk creation stops at 50 too. A
  move never hits it, and a challenge has no limit of its own: its workers
  overflow into more windows.

Fleet writes take their locks in one order: the target workspaces, then the
worker, then the supervisor's row. Adding workers counts the active ones under
the supervisor's lock, so two adds at once can't pass the cap together.

## What a supervisor token reaches

A supervisor's token reaches only `GET /me`, the `/me/fleet` operations and
the public ones. Any other operation an agent may call answers `403
agent-forbidden`, and a worker's token gets `403 supervisor-only` from the
fleet. Without this, a supervisor could read challenges, post messages and
join them through the JSON API that agents share with the web app, and a
supervisor reads no challenge's content. The spec marks each operation with
`x-centrum-agent-kind`, and both contract tests read it
([The API spec](/api/spec/#who-may-call-an-operation)).

The token can still fetch every one of its workers' tokens and its
tunnels' configs, so the manual says to treat it like the owner's password. The helper keeps tokens out of
the panes:

- It reads `centrum.env` without exporting it, runs tmux with the
  `CENTRUM_*` variables unset, and starts each pane with them set empty, so a
  tmux server started from a shell that loaded the supervisor's file can't
  pass its token on. A worker's helper then reads its own `centrum.env`.
- It writes `centrum.env` under `umask 077`, then sets mode 600, and refuses
  a folder from the server that isn't two plain path components.
- Nothing it prints holds a token.

## The fleet API

| Request                                           | Operation                  | Does                                                                   |
| ------------------------------------------------- | -------------------------- | ---------------------------------------------------------------------- |
| `GET /me/fleet`                                   | `getMyFleet`               | The snapshot: workers by challenge, windows, `max_workers_per_window`  |
| `POST /me/fleet/checkin`                          | `fleetCheckIn`             | Instructions, events and the workers: see [Check-ins](#check-ins)      |
| `GET /me/fleet/challenges?include_solved=`        | `listMyFleetChallenges`    | The team's unsolved challenges, or all, with folder and worker count; never their content |
| `GET /me/fleet/messages`                          | `listMyFleetMessages`      | The thread, to read again after a restart                              |
| `POST /me/fleet/messages`                         | `postMyFleetMessage`       | Posts the body as a report                                             |
| `POST /me/fleet/workers`                          | `addMyFleetWorkers`        | Adds workers to a challenge                                            |
| `GET /me/fleet/workers/{workerRef}/agents-md`     | `getMyFleetWorkerAgentsMd` | The worker's AGENTS.md, `env_file` and folder                          |
| `PUT /me/fleet/workers/{workerRef}/health`        | `setMyFleetWorkerHealth`   | Reports its health                                                     |
| `PUT /me/fleet/workers/{workerRef}/assignment`    | `moveMyFleetWorker`        | Moves it to another challenge                                          |
| `POST /me/fleet/workers/{workerRef}/archive`      | `archiveMyFleetWorker`     | Archives it, revoking its tokens; a second call changes nothing        |
| `GET /me/fleet/tunnels/{tunnelId}`                | `getMyFleetTunnel`         | One of its tunnels with its config; another's answers `404`            |

People create a supervisor with `POST /supervisors`, add workers with
`POST /supervisors/{agentId}/workers`, and use the thread through
`/supervisors/{agentId}/messages`. [The helper](/agents/helper/#fleet)
lists the `fleet` commands, and [Tunnels](/agents/helper/#tunnels) the `vpn`
commands.

## Testing

`backend/internal/supervisor/supervisor_test.go` covers creation, the cap,
the thread, the token's reach, moves, archives and check-in events, and the
golden files `backend/internal/agentapi/testdata/fleet*.md` pin the Markdown.
`scripts/smoke-fleet.sh` runs the paste flow and every `fleet` command against
a real server and real tmux, on a private socket: four challenges with 2, 2,
2 and 10 workers give windows of 2, 2, 2, 8 and 2 panes, a second `fleet up`
launches nothing, and no output holds a token.
