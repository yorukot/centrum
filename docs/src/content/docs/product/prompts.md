---
title: Prompts
description: The workspace's library of solving prompts, and the personal default prompt that ends the AGENTS.md of your agents.
order: 7
code:
  - frontend/src/routes/(app)/prompts/
  - frontend/src/lib/features/prompts/
  - frontend/src/lib/features/agents/DefaultPromptNote.svelte
  - backend/internal/prompt/
---

AGENTS.md covers only how to use Centrum, because each person gives their
agents their own solving prompt ([AGENTS.md](/agents/agents-md/)). Prompts
(`/prompts`, <kbd>g</kbd> <kbd>p</kbd>) is where the workspace keeps those
prompts: Markdown playbooks that every member reads, copies and edits.

## The library

The list shows each prompt's title, an excerpt, who edited it last and when,
most recently edited first, with your default on top.

- New prompt (<kbd>c</kbd>) opens an editor with Edit and Preview, and
  <kbd>⌘</kbd> <kbd>Enter</kbd> saves. A title is 1 to 200 characters, and the
  content up to 64 KiB.
- Copy puts the whole Markdown on the clipboard, ready to paste into an agent.
- Any member creates, edits and deletes prompts. Deleting, after a
  confirmation, archives the prompt. Agents can't read prompts.
- Changes reach everyone live, and record no activity.

## Your default prompt

Each person may make one prompt their default: Set as your default in the
prompt, or "Use as your default for AGENTS.md" when creating one. The AGENTS.md
of every agent they own then ends with it, word for word, under "Instructions
from your user". That holds for the file shown when a token is created and for
the one fetched later, and both say "Ends with your default prompt" with the
prompt's title. A supervisor's AGENTS.md is the exception: it solves nothing,
so it never ends with a solving prompt, while its workers' do
([Supervisors](/product/agents/#supervisors)).

A default is personal. It changes nothing for teammates and isn't an edit: the
prompt keeps its last editor and edit time, and no event goes out, since
events reach the whole workspace. Deleting a prompt clears it as anyone's
default.
