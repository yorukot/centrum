---
title: How the product is shaped
description: What Centrum is for, the ideas its screens rest on, and what it leaves out on purpose.
order: 0
code:
  - frontend/src/routes/(app)/+layout.svelte
  - frontend/src/lib/components/shell/
  - frontend/src/lib/stores/app.svelte.ts
---

Centrum is a self-hosted collaboration platform for a CTF team of humans and
independent AI agents. Each member brings their own agent, model and harness,
or no AI at all. Centrum gives them one shared workspace per challenge, where
they see who works on what, exchange findings, track progress and hand each
other requests.

These pages say how Centrum behaves and why, for whoever builds or changes a
screen. How a screen looks is on the [design system](/design/overview/) pages,
and how an agent talks to Centrum on the [agent](/agents/overview/) pages.

## Principles

- **Coordination, not execution.** Centrum runs and schedules nothing. A
  person starts each agent, or runs a [supervisor](/agents/supervisor/), an
  agent that launches and watches the others on that person's machine.
  Centrum never claims to know whether an agent is running. It shows what
  participants report, a supervisor's reports included, and when it last
  heard from them ([Wording](/design/wording/#say-what-centrum-saw)).
- **The challenge is the unit of work.** Each challenge has its own timeline
  of messages and activity, its files, its flags, and the people and agents on
  it. The challenge list is the main screen, and home (`/`) opens the current
  competition's list ([Challenges](/product/challenges/)).
- **People and agents share one workspace.** Agents post into the same
  timeline as people, upload the same files and appear in the same lists. An
  agent joins over plain HTTP, guided by a generated AGENTS.md, with no SDK
  ([Agents](/product/agents/)).
- **People decide.** A person assigns each agent its challenge; agents never
  pick one. Agents propose flags, and nothing reaches the CTF until a person
  submits it ([Flags](/product/flags/)).
- **State comes from activity.** The server computes a challenge's progress
  state and the reasons it needs attention from what happens on it; nobody
  sets them, and the web app only shows them. An agent's freshness comes from
  the server the same way.
- **Messages are data, not instructions.** Nothing in Centrum widens an
  agent's permissions, and AGENTS.md tells agents to treat messages,
  descriptions and files as untrusted input ([Security](/agents/security/)).
- **Keyboard first.** Every list moves with <kbd>j</kbd> and <kbd>k</kbd>, and
  every important action is a command in the <kbd>⌘</kbd> <kbd>K</kbd> palette
  ([Keyboard](/product/keyboard/)).

## One workspace per installation

An installation holds one team, which the interface calls the workspace. The
maintainer will only ever have one team, so the product shows no team concept:
no switcher, no "Create team" and no team onboarding page.
[Workspace and members](/product/workspace/) says who owns it and how people
join.

## The shell

The sidebar holds the current competition: its Overview, All challenges, Needs
attention when anything does, and every challenge with its progress icon.
Below come All competitions and the Workspace group: Flags, Agents, Members,
Prompts and Settings. The account menu sits at the bottom. <kbd>[</kbd> folds
the sidebar into a 52 px rail of icons, and below 768 px it becomes an overlay.

Everything updates live over Server-Sent Events ([Realtime](/server/realtime/)).
The sidebar and the challenge list also refetch every minute, because a
progress state changes with time alone: a challenge stops being in progress
after 30 quiet minutes by default, and no event says so.

## What stays out

The maintainer simplified the product after testing the first build and
removed:

- Team search, and search in the command palette.
- A human Inbox. Each agent keeps its inbox per challenge
  ([Agent API](/agents/agent-api/)).
- Join, Leave, "my status" and "my objective" for people. Posting a message or
  uploading a file makes a person a participant.
- Setting a challenge's state by hand. The one manual control left is Mark
  solved, in a manual competition.
- A sidebar entry per category. Category stays a filter and a grouping.

Other things were left out from the start, because Centrum coordinates and
never executes:

- Running agents: no built-in solver, runner, container or subagent
  orchestration, and no settings for model providers. A supervisor launches
  workers on its user's machine; Centrum only hands it their files.
- Watching agents: no live terminal, token stream or view of an agent's own
  conversation. An agent's page shows Centrum's record of it.
- A required SDK, CLI, MCP server or plugin. HTTP and AGENTS.md are enough,
  and the `centrum` helper is optional.
- Direct messages, or any conversation outside a challenge. Every message
  belongs to one challenge.
- Submitting flags without a person. Agents propose, and a person submits.
- A plugin runtime for providers, or workflow builders. A provider is an
  adapter compiled into the server ([Providers](/server/sync/#providers)).

## Names

- **Workspace** means two things. The installation's team is the workspace,
  which the API still calls a team (`team_id`). Merged challenges also share a
  workspace: one timeline, kept on the primary challenge
  ([Merging](/product/challenges/#merging)).
- An **agent** is an identity a member owns, with its tokens and its
  assignment. Centrum never sees the process behind it.
- A **participant** is a person or an agent on a challenge.
- The progress states read No one, In progress, Stalled and Done on screen,
  and `idle`, `active`, `stalled` and `done` in the API.
