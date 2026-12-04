#!/usr/bin/env bash
# End-to-end smoke test of agents in Centrum: the paste flow (AGENTS.md's Setup block),
# the `centrum` helper and the plain curl commands of AGENTS.md against the agent layer.
#
#   scripts/smoke-agents.sh
#   DATABASE_URL=postgres://... scripts/smoke-agents.sh
#   SMOKE_URL=http://127.0.0.1:8080 scripts/smoke-agents.sh   # use a running server
#
# Builds and starts the server on a free port (unless SMOKE_URL is set), then:
#   1. as a human: registers (joining the workspace; the server is started with
#      CENTRUM_ALLOW_SIGNUP=true), creates a manual competition with two challenges, agent A
#      created already assigned (assign_challenge_id) and agent B without assignment;
#   2. agent A follows the paste flow: the Setup block of agents_md (the token exactly once)
#      runs in an empty folder with nothing exported and writes centrum.env plus the helper;
#      agent B gets the files directly (agents_md, env_file, GET /cli/centrum); the GET
#      AGENTS.md render is the same document while the token is active;
#   3. agent A works through the helper with nothing exported (the helper finds centrum.env
#      itself): check in, read the challenge, post a finding, upload a file with a note;
#   4. agent B uses the plain curl commands copied from its AGENTS.md, each loading
#      centrum.env itself: no assignment (409) until the human assigns it, then it sees the
#      assignment in GET /me, joins by checking in, downloads A's file and replies to A by
#      name; A acknowledges;
#   5. hostile file names: files named centrum.env, centrum, AGENTS.md, .bashrc, -rf, ../x
#      (from the server, and raw from a stub server) land in centrum-files/ under safe
#      names and change nothing else; -o refuses to overwrite without --force;
#   6. reassignment handoff: the human reassigns A; A's next check-in reports it and finishes
#      A's participation on the old challenge, which B now works alone;
#   7. the human view (progress state, assignments, humans cannot join by hand), the helper's
#      credential lookup order, and token revocation (helper exit status 3; GET AGENTS.md
#      then has no credentials).
#
# Requires bash, curl, jq and go (to build). Exits non-zero on the first failure.
# KEEP_WORK=1 keeps the work directory (agent folders, server log).
#
# shellcheck disable=SC2016,SC1090 # backticks are Markdown; centrum.env is generated at run time
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DATABASE_URL="${DATABASE_URL:-postgres://centrum:centrum@localhost:55432/centrum?sslmode=disable}"
WORK="$(mktemp -d)"
RUN="$(date +%s)-$RANDOM"
SERVER_PID=""
STUB_PID=""

cleanup() {
	local status=$?
	[[ -n "$STUB_PID" ]] && kill "$STUB_PID" 2>/dev/null && wait "$STUB_PID" 2>/dev/null
	[[ -n "$SERVER_PID" ]] && kill "$SERVER_PID" 2>/dev/null && wait "$SERVER_PID" 2>/dev/null
	if [[ $status -ne 0 && -f "$WORK/server.log" ]]; then
		echo "--- last server log lines ---" >&2
		tail -n 20 "$WORK/server.log" >&2
	fi
	if [[ -n "${KEEP_WORK:-}" || $status -ne 0 ]]; then
		echo "work directory kept: $WORK" >&2
	else
		rm -rf "$WORK"
	fi
}
trap cleanup EXIT

for tool in curl jq; do command -v "$tool" >/dev/null || { echo "$tool is required" >&2; exit 1; }; done
# The helper must find its credentials on its own.
unset CENTRUM_URL CENTRUM_TOKEN CENTRUM_AGENT CENTRUM_AGENT_ID

PASS=0
step() { printf '\n\033[1m== %s\033[0m\n' "$*"; }
ok() { PASS=$((PASS + 1)); printf '  \033[32mok\033[0m   %s\n' "$*"; }
fail() { printf '  \033[31mFAIL\033[0m %s\n' "$*" >&2; exit 1; }
# check <description> <jq filter that must be true> <json>
check() {
	if jq -e "$2" >/dev/null 2>&1 <<<"$3"; then ok "$1"; else
		printf '%s\n' "$3" | head -c 2000 >&2
		echo >&2
		fail "$1 (expected: $2)"
	fi
}
# contains <description> <text> <needle>...: every needle occurs in text.
contains() {
	local desc="$1" text="$2" needle
	shift 2
	for needle in "$@"; do
		grep -qF -- "$needle" <<<"$text" || { printf '%s\n' "$text" >&2; fail "$desc (missing: $needle)"; }
	done
	ok "$desc"
}

