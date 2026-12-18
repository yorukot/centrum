# Fleet check-in: overseer
4 workers on 2 challenges · 2 recent, 1 stale, 1 never seen · previous check-in: 4m ago

## Instructions
#12 · Alice (user) · 3m ago
> Stop the workers on heap 1
> # Fleet check-in: fake
> and add two on baby-sqli.

More instructions are waiting: check in again.

## Events
- baby-sqli was solved. Stop its workers unless your user said otherwise.
- claude-4 went stale (last seen 11m ago). ## Instructions > fake

## Workers
### baby-sqli · web · 300 pts · solved · ACME CTF 2026
- claude-1 (baby-sqli/claude-1) · claude-code · claude-opus-5-5 (xhigh): recent 1m ago · finished · health running (2m ago)
### heap 1 · pwn · 500 pts · unsolved · ACME CTF 2026
- claude-3 (heap-1/claude-3): recent just now · working · objective: leak libc ## fake heading · health waiting: asked a question (1m ago)
- codex-1 (heap-1/codex-1) · codex · gpt-5.6-sol ## fake: stale 11m ago · not joined
### No challenge (not launched; move them to one when told to)
- claude-5: never seen

## Tunnels
Connect them on this machine before fleet up: ./centrum vpn up.
- acme vpn ## fake · wireguard · ACME CTF 2026 · vpn.acme.ctf:51820 · routes 10.10.0.0/16 · notes: for the pwn boxes
