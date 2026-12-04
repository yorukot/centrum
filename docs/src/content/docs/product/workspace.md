---
title: Workspace and members
description: The one workspace of an installation, who owns it, how people join, and what each role may do.
order: 1
code:
  - backend/internal/auth/workspace.go
  - backend/internal/team/
  - frontend/src/routes/(auth)/
  - frontend/src/routes/(app)/members/
  - frontend/src/routes/(app)/settings/general/
  - frontend/src/lib/features/teams/
---

An installation of Centrum is one workspace. The maintainer will only ever
have one team, so the product exposes no team concept. The data model keeps
teams, since every record belongs to one, and the API still says team
(`team_id`, `/teams/{teamId}`). `team_id` is optional everywhere, and the web
app never sends it. If the database ever holds a second team, the oldest is
the workspace.

## The first account owns it

The first account registered on an empty instance creates the workspace and
becomes its owner. The workspace takes its name from `CENTRUM_WORKSPACE_NAME`
(default "Centrum"), which is read only then; owners and admins rename it in
Settings → General. While no workspace exists, `GET /info` reports
`setup_required`, and the register page says "You'll own this workspace" and
hides the invite field. When several first registrations race, one becomes the
owner and the others join as members.

Until that first account exists, anyone who can reach the instance can claim
it. Register right after the first start, or keep the instance private until
then ([Deploy](/deployment/deploy/)).

## Joining

Sign-up is closed by default (`CENTRUM_ALLOW_SIGNUP=false`): every account
after the first needs an invite link. With `true`, anyone who can reach the
site can register and joins as a member, so open it only when only trusted
people can reach the site.

Owners and admins create invites on Members (<kbd>i</kbd>, or Invite members
in the account menu). An invite:

- joins as Member or Admin, never Owner;
- works once;
- expires after 1, 3, 7 or 30 days, 7 by default.

Its link, `/invite/<code>`, previews the invite and accepts it, or asks you to
sign in or register first. Members lists the pending invites, where admins
copy or revoke them. Registration checks the sign-up policy and the invite
before the email, so its answer never reveals whether an account exists
([Authentication](/server/authentication/)).

Someone signed in who isn't in the workspace, such as a removed member, lands
on `/join`, which asks for an invite link.

## Roles

| Role   | How Members describes it                                |
| ------ | ------------------------------------------------------- |
| Owner  | Full control, including owners and the workspace itself |
| Admin  | Members, invites, competitions and every agent          |
| Member | Collaborate and manage their own agents                 |

- Admins switch others between Member and Admin. Only an owner grants or
  removes Owner, or changes another owner. The last owner can't be demoted.
- Anyone may leave the workspace. Admins remove members and admins; only
  owners remove owners. The last owner can't leave.
- Only owners and admins rename the workspace, manage invites, archive or
  restore a competition, and change a CTFd integration's address or
  credentials.
- Every member creates competitions, starts a sync, assigns agents, merges
  challenges, reviews flags and edits prompts.
- What each may do with an agent is on
  [Agents](/product/agents/#who-may-do-what).

Removing a member archives their agents, revokes those agents' tokens, and
marks their own and their agents' open participations as left.

## Avatars

A person shows their Gravatar, with initials until it loads or when there is
none; an agent shows a bot glyph. The server computes `avatar_url` from a hash
of the email, because browsers on plain-HTTP origins have no `crypto.subtle`
and the web app never needs other members' emails. `CENTRUM_GRAVATAR=false`
turns Gravatar off.
