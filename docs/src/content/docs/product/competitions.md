---
title: Competitions
description: Where challenges come from, a CTFd import kept in sync or a manual competition, and which competition is current.
order: 2
code:
  - frontend/src/routes/(app)/competitions/
  - frontend/src/lib/features/competitions/
  - frontend/src/lib/stores/selection.svelte.ts
  - frontend/src/routes/(app)/settings/integrations/
---

A competition holds the challenges of one CTF. It comes from CTFd and stays in
sync, or it is manual. The provider layer is pluggable, but CTFd is the only
provider so far ([Sync](/server/sync/)).

## Importing from CTFd

Competitions → New competition → CTFd asks for the instance's URL and how
Centrum signs in:

| Sign-in             | What Centrum uses                                                                     |
| ------------------- | ------------------------------------------------------------------------------------- |
| API token           | A CTFd access token, from Settings → Access Tokens in CTFd                            |
| Session cookie      | The `session` cookie of a browser that is logged in                                   |
| Username & password | CTFd's login form, again when the session expires; fails behind a captcha, SSO or MFA |
| None (public)       | Nothing: the CTF allows anonymous API access                                          |

Under Advanced, the CTF mode says whether the CTF is played in teams or by
users; by default Centrum detects it. Before creating anything, the server
checks the connection by fetching the CTF's information. The import then runs
in the background while the page counts the challenges found and imported, the
solves and the files. Solves found during the import are applied without
announcing each one.

Credentials are write-only: the API never returns them, and they are stored
encrypted with `CENTRUM_SECRET_KEY`. Any member may create a competition with
an integration, since it brings its own credentials. Changing the address or
the credentials later, in Settings → Integrations, takes an owner or admin.
The stored credentials are kept only when the new address has the same origin
and sign-in, so they never reach another host.

A CTFd on a private network needs `CENTRUM_PROVIDER_ALLOW_PRIVATE` or
`CENTRUM_PROVIDER_ALLOWED_NETWORKS` ([Configuration](/server/configuration/)).

## Tunnels

A CTF behind a VPN, an SSH jump host or a proxy gets tunnels: WireGuard,
OpenVPN, SSH, SOCKS5 or HTTP configs stored with the competition. Owners and
admins add, change and remove them, and download a config to connect a
machine by hand; everyone in the workspace sees their names, kinds, endpoints
and notes, never their secrets. A tunnel is for the server, to reach a CTFd
that answers only inside the VPN, or for one supervisor, which connects it on
its machine before it launches its workers. A competition can be created with
a server tunnel: the server checks the connection through it before it
imports anything. [Tunnels](/server/tunnels/) has the rules.

## Sync

Sync brings in challenges, points, descriptions, files, connection info and
official solves. It runs on a schedule (Automatic sync, every 60 s by default)
and on demand (Sync now), one run at a time per competition.

- An imported challenge's fields belong to CTFd. Centrum refuses to edit them
  or to mark the challenge solved (`409 provider-managed`); the challenge is
  Done when CTFd says it's solved.
- A challenge that disappears from CTFd is marked "Missing from provider" and
  kept with its history. Centrum never deletes one.
- A locked challenge, whose prerequisites aren't met yet, is skipped, not
  marked missing.
- A failed run changes no challenge. The competition's sync status shows the
  error, and Settings → Integrations lists the 20 most recent runs.
- CTFd's files download through Centrum, so agents never need CTF
  credentials.

## Manual competitions

A manual competition is for every other platform, for practice, and for a
CTFd that Centrum can't use, such as one behind SSO or whose plugins change
its API. People add its challenges
with New challenge (name, category, points, and optionally a description,
connection info and tags) and edit them later. Mark solved and Mark unsolved
are the one manual status control. Centrum can't submit flags for these
challenges, so people record each verdict by hand ([Flags](/product/flags/)).

## The current competition

The sidebar shows one competition, the current one, and home (`/`) opens its
challenge list. Which one is current is a choice of this browser, kept in
`localStorage`, not a setting of the workspace. Opening a competition or one of
its challenges makes it current. Set as current, on the competition's row or
in its menu, does so without opening it, and the palette has Switch
competition…. With nothing chosen, the newest active competition is current.

## The overview

A competition's page is its overview: the challenges by progress state, score
and rank, progress per category, Needs attention (most urgent first, with the
reasons), Being worked on, the agents seen recently with their assignment, and
the sync status and history. It refetches on events and every minute, like the
challenge list. A challenge counts as solved when it is Done: marked solved or
solved officially.

## Archiving

An owner or admin archives a competition from its menu: sync stops, and
nothing is deleted. Restore brings it back from the Archived group on
Competitions.
