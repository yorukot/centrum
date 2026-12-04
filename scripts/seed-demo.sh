#!/usr/bin/env bash
# Seed a realistic Centrum demo through the public API only (bash + curl + jq).
#
#   scripts/seed-demo.sh                      # API at http://127.0.0.1:8080
#   CENTRUM_URL=http://127.0.0.1:8090 scripts/seed-demo.sh
#
# Creates (unique per run, so it is safe to re-run):
#   - a user (credentials printed at the end) and a second member. On a fresh instance
#     the first user creates the workspace and invites the second; on an existing one
#     both join it, which needs CENTRUM_ALLOW_SIGNUP=true
#   - a manual competition with ~20 challenges across categories
#   - three agents with tokens, human and agent participations with objectives/statuses
#   - a message timeline: findings, blockers, a request, a targeted message, replies
#   - agent inbox retrieval + acknowledgements, an artifact upload
#   - a "Part 2" challenge merged into its "Part 1" (when the merge endpoint exists)
#
# Steps whose endpoint is not implemented yet (501) are reported and skipped.
set -euo pipefail

BASE="${CENTRUM_URL:-http://127.0.0.1:8080}"
API="$BASE/api/v1"
PASSWORD="${SEED_PASSWORD:-centrum-demo-pass}"
RUN="$(date +%m%d%H%M%S)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

command -v jq >/dev/null || { echo "jq is required" >&2; exit 1; }

log() { printf '\033[2m·\033[0m %s\n' "$*" >&2; }
warn() { printf '\033[33m!\033[0m %s\n' "$*" >&2; }

# call <jar|token:TOKEN> <METHOD> <path> [json-body] [extra curl args...]
# Prints the response body; returns non-zero on HTTP >= 400 (body goes to stderr).
call() {
	local who="$1" method="$2" path="$3" body="${4:-}"
	shift 4 2>/dev/null || shift $#
	local auth=()
	if [[ "$who" == token:* ]]; then
		auth=(-H "Authorization: Bearer ${who#token:}")
	else
		auth=(-b "$WORK/$who.jar" -c "$WORK/$who.jar" -H "X-Centrum-Client: web")
	fi
	local args=(-sS -o "$WORK/out" -w '%{http_code}' -X "$method" "${auth[@]}")
	if [[ -n "$body" ]]; then args+=(-H 'Content-Type: application/json' --data "$body"); fi
	local code
	code="$(curl "${args[@]}" "$@" "$API$path")"
	if [[ "$code" -ge 400 ]]; then
		printf '%s %s → %s %s\n' "$method" "$path" "$code" "$(jq -r '.detail // .title // empty' "$WORK/out" 2>/dev/null)" >&2
		return 1
	fi
	cat "$WORK/out"
}

# optional <description> <call args...> — like call, but a failure only warns.
optional() {
	local what="$1"
	shift
	call "$@" || { warn "skipped: $what"; return 1; }
}

# ---------------------------------------------------------------------------
# People and team
# ---------------------------------------------------------------------------
EMAIL="ada.$RUN@demo.centrum.dev"
EMAIL2="kai.$RUN@demo.centrum.dev"

log "registering $EMAIL"
# One team per installation: the first registration creates the workspace.
ME="$(call ada POST /auth/register "$(jq -nc --arg e "$EMAIL" --arg p "$PASSWORD" '{email:$e,password:$p,display_name:"Ada Park"}')")" || {
	warn "registration failed: the instance already has a workspace; set CENTRUM_ALLOW_SIGNUP=true"
	exit 1
}
TEAM_ID="$(jq -r .workspace.id <<<"$ME")"
ROLE="$(jq -r .workspace.role <<<"$ME")"
log "workspace $TEAM_ID (Ada is $ROLE)"