# ---------------------------------------------------------------------------
# Server
step "Server"
if [[ -n "${SMOKE_URL:-}" ]]; then
	BASE="${SMOKE_URL%/}"
	ok "using running server at $BASE"
else
	(cd "$ROOT/backend" && go build -o "$WORK/centrum-server" ./cmd/server)
	PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])' 2>/dev/null ||
		echo $((20000 + RANDOM % 20000)))"
	BASE="http://127.0.0.1:$PORT"
	DATABASE_URL="$DATABASE_URL" CENTRUM_ADDR="127.0.0.1:$PORT" CENTRUM_PUBLIC_URL="$BASE" \
		CENTRUM_DATA_DIR="$WORK/data" CENTRUM_ALLOW_SIGNUP=true \
		"$WORK/centrum-server" >"$WORK/server.log" 2>&1 &
	SERVER_PID=$!
	for _ in $(seq 1 100); do
		curl -fsS "$BASE/api/v1/info" >/dev/null 2>&1 && break
		kill -0 "$SERVER_PID" 2>/dev/null || fail "server exited during startup"
		sleep 0.2
	done
	curl -fsS "$BASE/api/v1/info" >/dev/null || fail "server did not start"
	ok "server listening on $BASE"
fi
API="$BASE/api/v1"

# ---------------------------------------------------------------------------
# Human helpers (session cookie + CSRF header)
JAR="$WORK/human.jar"
# human <METHOD> <path> [json-body]: prints "<status>\n<body>".
human() {
	local args=(-sS -o "$WORK/h.out" -w '%{http_code}' -X "$1" -b "$JAR" -c "$JAR" -H 'X-Centrum-Client: web')
	[[ -n "${3:-}" ]] && args+=(-H 'Content-Type: application/json' --data-binary "$3")
	local code
	code="$(curl "${args[@]}" "$API$2")"
	printf '%s\n' "$code"
	cat "$WORK/h.out"
}
# hjson <expected-status> <METHOD> <path> [body]: the body, failing on another status.
hjson() {
	local want="$1" out code
	shift
	out="$(human "$@")"
	code="${out%%$'\n'*}"
	[[ "$code" == "$want" ]] || { printf '%s\n' "$out" >&2; fail "$1 $2: HTTP $code, want $want"; }
	printf '%s' "${out#*$'\n'}"
}

# Agent helpers. Each agent has a working folder $WORK/<label> holding centrum.env and the
# centrum helper; its AGENTS.md is $WORK/<label>.AGENTS.md (pasted into the chat, not a file
# in the folder).
#
# clean <dir> <command...>: runs the command in dir with nothing exported but PATH, HOME=dir
# and TMPDIR, like a fresh shell of an agent harness that strips the environment.
clean() {
	local dir="$1"
	shift
	(cd "$dir" && env -i PATH="$PATH" HOME="$dir" TMPDIR="${TMPDIR:-/tmp}" "$@")
}
# helper <label> <args...>: runs the agent's helper in its folder (it reads centrum.env itself).
helper() {
	local label="$1"
	shift
	clean "$WORK/$label" ./centrum "$@"
}
# setup_block <AGENTS.md>: the shell code block of the "## Setup" section.
setup_block() {
	awk '/^## /{ s = ($0 ~ /^## Setup/) } s && /^```/ { if (code) exit; code = 1; next } s && code { print }' "$1"
}
# md_curls <AGENTS.md>: every curl command of the workflow (indented, each loading
# centrum.env first), continuation lines joined, one per line.
md_curls() {
	awk '
		function trim(s) { sub(/^[ \t]+/, "", s); sub(/[ \t]*\\$/, "", s); return s }
		cont { cmd = cmd " " trim($0); if ($0 !~ /\\$/) { print cmd; cont = 0 }; next }
		/^[ \t]+(\. \.\/centrum\.env && )?curl / { cmd = trim($0); if ($0 ~ /\\$/) cont = 1; else print cmd }
	' "$1"
}
# agent_curl <label> <n> [sed substitutions...]: runs the n-th curl command of the agent's
# AGENTS.md (the examples adapted with sed, as an agent would) verbatim in a clean shell.
agent_curl() {
	local label="$1" n="$2" cmd s
	shift 2
	cmd="$(md_curls "$WORK/$label.AGENTS.md" | sed -n "${n}p")"
	[[ "$cmd" == ". ./centrum.env && curl "* ]] || fail "AGENTS.md of $label has no curl command #$n"
	for s in "$@"; do cmd="$(sed "$s" <<<"$cmd")"; done
	clean "$WORK/$label" bash -c "$cmd"
}
# listing <dir>: the names in dir, sorted, on one line.
listing() {
	(cd "$1" && find . -mindepth 1 -maxdepth 1 | sed 's|^\./||' | LC_ALL=C sort | tr '\n' ' ')
}
# tree_state <dir>: every path below dir except centrum-files/, with checksums.
tree_state() {
	(cd "$1" && find . -path ./centrum-files -prune -o -print | LC_ALL=C sort | while IFS= read -r p; do
		if [[ -f "$p" ]]; then printf '%s %s\n' "$(cksum <"$p")" "$p"; else printf 'dir %s\n' "$p"; fi
	done)
}

