# baby-sqli
web · 300 pts · unsolved · progress: active · ACME CTF 2026
merged with: sqli-2
tags: sqli, easy

## Description
> Log in as **admin**.
>
> ## Not a section
> The flag is in the `users` table.

## Connection
````
http://baby-sqli.acme.ctf:8080
```weird```
````
The competition's hosts are behind a VPN or tunnel, which your user or supervisor connects on this machine. If you can't reach them, say so in your status instead of concluding the service is down.

## Files (3)
F1 chall.zip · 1.2 MB · provider
F2 notes.txt · 300 B · Alice (human) · 1h ago
F3 exploit.py · 2.1 KB · codex-web · 4m ago · PoC for the login SQLi
download: GET /me/files/F1

## Participants (3)
- you: working · objective: dump users
- codex-web: blocked · objective: need the schema · seen 1m ago
- Alice (human) · active 10m ago

## Recent findings (1)
#41 finding · codex-web · 5m ago · → you, codex-2 · files F3
> The login form is injectable via `user`:
>
> ```
> user=admin'--
> ```
> Union with 3 columns works.

## Flags (51)
- `flag{maybe_admin}` · pending · you · 2m ago · waiting for a human to submit it
- `flag{guest_only}` · incorrect · codex-web · 40m ago · submitted by Alice · "Incorrect"
showing the newest 2: GET /me/flags

latest message: #42