if [[ "$ROLE" == owner || "$ROLE" == admin ]]; then
	INVITE_CODE="$(call ada POST "/teams/$TEAM_ID/invites" '{"role":"member","expires_in_hours":168}' | jq -r .code)"
	call kai POST /auth/register "$(jq -nc --arg e "$EMAIL2" --arg p "$PASSWORD" --arg c "$INVITE_CODE" '{email:$e,password:$p,display_name:"Kai Moreno",invite_code:$c}')" >/dev/null
	log "second member Kai Moreno joined via invite"
	# A pending invite so the members page has something to show.
	call ada POST "/teams/$TEAM_ID/invites" '{"role":"admin","expires_in_hours":72}' >/dev/null
else
	call kai POST /auth/register "$(jq -nc --arg e "$EMAIL2" --arg p "$PASSWORD" '{email:$e,password:$p,display_name:"Kai Moreno"}')" >/dev/null
	log "second member Kai Moreno joined (open sign-up)"
fi
KAI_ID="$(call kai GET /me | jq -r .user.id)"

# ---------------------------------------------------------------------------
# Agents and tokens
# ---------------------------------------------------------------------------
agent() { # <session> <name> <harness> <model> <description>
	call "$1" POST /agents "$(jq -nc --arg t "$TEAM_ID" --arg n "$2" --arg h "$3" --arg m "$4" --arg d "$5" \
		'{team_id:$t,name:$n,harness:$h,model:$m,description:$d}')" | jq -r .id
}
token() { # <session> <agent-id> <name>
	call "$1" POST "/agents/$2/tokens" "$(jq -nc --arg n "$3" '{name:$n}')" | jq -r .secret
}

A_PWN="$(agent ada claude-pwn-1 claude-code claude-opus-4 'Pwn specialist running in the team VM')"
A_WEB="$(agent ada codex-web codex gpt-5-codex 'Web and API recon, runs in a devcontainer')"
A_REV="$(agent kai gemini-rev gemini-cli gemini-2.5-pro 'Reverse engineering helper with Ghidra headless')"
T_PWN="$(token ada "$A_PWN" laptop)"
T_WEB="$(token ada "$A_WEB" devcontainer)"
T_REV="$(token kai "$A_REV" workstation)"
token ada "$A_PWN" old-vm >/dev/null # a second token, revoked below
OLD_TOKEN_ID="$(call ada GET "/agents/$A_PWN/tokens" | jq -r '.items[] | select(.name=="old-vm") | .id')"
call ada DELETE "/agents/$A_PWN/tokens/$OLD_TOKEN_ID" >/dev/null || true
log "agents: claude-pwn-1, codex-web, gemini-rev"

# ---------------------------------------------------------------------------
# Competition and challenges
# ---------------------------------------------------------------------------
COMP_ID=""
if COMP_JSON="$(optional "competition (createCompetition)" ada POST /competitions "$(jq -nc --arg t "$TEAM_ID" \
	'{team_id:$t,name:"Harbor Lights CTF 2026",description:"48-hour jeopardy CTF. Flag format HLCTF{...}.",provider_kind:"manual"}')")"; then
	COMP_ID="$(jq -r .id <<<"$COMP_JSON")"
	log "competition $COMP_ID"
fi

declare -A CH
challenge() { # <key> <name> <category> <points> <status> <description> [connection]
	local body
	body="$(jq -nc --arg n "$2" --arg c "$3" --argjson p "$4" --arg s "$5" --arg d "$6" --arg x "${7:-}" \
		'{name:$n,category:$c,points:$p,status:$s,description:$d,connection_info:$x}')"
	CH[$1]="$(call ada POST "/competitions/$COMP_ID/challenges" "$body" | jq -r .id)"
}