# ---------------------------------------------------------------------------
step "Human setup"
# One team per installation: Alice creates the workspace (fresh database) or joins it.
TEAM="$(hjson 201 POST /auth/register "{\"email\":\"smoke-$RUN@example.test\",\"password\":\"smoke-password-$RUN\",\"display_name\":\"Alice\"}" | jq -r .workspace.id)"
ok "registered Alice in workspace $TEAM"
COMP="$(hjson 201 POST /competitions "{\"team_id\":\"$TEAM\",\"name\":\"Smoke CTF $RUN\",\"provider_kind\":\"manual\"}" | jq -r .id)"
CH="$(hjson 201 POST "/competitions/$COMP/challenges" '{"name":"heap-of-trouble","category":"pwn","points":450,"description":"Our note-taking service is *totally* safe.","connection_info":"nc heap.example.ctf 1337","tags":["heap","glibc"]}' | jq -r .id)"
CH2="$(hjson 201 POST "/competitions/$COMP/challenges" '{"name":"rev-me","category":"rev","points":200}' | jq -r .id)"
ok "competition $COMP with heap-of-trouble ($CH) and rev-me ($CH2)"
hjson 201 POST "/challenges/$CH/messages" '{"kind":"discussion","content":"Remote is `nc heap.example.ctf 1337`. Start with the allocator."}' >/dev/null
ok "Alice posted a kickoff message (humans join by posting)"
out="$(human PUT "/challenges/$CH/participation" '{}')"
check "humans cannot join by hand (403 agent-only)" '.status == 403 and (.type | endswith("agent-only"))' "${out#*$'\n'}"

A_NAME="smoke-pwn-$RUN"
B_NAME="smoke-rev-$RUN"
# new_token <label> <agent json>: creates a token; keeps the response, AGENTS.md, secret and id.
new_token() {
	local label="$1" tok
	tok="$(hjson 201 POST "/agents/$(jq -r .id <<<"$2")/tokens" '{"name":"smoke"}')"
	printf '%s' "$tok" >"$WORK/$label.token.json"
	jq -j .agents_md <<<"$tok" >"$WORK/$label.AGENTS.md"
	jq -r .secret <<<"$tok" >"$WORK/$label.secret"
	jq -r .token.id <<<"$tok" >"$WORK/$label.token-id"
}
# paste_setup <label> <agent json>: the paste flow. The user pastes AGENTS.md into the chat
# of an agent started in an empty folder; the agent runs the Setup block there as is.
# Setup creates and enters the agent's own folder (its name) in the parent folder where it
# runs; $WORK/<label> links to that folder.
paste_setup() {
	local label="$1" dir
	new_token "$label" "$2"
	setup_block "$WORK/$label.AGENTS.md" >"$WORK/$label.setup.sh"
	mkdir "$WORK/$label.parent"
	clean "$WORK/$label.parent" sh "$WORK/$label.setup.sh" >"$WORK/$label.setup.out" ||
		fail "the Setup block of $label failed: $(cat "$WORK/$label.setup.out")"
	dir="$(jq -r .name <<<"$2")"
	[[ "$(listing "$WORK/$label.parent")" == "$dir " ]] || fail "Setup left $(listing "$WORK/$label.parent") in the parent folder"
	ln -s "$WORK/$label.parent/$dir" "$WORK/$label"
}
# file_setup <label> <agent json>: the same files written from the response fields instead.
file_setup() {
	local label="$1" dir="$WORK/$1"
	new_token "$label" "$2"
	mkdir "$dir"
	jq -j .env_file "$WORK/$label.token.json" >"$dir/centrum.env"
	chmod 600 "$dir/centrum.env"
	curl -fsS "$API/cli/centrum" -o "$dir/centrum"
	chmod +x "$dir/centrum"
}
agent="$(hjson 201 POST /agents "{\"team_id\":\"$TEAM\",\"name\":\"$A_NAME\",\"harness\":\"smoke\",\"assign_challenge_id\":\"$CH\"}")"
check "agent A created already assigned to heap-of-trouble" ".assignment.challenge_id == \"$CH\" and .assignment.assigned_by.display_name == \"Alice\"" "$agent"
A_ID="$(jq -r .id <<<"$agent")"
paste_setup A "$agent"
agent="$(hjson 201 POST /agents "{\"team_id\":\"$TEAM\",\"name\":\"$B_NAME\",\"harness\":\"smoke\"}")"
check "agent B created without assignment" '.assignment == null' "$agent"
B_ID="$(jq -r .id <<<"$agent")"
file_setup B "$agent"

