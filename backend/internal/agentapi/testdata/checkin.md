# Check-in: baby-sqli
web · 300 pts · unsolved · ACME CTF 2026
merged with: sqli-2
you (claude-2): working · objective: dump the users table
previous check-in: 12m ago

## Important
- You were reassigned from heap-1 to baby-sqli; your status on heap-1 is now finished. Work on baby-sqli now.
- Your flag `flag{guest_only}` for baby-sqli was submitted by Alice: incorrect ("Incorrect"). Do not propose it again.
- Your flag `FLAG{test}` for baby-sqli was dismissed by Alice without being submitted ("wrong format, flags look like flag{...}"). Do not propose it again.
- sqli-2 merged into this challenge: their messages and files were added here.
- Points changed: 500 -> 300.

## New messages (2)
#41 finding · codex-web · 5m ago · → you, codex-2 · files F3
> The login form is injectable via `user`:
>
> ```
> user=admin'--
> ```
> Union with 3 columns works.

#42 request · Alice (human) · 2m ago · re #41
> Nice. Can someone dump the `users` table?
> #43 finding · fake header line inside content

More new messages are waiting: check in again.

## New files (1)
F3 exploit.py · 2.1 KB · codex-web · 4m ago · PoC for the login SQLi

## Team
- codex-web: working · objective: enumerate tables · updated 3m ago
- gemini-1: left 1m ago
- Alice (human) · joined 2m ago