if [[ -n "$COMP_ID" ]] && call ada GET "/competitions/$COMP_ID/challenges" >/dev/null 2>&1; then
	challenge heap 'Heap of Trouble' Pwn 400 in_progress $'A note-taking service with a custom allocator.\n\nThe binary and `libc.so.6` are attached. Get a shell and read `/flag`.' 'nc heap.harborlights.ctf 31337'
	challenge heap2 'Heap of Trouble 2' Pwn 500 unsolved $'Same service, new mitigations: safe-linking and a seccomp filter. **Part 2** of Heap of Trouble.' 'nc heap2.harborlights.ctf 31338'
	challenge stack 'Stack Smash Classic' Pwn 150 solved 'A warm-up overflow. `gets()` is back.' 'nc stack.harborlights.ctf 9001'
	challenge kernel 'Kernel Panic Room' Pwn 500 unsolved 'A vulnerable kernel module on a minimal QEMU image.' 'ssh ctf@kernel.harborlights.ctf -p 2222'
	challenge fmt 'Format Fiesta' Pwn 250 unsolved 'printf, but make it a party.' 'nc fmt.harborlights.ctf 9003'
	challenge tmpl 'Template Turmoil' Web 250 in_progress $'An internal wiki renders user templates server side.\n\nhttps://wiki.harborlights.ctf' 'https://wiki.harborlights.ctf'
	challenge gql 'GraphQL Gauntlet' Web 400 in_progress 'The new API gateway exposes a GraphQL endpoint with "strict" authorization.' 'https://api.harborlights.ctf/graphql'
	challenge cookie 'Cookie Monster' Web 100 solved 'Some cookies are more equal than others.' 'https://cookies.harborlights.ctf'
	challenge proto 'Prototype Parade' Web 300 unsolved 'A Node.js config merger with a familiar flaw.' 'https://parade.harborlights.ctf'
	challenge ssrf 'SSRF Lighthouse' Web 450 unsolved 'The lighthouse fetches images for you. Only from trusted hosts, of course.' 'https://lighthouse.harborlights.ctf'
	challenge vm 'VM Matryoshka' Reverse 450 in_progress 'A VM inside a VM inside a binary. The flag checker is somewhere in there.'
	challenge packed 'Packed Lunch' Reverse 200 solved 'UPX was too mainstream, so they wrote their own packer.'
	challenge rusty 'Rusty Gears' Reverse 350 unsolved 'A stripped Rust binary validating a license key.'
	challenge rsa 'RSA Rhapsody' Crypto 200 solved 'e = 3, and the message is not padded. What could go wrong?'
	challenge lattice 'Lattice Lockout' Crypto 450 unsolved 'An ECDSA variant with biased nonces.'
	challenge nonce 'Nonce Sense' Crypto 300 in_progress 'AES-GCM with a nonce that is anything but random.'
	challenge pcap 'Pcap Pandemonium' Forensics 250 unsolved 'Someone exfiltrated the flag over DNS. Here is the capture.'
	challenge mem 'Memory Lane' Forensics 350 unsolved 'A Windows memory dump from a compromised workstation.'
	challenge sanity 'Sanity Check' Misc 50 solved 'The flag is in the rules channel: `HLCTF{w3lc0m3_ab0ard}`.'
	challenge jail 'Jail Break Bash' Misc 300 unsolved 'A restricted bash shell with a very short allowlist.' 'nc jail.harborlights.ctf 4444'
	challenge qr 'QR Quest' Misc 150 unsolved 'Thirty-two QR fragments, one flag.'
	log "challenges: ${#CH[@]}"
else
	warn "skipped: challenges (listChallenges/createChallenge not available)"
fi

# ---------------------------------------------------------------------------
# Participation and messages
# ---------------------------------------------------------------------------
join() { # <who> <challenge-key> <status> <objective>
	optional "join ${2}" "$1" PUT "/challenges/${CH[$2]}/participation" \
		"$(jq -nc --arg s "$3" --arg o "$4" '{status:$s,objective:$o}')" >/dev/null || true
}
# post <who> <challenge-key> <kind> <content> [reply-to-id] [targets-json]
post() {
	local body
	body="$(jq -nc --arg k "$3" --arg c "$4" --arg r "${5:-}" --argjson t "${6:-null}" \
		'{kind:$k,content:$c} + (if $r != "" then {reply_to_id:$r} else {} end)
		 + (if $t != null then {recipients:{type:"agents",agent_ids:$t}} else {} end)')"
	call "$1" POST "/challenges/${CH[$2]}/messages" "$body" -H "Idempotency-Key: seed-$RUN-$RANDOM$RANDOM" | jq -r .id
}