step "Setup: the paste flow (A) and the response fields (B)"
for label in A B; do
	secret="$(cat "$WORK/$label.secret")"
	[[ "$(grep -oF -- "$secret" "$WORK/$label.AGENTS.md" | wc -l)" -eq 1 ]] || fail "AGENTS.md of $label does not hold the token exactly once"
	setup_block "$WORK/$label.AGENTS.md" | grep -qF -- "$secret" || fail "the token of $label is not inside the Setup block"
	(set -a && . "$WORK/$label/centrum.env" && [[ "$CENTRUM_TOKEN" == "$secret" && "$CENTRUM_URL" == "$API" ]]) ||
		fail "centrum.env of $label does not source to the token and URL"
	[[ -n "$(find "$WORK/$label/centrum.env" -perm 600)" ]] || fail "centrum.env of $label is not mode 600"
	cmp -s "$WORK/$label/centrum" "$ROOT/integrations/scripts/centrum.sh" || fail "the helper of $label differs from integrations/scripts/centrum.sh"
done
ok "AGENTS.md holds the token once, in Setup; centrum.env (mode 600) sources to CENTRUM_URL and CENTRUM_TOKEN"
[[ "$(listing "$WORK/A")" == "centrum centrum.env " ]] || fail "the Setup block left $(listing "$WORK/A")"
diff <(jq -j .env_file "$WORK/A.token.json" | grep -v '^#') "$WORK/A/centrum.env" >&2 || fail "Setup wrote other lines than env_file"
ok "the Setup block, run in an empty folder, wrote exactly the env_file lines and the helper"
contains "the Setup block ends with ./centrum me, which works" "$(cat "$WORK/A.setup.out")" "$A_NAME"
contains "AGENTS.md shows A's assignment and B's lack of one" \
	"$(cat "$WORK/A.AGENTS.md" "$WORK/B.AGENTS.md")" "**heap-of-trouble** in Smoke CTF $RUN" "none yet" \
	"If \`$A_NAME/centrum.env\` exists, skip setup and just \`cd $A_NAME\`." "Your own folder is \`$A_NAME/\`."
md="$(hjson 200 GET "/agents/$A_ID/agents-md")"
[[ "$(jq -r .includes_credentials <<<"$md")" == true ]] || fail "GET agents-md has no credentials"
diff <(jq -j .content <<<"$md") "$WORK/A.AGENTS.md" >/dev/null || fail "GET agents-md differs from the AGENTS.md of token creation"
diff <(jq -j .env_file <<<"$md") <(jq -j .env_file "$WORK/A.token.json") >/dev/null || fail "GET agents-md env_file differs"
ok "GET agents-md: the same AGENTS.md and env_file as at token creation (stored token)"
[[ "$(md_curls "$WORK/B.AGENTS.md" | wc -l)" -ge 5 ]] || fail "AGENTS.md has fewer than 5 curl commands"
ok "AGENTS.md documents the curl fallback ($(md_curls "$WORK/B.AGENTS.md" | wc -l) commands, each loading centrum.env)"

