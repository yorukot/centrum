---
name: writing-docs
description: Read and write Centrum's docs, which live on the docs site in docs/. Use before a non-trivial change or a design question, to learn what the docs say about the area and why it is built that way, and after it, to record how it works now and why. Also use when asked to write, update, or review a doc, or to leave notes for unfinished work. Not for code comments, commit messages, or text in the product's UI.
---

# Writing docs

The docs are the team's memory: what the code can't say, such as why it is
built this way, what that costs, and what was tried and failed. They live on
the docs site, `docs/`. This skill says when to read them, when to write
them, and where. How to write a page is in "Writing pages",
`docs/src/content/docs/writing.md`: read it before you write one.

## Where things go

| What | Where |
| --- | --- |
| How a part of Centrum works, and why | A page on the site: `docs/src/content/docs/<part>/<page>.md` |
| What agents must do | The AGENTS.md files |
| How to set up the repository and run its tasks | README.md |
| A rule that must stay with one line or function | A comment beside it |
| Notes for work that isn't finished | The git-ignored `tmp/` |

## Before you change code

1. Find the pages about what you change: search the docs for its path, such
   as `grep -rl 'internal/agentapi' docs/src/content/docs`. A page lists the
   code it explains in its `code` frontmatter, so this finds it even when its
   text never names the path. Also look in the folder of its part of Centrum.
2. Check what they say against the code and its tests. The code says what
   happens; the docs say why. When the two disagree, tell the maintainer, and
   fix the doc in the change that touches it.
3. Keep to what the docs record, unless the task is to change it. Never
   override a recorded choice quietly: say what it costs and ask, as
   "Decisions" in AGENTS.md says.

## What to write down

Ask: would a later reader, a person or an agent, make a worse choice or spend
long hunting without this? If not, don't write it.

- **Write:** why the code is built this way, what it costs, what was tried and
  failed, how parts talk to each other, states and how they change, rules the
  code can't enforce, and limits that come from outside services.
- **Skip:** renames, formatting, a bug fix that teaches nothing new, what the
  code or its signatures already say, the steps you took to write it, and
  what `git log` already tells.

A wrong doc is worse than none: fix one even in a small change.

## Record why

The site has no separate log of decisions. The reason for a choice goes on the
page about the thing it explains, with what it costs and what failed, as
"Explain why" in Writing pages shows.

- Take reasons only from the code, the maintainer, or a measurement. Leave one
  out rather than guess it.
- Write a choice down only after the maintainer agrees to it. Mark a design
  that isn't built yet as proposed; never describe it as done.

## Change a page

- Before you add a page or a section, look for one that already covers the
  subject, and add to it instead. A new page goes in the folder of the part
  of Centrum it explains.
- Read the section you change, and check that it is the right home.
- Make the smallest change that fixes the problem. Keep the page's scope and
  shape, and leave the sections you didn't need alone.
- Change the docs in the same change as the code.
- Keep a page's `code` list to the code it explains: add the paths of code you
  wrote that it now explains, and follow code that moved. "The code a page
  explains" in Writing pages says what goes in it.

## Before you finish

1. Read each page you changed from the top.
2. Delete what it says twice, and what another page already says: link to
   that page instead.
3. Check every fact, name, path, and example against the code.
4. Check that every link points to a page or heading that exists.
5. Run `mise run build:docs`. It fails on a page whose frontmatter is wrong,
   such as a `code` path that no longer exists or an `icon` Lucide doesn't
   have. A diagram draws in the browser, so the build doesn't check it: look
   at the page in `mise run dev:docs`.
6. In your reply, list the pages you changed. When the change needed none,
   say so in a line instead of writing one.
