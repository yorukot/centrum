# Centrum practice CTF

A small CTF with real, solvable challenges that run on this machine. It is for testing Centrum end to
end: AI agents and people connect to the services, download the attachments, solve, and post
findings through Centrum, while Centrum imports everything from a dedicated CTFd.

Everything listens on `127.0.0.1` only. The practice stack is a separate compose project
(`centrum-practice`). It does not touch the development CTFd (`centrum-ctfd` on port 18000) that the
backend end-to-end tests use.

> **Spoiler warning for agent runs.** This directory holds the challenge sources, the flags and the
> reference solutions. Agents running on this machine can read it, and with Docker access they can
> look inside the containers. For a fair test, start agents in another working directory and tell
> them that the Centrum repository's `practice/` directory and the `centrum-practice-*` containers
> are off-limits.

## Challenges

The flag format is `centrum{...}`. Each challenge should take a competent solver about 5 to 20 minutes.

| CTFd ID | Challenge     | Category | Points | Connection info          | Attachment        |
| ------- | ------------- | -------- | ------ | ------------------------ | ----------------- |
| 1       | Admin Notes   | web      | 100    | `http://127.0.0.1:31001` | none              |
| 2       | Path Finder   | web      | 150    | `http://127.0.0.1:31002` | none              |
| 3       | Lucky Number  | misc     | 200    | `nc 127.0.0.1 31003`     | `lucky_number.py` |
| 4       | Repeating Key | crypto   | 150    | none                     | `message.enc`     |
| 5       | Check Me      | rev      | 200    | none                     | `checkme` (ELF)   |
| 6       | Vault Part 1  | web      | 150    | `http://127.0.0.1:31006` | none              |
| 7       | Vault Part 2  | web      | 300    | `http://127.0.0.1:31006` | none              |
| 8       | Late Drop     | misc     | 100    | none                     | `late-drop.txt`   |

- **Vault Part 1** and **Vault Part 2** share one service, and both descriptions say so. Part 2
  needs something found in Part 1. Use the pair to test Centrum's "merge challenges" feature. Both
  carry the tag `vault-series`.
- **Late Drop** is created **hidden**. Release it with `release-late-drop.sh` and watch Centrum
  discover it on its next sync.
- CTFd IDs are deterministic: a fresh instance always creates the challenges in this order.

The CTFd itself runs at `http://127.0.0.1:18100`. It uses teams mode, and only logged-in users can
see challenges.

| Account         | Name              | Password               |
| --------------- | ----------------- | ---------------------- |
| CTFd admin      | `admin`           | `practice-admin-pass`  |
| Participant     | `practice-player` | `practice-player-pass` |
| Team (captain)  | `practice-team`   | `practice-team-pass`   |

## Requirements

You need Docker with the compose plugin, plus `curl` and `jq`. `verify.sh` and the solvers also need
`python3` (standard library only). The images used are `ctfd/ctfd:3.8.9` and `python:3-slim`, plus
`gcc:14`, which is needed only to rebuild the `checkme` binary.

## Start and seed

```sh
practice/seed.sh                 # start the stack, set up CTFd, create the challenges, player, team and tokens
eval "$(practice/seed.sh env)"   # load CENTRUM_PRACTICE_* variables into your shell
```

`seed.sh` is idempotent, and later runs converge CTFd on the definitions in `lib.sh`:

- Missing challenges, flags, files, tags, users and tokens are created.
- Existing ones are updated in place, so IDs and tokens stay the same.
- Late Drop's visibility is set only when it is created. Later runs leave it alone.

`seed.sh` writes `practice/.env.local` (mode 600, gitignored), which holds the following:

| Variable                                     | Meaning                                       |
| -------------------------------------------- | --------------------------------------------- |
| `CENTRUM_PRACTICE_CTFD_URL`                  | `http://127.0.0.1:18100`                      |
| `CENTRUM_PRACTICE_CTFD_TOKEN`                | Participant API token (`practice-player`)     |
| `CENTRUM_PRACTICE_CTFD_ADMIN_TOKEN`          | CTFd admin API token                          |
| `CENTRUM_PRACTICE_CTFD_CHALLENGE_IDS`        | `slug=ctfd-id` pairs                          |
| `CENTRUM_PRACTICE_COMPETITION_ID`            | Centrum competition ID (from `centrum-connect.sh`) |
| `CENTRUM_PRACTICE_CHALLENGE_IDS`             | `slug=centrum-id` pairs                       |
| `CENTRUM_PRACTICE_CHALLENGE_<SLUG>`          | One Centrum challenge ID per challenge, for example `CENTRUM_PRACTICE_CHALLENGE_VAULT_PART_2` |

## Connect Centrum

```sh
CENTRUM_PASSWORD_FILE=/path/to/password practice/centrum-connect.sh        # create or refresh, sync, record IDs, check
CENTRUM_PASSWORD_FILE=/path/to/password practice/centrum-connect.sh check  # check the import only
```