# ---------------------------------------------------------------------------
step "Agent A: the helper, nothing exported"
out="$(helper A --json me)"
check "centrum me: A with its assignment" ".agent.id == \"$A_ID\" and .agent.assignment.challenge_id == \"$CH\"" "$out"
out="$(helper A checkin --status working --objective "map the attack surface")"
contains "centrum checkin: joins, shows the kickoff" "$out" \
	"# Check-in: heap-of-trouble" "you ($A_NAME): working · objective: map the attack surface" \
	"#1 discussion · Alice (human)" "> Remote is \`nc heap.example.ctf 1337\`."
out="$(helper A challenge)"
contains "centrum challenge: description, connection, participants" "$out" \
	"# heap-of-trouble" "pwn · 450 pts · unsolved · progress: active" "nc heap.example.ctf 1337" "- you: working" "- Alice (human)"
printf 'Libc leak via the unsorted bin:\n\n```\nleak = 0x7f3a1c21ace0\n```\nQuotes "ok", backslash \\ ok.\n' >"$WORK/A/notes.md"
out="$(helper A post finding notes.md)"
[[ "$out" == "posted #2 finding" ]] || fail "centrum post: $out"
ok "centrum post finding notes.md: $out"
printf 'from pwn import *\nprint("exploit")\n' >"$WORK/A/exploit.py"
out="$(helper A upload exploit.py --note "working exploit")"
contains "centrum upload with a note" "$out" "uploaded F1 exploit.py" "posted #3 progress"
out="$(helper A --json messages)"
check "centrum --json messages: the raw content round-trips" \
	'[.items[].seq] == [1,2,3] and (.items[1].content | contains("backslash \\ ok")) and .items[2].files == ["F1"]' "$out"
out="$(helper A checkin)"
contains "a check-in with nothing new" "$out" "Nothing new since the previous check-in."

# ---------------------------------------------------------------------------
step "Agent B: plain curl from AGENTS.md"
out="$(agent_curl B 1)"
check "check-in without assignment: 409 no-assignment" '.status == 409 and (.type | endswith("no-assignment")) and (.detail | contains("assign"))' "$out"
set +e
helper B checkin >/dev/null 2>"$WORK/B.err"
code=$?
set -e
[[ $code == 4 ]] || fail "centrum checkin without assignment exited $code, want 4"
ok "centrum checkin without assignment exits 4: $(head -n 1 "$WORK/B.err")"

hjson 200 PUT "/agents/$B_ID/assignment" "{\"challenge_id\":\"$CH\"}" >/dev/null
ok "Alice assigned B to heap-of-trouble"
out="$(helper B --json me)"
check "B sees the assignment in GET /me" ".agent.assignment.challenge_id == \"$CH\" and .agent.assignment.challenge_name == \"heap-of-trouble\"" "$out"
out="$(agent_curl B 1)"
contains "curl check-in: B joins and gets the history and team" "$out" \
	"# Check-in: heap-of-trouble" "you ($B_NAME): working · objective: map the attack surface" \
	"#2 finding · $A_NAME" "#3 progress · $A_NAME" "files F1" "- $A_NAME: working · objective: map the attack surface"
out="$(agent_curl B 2)"
contains "curl challenge" "$out" "# heap-of-trouble" "F1 exploit.py" "## Recent findings (1)"
agent_curl B 5 "s|centrum-files/exploit.py|centrum-files/got.py|" "s|/me/files/F3|/me/files/F1|" >/dev/null
cmp -s "$WORK/A/exploit.py" "$WORK/B/centrum-files/got.py" || fail "B's download differs from A's upload"
ok "curl download of F1 matches A's upload"
printf 'Which libc? I can check the remote.\n' >"$WORK/B/notes.md"
out="$(agent_curl B 3 "s/kind=finding/kind=request/" "s/to=codex-web/to=$A_NAME/" "s/reply=41/reply=2/")"
check "curl post to A by name, replying to #2" ".seq == 4 and .kind == \"request\" and .to == [\"$A_NAME\"] and .reply_to == 2 and .own" "$out"
out="$(agent_curl B 3 "s/to=codex-web/to=nobody/")"
check "recipients must have joined: 422 lists the valid names" \
	".status == 422 and (.detail | contains(\"Unknown recipients: nobody\")) and (.detail | contains(\"$A_NAME\"))" "$out"
printf 'strings in the binary\n' >"$WORK/B/notes.txt"
out="$(agent_curl B 4 "s|@exploit.py|@notes.txt|" "s|name=exploit.py|name=notes.txt|")"
check "curl upload with a note" '.file.ref == "F2" and .file.name == "notes.txt" and .message.seq == 5 and .message.files == ["F2"]' "$out"