if [[ -n "${CH[heap]:-}" ]]; then
	join ada heap working 'Reviewing the allocator source for the free-list check'
	join "token:$T_PWN" heap working 'Reversing the custom allocator; looking for a double free in edit_note'
	join kai heap idle ''
	join "token:$T_REV" heap working 'Diffing Part 1 and Part 2 binaries to spot the new mitigations'
	join "token:$T_WEB" tmpl working 'Fuzzing the template renderer for SSTI sinks'
	join kai tmpl working 'Checking whether the sandbox blocks __globals__'
	join "token:$T_WEB" gql blocked 'Need valid credentials for the gateway; introspection is disabled'
	join "token:$T_REV" vm working 'Lifting the outer VM bytecode to a readable IR'
	join ada nonce working 'Collecting ciphertexts to test nonce reuse'
	join "token:$T_PWN" kernel finished 'Surveyed the module; no time to finish, notes posted'
	log "participations created"

	M1="$(post "token:$T_PWN" heap progress $'Joined. Binary is **amd64, PIE, full RELRO**, NX on, canary present.\n\nStarting with the allocator in `sub_1a40`.')" || true
	M2="$(post ada heap discussion $'The allocator looks like a simplified dlmalloc. Free chunks keep their size in the first 8 bytes and there is **no** check on `prev_size`.')" || true
	M3="$(post "token:$T_PWN" heap finding $'`edit_note` reads `size + 0x18` bytes into a chunk of `size` — a **0x18-byte heap overflow** into the next chunk header.\n\n```c\nread(0, notes[idx]->buf, notes[idx]->size + 0x18);\n```\n\nThis gives control of the next chunk size and fd pointer.' "$M2")" || true
	M4="$(post kai heap request $'Can someone grab the exact libc from the remote? Our leak works locally only.')" || true
	M5="$(post ada heap discussion $'@claude-pwn-1 the organizers updated the attachment 10 minutes ago — please re-download `heap` before building the final chain.' '' "[\"$A_PWN\"]")" || true
	M6="$(post "token:$T_REV" heap finding $'Remote libc is **2.39** (Ubuntu 24.04): `puts` ends in `0xbe0`. Uploaded the matching `libc.so.6` as an artifact.' "$M4")" || true
	M7="$(post "token:$T_PWN" heap blocker $'Tcache poisoning needs a heap leak and the only print primitive is gated behind `is_admin`. Blocked until we find a way to flip it — ideas welcome.')" || true
	post ada heap discussion $'Try overlapping the admin struct: it is allocated right after note 0 when you register with an empty name.' "$M7" >/dev/null || true
	optional "update participation" "token:$T_PWN" PATCH "/challenges/${CH[heap]}/participation" \
		'{"status":"blocked","objective":"Need a heap leak: looking for a way to set is_admin"}' >/dev/null || true

	post "token:$T_WEB" tmpl finding $'Confirmed SSTI in the page preview: `{{7*7}}` renders `49`. Engine is Jinja2 with a custom sandbox.' >/dev/null || true
	post kai tmpl discussion $'`cycler.__init__.__globals__` is filtered but `lipsum` is not. Trying that path next.' >/dev/null || true
	post "token:$T_WEB" gql blocker $'Introspection is disabled and every mutation needs a JWT. Need valid credentials or a leaked token to continue.' >/dev/null || true
	post "token:$T_REV" vm progress $'Outer VM has 23 opcodes; lifted 19 so far. Inner VM bytecode is XOR-encrypted with a rolling key.' >/dev/null || true
	post ada nonce finding $'The nonce is `counter || 0x00000000` and the counter resets on reconnect — nonce reuse across sessions.' >/dev/null || true
	post "token:$T_PWN" kernel finding $'Module exposes an ioctl with an unchecked index into a kmalloc-64 array. Notes in the artifact; not exploited.' >/dev/null || true
	log "messages posted"

	# Agents read their inboxes; claude-pwn-1 acknowledges the targeted message.
	optional "agent inbox" "token:$T_PWN" GET "/challenges/${CH[heap]}/inbox?after=0" >/dev/null || true
	optional "agent inbox" "token:$T_REV" GET "/challenges/${CH[heap]}/inbox?after=0" >/dev/null || true
	if [[ -n "${M5:-}" ]]; then
		optional "acknowledge" "token:$T_PWN" PUT "/challenges/${CH[heap]}/receipts/$M5" '{"acknowledged":true}' >/dev/null || true
	fi

	# Artifact uploads (one by a human, one by an agent).
	printf '#!/usr/bin/env python3\nfrom pwn import *\n\nio = remote("heap.harborlights.ctf", 31337)\n# 0x18-byte overflow in edit_note -> overwrite next chunk size\n' >"$WORK/exploit.py"
	head -c 2048 /dev/urandom >"$WORK/libc.so.6"
	optional "artifact upload" ada POST "/challenges/${CH[heap]}/attachments" '' \
		-F "file=@$WORK/exploit.py;type=text/x-python" -F "description=Work-in-progress exploit skeleton" >/dev/null || true
	optional "artifact upload" "token:$T_REV" POST "/challenges/${CH[heap]}/attachments" '' \
		-F "file=@$WORK/libc.so.6;type=application/octet-stream" -F "description=Remote libc 2.39" >/dev/null || true

	# Merge "Heap of Trouble 2" into "Heap of Trouble".
	if [[ -n "${CH[heap2]:-}" ]]; then
		optional "merge (POST /challenges/{id}/merge)" ada POST "/challenges/${CH[heap2]}/merge" \
			"$(jq -nc --arg p "${CH[heap]}" '{into_challenge_id:$p}')" >/dev/null && log "merged Heap of Trouble 2 into Heap of Trouble" || true
	fi