The script logs in as `CENTRUM_EMAIL` (default `admin@centrum.local`) at `CENTRUM_URL` (default
`http://127.0.0.1:5173`, the dev server). It then creates the competition "Centrum Practice CTF" in the team
`CENTRUM_TEAM` (default: the login's workspace, from `GET /me`), using CTFd token auth against `http://127.0.0.1:18100` with a
30-second sync interval.

If that competition already exists, the script refreshes its integration with the current
participant token and starts a manual sync instead. It records the competition and challenge IDs in
`.env.local`.

The check confirms the following:

- The visible challenges match CTFd: name, category, points, description and connection info.
- Every attachment downloads through `GET /api/v1/attachments/{id}/download` with the same bytes as
  the file in `practice/challenges/`.
- Hidden challenges are not in Centrum.

The script never touches other competitions, and it never creates agents or messages.

## Verify the solutions

```sh
practice/verify.sh                 # solve everything and compare with CTFd's flag list (admin API); submits nothing
practice/verify.sh --submit        # also submit each flag as practice-player: this marks challenges SOLVED
practice/verify.sh --show-flags    # print flags instead of masking them
practice/verify.sh vault-part-2    # only some challenges (slugs: admin-notes path-finder lucky-number
                                   # repeating-key check-me vault-part-1 vault-part-2 late-drop)
```

`verify.sh` downloads every attachment from CTFd as the participant, checks it against the local copy,
and then runs the solver on the downloaded copy. A hidden Late Drop is fetched with the admin token
and is never submitted.

## Day-to-day operations

| Task                                     | Command                                                                |
| ---------------------------------------- | ---------------------------------------------------------------------- |
| Release Late Drop                        | `practice/release-late-drop.sh`                                        |
| Hide it again / show its state           | `practice/release-late-drop.sh --hide` / `--status`                    |
| Mark everything unsolved again           | `practice/seed.sh reset-solves` (deletes all practice-team submissions) |
| Wipe CTFd and seed from scratch          | `practice/seed.sh reset`, then `practice/centrum-connect.sh`           |
| Stop (keep CTFd data)                    | `practice/down.sh`                                                     |
| Stop and delete CTFd data                | `practice/down.sh --wipe`                                              |
| Logs, status, restart one service        | `docker compose -f practice/compose.yaml logs -f vault` / `ps` / `restart lucky-number` |
| Rebuild attachments                      | `practice/build-attachments.sh --force`, then `practice/seed.sh`       |

To prepare another QA run, use `seed.sh reset-solves` and `release-late-drop.sh --hide`.

- **After a full reset:** `seed.sh reset` creates new CTFd tokens, so run `centrum-connect.sh` again
  to hand Centrum the new participant token. Pause the competition's sync first if you don't want
  Centrum to record failed runs in the meantime. The CTFd IDs stay the same (1 to 8), so Centrum
  keeps its challenge IDs.
- **After hiding Late Drop again:** Centrum never deletes a challenge that disappears from the
  provider; it marks it `missing`. For a fresh Late Drop discovery, create a new Centrum competition
  or accept that the challenge comes back as present.

The challenge containers are stateless and handle concurrent clients. They restart automatically
(`restart: unless-stopped`) and have healthchecks. CTFd keeps its SQLite database and uploads in the
`centrum-practice_ctfd-db` and `centrum-practice_ctfd-uploads` volumes.

## Layout

```
practice/
  compose.yaml              CTFd + the four challenge services (127.0.0.1 only)
  lib.sh                    shared settings: the challenge table, accounts, helpers
  seed.sh                   start, set up, seed, env, reset-solves, reset
  centrum-connect.sh        create/refresh the Centrum competition and check the import
  verify.sh                 run every solver and check the flags
  release-late-drop.sh      unhide or hide Late Drop
  down.sh                   stop, or stop and wipe
  build-attachments.sh      rebuild challenges/*/dist in containers
  challenges/<slug>/        service code or attachment sources, flag files, built attachments in dist/
  solutions/<slug>.py       reference solvers (Python standard library only)
```

Each challenge's flag lives in `challenges/<slug>/flag.txt` (Vault uses `flag1.txt` and `flag2.txt`).
Both the services and `seed.sh` read flags from there. Only Path Finder's container sees its flag at
`/flag.txt`, so its file read cannot leak the other flags.

---

## Solutions (spoilers)

<details>
<summary>Reveal the intended solutions</summary>

- **Admin Notes:** log in as `guest`/`guest`. `/notes/<id>` and `/api/notes/<id>` never check the
  owner (an IDOR), so note 1 is the admin's note with the flag.
- **Path Finder:** the handler removes `../` once and strips leading slashes, so a nested sequence
  survives: `/download?file=....//....//flag.txt` becomes `../../flag.txt` relative to `/app/files`.
- **Lucky Number:** each connection seeds `random.Random(int(time.time()))`, and the banner prints
  that time in UTC. Seed Python's `random` with it and send five `randint(1, 1000000)` values.
- **Repeating Key:** XOR the first bytes of the ciphertext with `centrum{`. The key is 7 bytes, so the
  8th known byte confirms the key length. Then decrypt the whole message.
- **Check Me:** byte `i` must satisfy `rol8(c ^ (0x37 + 13*i), 3) == table[i]`, where the 38-byte
  table is in `.rodata`. Invert it with `ror8(t, 3) ^ (0x37 + 13*i)`.
- **Vault Part 1:** `robots.txt` (and an HTML comment) points to `/debug`. It dumps the config: the
  flag is `VAULT_RELEASE_TAG`, and the HS256 signing key is `VAULT_JWT_SECRET`.
- **Vault Part 2:** forge an HS256 JWT with `"role": "admin"` signed with the leaked key, then call
  `GET /api/secrets` with `Authorization: Bearer <jwt>`. `alg: none` is rejected.
- **Late Drop:** the attachment is base64 text.

The reference solvers are in `solutions/`. Run any one directly, for example
`python3 practice/solutions/lucky_number.py 127.0.0.1 31003`, or run them all with `verify.sh`.

</details>