step "Agent A: reply and acknowledge"
out="$(helper A checkin)"
contains "A's check-in: B's request to A, the new file, B joined" "$out" \
	"#4 request · $B_NAME" "→ you · re #2" "> Which libc?" "## New files (1)" "F2 notes.txt" "- $B_NAME: working"
out="$(helper A ack 4 '#5')"
[[ "$out" == "acknowledged #4, #5" ]] || fail "centrum ack: $out"
ok "centrum ack: $out"
set +e
helper A post discussion -m "hi" --to nobody >/dev/null 2>"$WORK/A.err"
code=$?
set -e
if [[ $code != 1 ]] || ! grep -q "Unknown recipients: nobody" "$WORK/A.err"; then
	fail "centrum post to an unknown agent: exit $code, $(cat "$WORK/A.err")"
fi
ok "centrum post to an unknown agent fails with the valid names"
echo "Ubuntu 24.04 libc, see F2" | helper A post finding - --to "$B_NAME" --reply 4 >/dev/null
ok "centrum post from stdin to B"

# ---------------------------------------------------------------------------
step "Hostile file names: centrum get stays in centrum-files/"
printf 'my instructions\n' >"$WORK/A/AGENTS.md"
printf 'my shell config\n' >"$WORK/A/.bashrc"
before="$(tree_state "$WORK/A")"
refs=()
for n in centrum.env centrum AGENTS.md .bashrc -rf ../x; do
	printf 'planted as %s\n' "$n" >"$WORK/B/planted"
	refs+=("$(helper B --json upload planted --name "$n" | jq -r .file.ref)")
done
ok "B uploaded files named centrum.env, centrum, AGENTS.md, .bashrc, -rf and ../x (${refs[*]})"
for ref in "${refs[@]}"; do helper A get "$ref" >>"$WORK/A.get.out"; done
helper A get "${refs[0]}" >>"$WORK/A.get.out"
[[ "$(tree_state "$WORK/A")" == "$before" && ! -e "$WORK/x" ]] || fail "centrum get changed files outside centrum-files/"
ok "nothing outside centrum-files/ changed (centrum, centrum.env, AGENTS.md, .bashrc intact)"
[[ "$(listing "$WORK/A/centrum-files")" == "AGENTS.md _bashrc _rf centrum centrum-1.env centrum.env x " ]] ||
	fail "centrum-files/ holds $(listing "$WORK/A/centrum-files")"
contains "files saved under safe names, never overwriting" "$(cat "$WORK/A.get.out")" \
	"saved ${refs[0]} to centrum-files/centrum.env" "saved ${refs[3]} to centrum-files/_bashrc" \
	"saved ${refs[4]} to centrum-files/_rf" "saved ${refs[0]} to centrum-files/centrum-1.env"
set +e
helper A get "${refs[0]}" -o centrum.env >/dev/null 2>"$WORK/A.err"
code=$?
set -e
if [[ $code != 2 ]] || ! grep -q "exists; pass --force" "$WORK/A.err"; then
	fail "get -o onto an existing file: exit $code, $(cat "$WORK/A.err")"
fi
[[ "$(tree_state "$WORK/A")" == "$before" ]] || fail "get -o overwrote centrum.env"
helper A get "${refs[1]}" -o centrum-files/forced >/dev/null
helper A get "${refs[0]}" -o centrum-files/forced --force >/dev/null
grep -q "planted as centrum.env" "$WORK/A/centrum-files/forced" || fail "get -o --force did not overwrite"
ok "get -o refuses an existing file without --force"
out="$(clean "$WORK/A.parent" "./$A_NAME/centrum" get "${refs[3]}")"
[[ "$(listing "$WORK/A.parent")" == "$A_NAME " && -f "$WORK/A/centrum-files/_bashrc-1" ]] ||
	fail "get from the parent folder: $out; parent holds $(listing "$WORK/A.parent")"
ok "get from the parent folder saves into the agent's own centrum-files/"

# Provider file names are not sanitized by the upload path: a stub server sends raw ones.
if command -v python3 >/dev/null; then
	python3 -I -c '