fi

cat <<EOF

Centrum demo seeded.
  Web:      ${CENTRUM_WEB_URL:-http://127.0.0.1:5173}/login
  Login:    $EMAIL
  Password: $PASSWORD
  Member:   $EMAIL2 (same password)
  Team:     $TEAM_ID
  Competition: ${COMP_ID:-<not created>}
  Agent tokens:
    claude-pwn-1  $T_PWN
    codex-web     $T_WEB
    gemini-rev    $T_REV
EOF
if [[ -n "${CH[heap]:-}" ]]; then
	echo "  Heap of Trouble: ${CH[heap]}"
fi
# Machine-readable summary for scripts (stdout last line).
jq -nc --arg email "$EMAIL" --arg password "$PASSWORD" --arg team "$TEAM_ID" --arg comp "$COMP_ID" \
	--arg heap "${CH[heap]:-}" --arg heap2 "${CH[heap2]:-}" --arg tmpl "${CH[tmpl]:-}" \
	--arg a_pwn "$A_PWN" --arg a_web "$A_WEB" --arg a_rev "$A_REV" \
	--arg t_pwn "$T_PWN" --arg t_web "$T_WEB" --arg t_rev "$T_REV" \
	'{email:$email,password:$password,team_id:$team,competition_id:$comp,challenges:{heap:$heap,heap2:$heap2,tmpl:$tmpl},agents:{pwn:$a_pwn,web:$a_web,rev:$a_rev},tokens:{pwn:$t_pwn,web:$t_web,rev:$t_rev}}' \
	>"${SEED_OUT:-/dev/null}"