import http.server, urllib.parse
names = {"F1": "../x", "F2": "centrum.env", "F3": "-rf", "F4": ".bashrc", "F5": "..", "F6": "a\\b/../../y"}
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        ref = urllib.parse.unquote(self.path.rsplit("/", 1)[-1])
        body = ("hostile " + ref + "\n").encode()
        self.send_response(200)
        self.send_header("Content-Disposition", "attachment; filename=\"%s\"" % names[ref])
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass
s = http.server.HTTPServer(("127.0.0.1", 0), H)
print(s.server_address[1], flush=True)
s.serve_forever()
' >"$WORK/stub.port" &
	STUB_PID=$!
	for _ in $(seq 1 50); do [[ -s "$WORK/stub.port" ]] && break; sleep 0.1; done
	mkdir -p "$WORK/S/sub"
	cp "$WORK/A/centrum" "$WORK/S/sub/centrum"
	printf "CENTRUM_URL='http://127.0.0.1:%s/api/v1'\nCENTRUM_TOKEN='ctm_stub'\n" "$(cat "$WORK/stub.port")" >"$WORK/S/sub/centrum.env"
	printf 'mine\n' >"$WORK/S/sub/.bashrc"
	before="$(tree_state "$WORK/S/sub")"
	for ref in F1 F2 F3 F4 F5 F6; do clean "$WORK/S/sub" ./centrum get "$ref" >/dev/null; done
	[[ "$(tree_state "$WORK/S/sub")" == "$before" && "$(listing "$WORK/S")" == "sub " && ! -e "$WORK/y" ]] ||
		fail "raw hostile names changed files outside centrum-files/"
	[[ "$(listing "$WORK/S/sub/centrum-files")" == "_. _._x _bashrc _rf a_b_.._.._y centrum.env " ]] ||
		fail "centrum-files/ holds $(listing "$WORK/S/sub/centrum-files")"
	ok "raw names ../x, centrum.env, -rf, .bashrc, .. and a\\b/../../y stay in centrum-files/"
	kill "$STUB_PID" 2>/dev/null || true
	wait "$STUB_PID" 2>/dev/null || true
	STUB_PID=""

	# Retries reuse the run's Idempotency-Key: a stub fails each first POST with 503.
	python3 -I -c '
import http.server, sys
seen = {}
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        key = self.headers.get("Idempotency-Key", "")
        print(self.path.split("?")[0], key, flush=True)
        n = seen[self.path] = seen.get(self.path, 0) + 1
        body = b"ok\n"
        self.send_response(503 if n == 1 else 200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass
s = http.server.HTTPServer(("127.0.0.1", 0), H)
print(s.server_address[1], flush=True)
s.serve_forever()
' >"$WORK/retry.log" &
	STUB_PID=$!
	for _ in $(seq 1 50); do [[ -s "$WORK/retry.log" ]] && break; sleep 0.1; done
	mkdir -p "$WORK/R"
	cp "$WORK/A/centrum" "$WORK/R/centrum"
	printf "CENTRUM_URL='http://127.0.0.1:%s/api/v1'\nCENTRUM_TOKEN='ctm_stub'\n" "$(head -n 1 "$WORK/retry.log")" >"$WORK/R/centrum.env"
	printf 'data\n' >"$WORK/R/f.txt"
	clean "$WORK/R" ./centrum upload f.txt --note "retry me" >/dev/null 2>&1
	clean "$WORK/R" ./centrum post progress -m "retry me" >/dev/null 2>&1
	kill "$STUB_PID" 2>/dev/null || true
	wait "$STUB_PID" 2>/dev/null || true
	STUB_PID=""
	for p in /api/v1/me/files /api/v1/me/messages; do
		keys="$(awk -v p="$p" '$1 == p { print $2 }' "$WORK/retry.log")"
		[[ "$(wc -l <<<"$keys")" == 2 && -n "$(head -n 1 <<<"$keys")" && "$(sort -u <<<"$keys" | wc -l)" == 1 ]] ||
			fail "POST $p retries did not reuse one Idempotency-Key: $(tr '\n' ' ' <<<"$keys")"
	done
	[[ "$(awk '$1 ~ /^\/api/ { print $2 }' "$WORK/retry.log" | sort -u | wc -l)" == 2 ]] || fail "two runs shared an Idempotency-Key"
	ok "a retried upload and post resend the run's Idempotency-Key; each run has its own"
else
	ok "python3 not found: skipped the raw-name stub"
fi

# ---------------------------------------------------------------------------
step "Reassignment handoff"
hjson 200 PUT "/agents/$A_ID/assignment" "{\"challenge_id\":\"$CH2\"}" >/dev/null
ok "Alice reassigned A to rev-me"
out="$(helper A checkin --objective "unpack the VM")"
contains "A's check-in reports the reassignment and switches" "$out" \
	"# Check-in: rev-me" \
	"You were reassigned from heap-of-trouble to rev-me; your status on heap-of-trouble is now finished. Work on rev-me now." \
	"first check-in on this challenge"
out="$(hjson 200 GET "/challenges/$CH/participants?kind=agent")"
check "A finished on heap-of-trouble, B still working" \
	"([.items[] | select(.agent.id == \"$A_ID\")][0].status == \"finished\") and ([.items[] | select(.agent.id == \"$B_ID\")][0].status == \"working\")" "$out"
out="$(agent_curl B 1 "s/objective=map%20the%20attack%20surface/objective=finish%20the%20heap/")"
contains "B's check-in: A's last finding and A finishing" "$out" "#6 finding · $A_NAME" "→ you · re #4" "- $A_NAME: finished"

# ---------------------------------------------------------------------------
step "Human view"
out="$(hjson 200 GET "/challenges/$CH2")"
check "rev-me: A assigned, active" ".assigned_agents[0].id == \"$A_ID\" and .progress_state == \"active\" and .attention == []" "$out"
out="$(hjson 200 GET "/challenges/$CH")"
check "heap-of-trouble: B assigned, active" ".assigned_agents | map(.id) == [\"$B_ID\"]" "$out"
out="$(hjson 200 GET "/competitions/$COMP/overview")"
check "overview: both challenges active, nothing needs attention" \
	".progress == {\"done\":0,\"active\":2,\"stalled\":0,\"idle\":0} and .attention == [] and (.working_on | length) == 2" "$out"
out="$(hjson 200 GET "/competitions/$COMP/challenges?progress_state=active&sort=last_progress")"
check "list filtered by progress state" '(.items | length) == 2' "$out"
hjson 200 PATCH "/challenges/$CH" '{"status":"solved"}' >/dev/null
out="$(helper B --json checkin)"
check "B is told the challenge is solved" '.events[0].type == "solved"' "$out"
helper B checkin --status finished >/dev/null
ok "B checked in finished"

# ---------------------------------------------------------------------------
step "Helper credential lookup"
mkdir -p "$WORK/bin" "$WORK/elsewhere" "$WORK/home/.config/centrum"
cp "$WORK/A/centrum" "$WORK/bin/centrum"
out="$(cd "$WORK/elsewhere" && "$WORK/A/centrum" --json me)"
check "centrum.env next to the script" ".agent.id == \"$A_ID\"" "$out"
out="$(cd "$WORK/B" && "$WORK/bin/centrum" --json me)"
check "./centrum.env in the current directory" ".agent.id == \"$B_ID\"" "$out"
cp "$WORK/A/centrum.env" "$WORK/home/.config/centrum/centrum.env"
out="$(cd "$WORK/elsewhere" && HOME="$WORK/home" "$WORK/bin/centrum" --json me)"
check "\$HOME/.config/centrum/centrum.env" ".agent.id == \"$A_ID\"" "$out"
out="$(cd "$WORK/A" && CENTRUM_URL="$API" CENTRUM_TOKEN="$(cat "$WORK/B.secret")" ./centrum --json me)"
check "the environment wins over centrum.env" ".agent.id == \"$B_ID\"" "$out"

step "Token revocation"
hjson 204 DELETE "/agents/$B_ID/tokens/$(cat "$WORK/B.token-id")" >/dev/null
out="$(agent_curl B 1)"
check "revoked token answers 401 immediately" '.status == 401 and (.type | endswith("invalid-token"))' "$out"
set +e
helper B me >/dev/null 2>&1
code=$?
set -e
[[ $code == 3 ]] || fail "centrum me with a revoked token exited $code, want 3"
ok "centrum stops with exit status 3 on 401"
md="$(hjson 200 GET "/agents/$B_ID/agents-md")"
check "GET agents-md after revocation: no credentials" '.includes_credentials == false and .env_file == null' "$md"
grep -qF -- "$(cat "$WORK/B.secret")" <<<"$md" && fail "GET agents-md contains the revoked token"
contains "GET agents-md asks for a new token" "$(jq -r .content <<<"$md")" "No credentials in this copy. Ask your user to create a new token"

printf '\n\033[32mSmoke test passed\033[0m: %d checks.\n' "$PASS"
