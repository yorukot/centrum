#!/usr/bin/env bash
# End-to-end smoke test of a supervisor running its fleet in real tmux: the paste flow of
# the supervisor's AGENTS.md, then `./centrum fleet ...` against a real server, on a private
# tmux socket.
#
#   scripts/smoke-fleet.sh
#   DATABASE_URL=postgres://... scripts/smoke-fleet.sh
#
# Builds and starts the server on a free port, then:
#   1. as a human: registers, creates a manual competition with four challenges and a
#      supervisor whose first three challenges each get a worker of two fake harnesses
#      (POST /supervisors), then adds 10 workers on the fourth;
#   2. the supervisor follows the paste flow (the Setup block) in an empty folder;
#   3. `fleet up` launches every worker with its harness's command and its model in
#      $CENTRUM_MODEL and $CENTRUM_EFFORT: one tmux window per challenge, and
#      the challenge with 10 workers gets windows of 8 and 2 panes; folders, files and modes
#      are checked, panes have no token in their environment, and each worker's own helper
#      reaches the server with the worker's token; running it again launches nothing;
#   4. status, check-in (with a human's instruction), peek, send, restart (in place), stop,
#      move (the pane changes window), add (into the first window with room), archive, stop
#      a whole challenge, health and report;
#   5. nothing printed a token.
#
# Requires bash, curl, jq, tmux (3.0+) and go. Exits non-zero on the first failure.
# KEEP_WORK=1 keeps the work directory and the tmux server (tmux -L <socket> attach).
#
# shellcheck disable=SC2016 # $CENTRUM_* are expanded by the fake agent, not here
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DATABASE_URL="${DATABASE_URL:-postgres://centrum:centrum@localhost:55432/centrum?sslmode=disable}"
WORK="$(mktemp -d)"
RUN="$(date +%s)-$RANDOM"
SOCK="centrum-smoke-$RUN"
SERVER_PID=""

cleanup() {
	local status=$?
	[[ -n "$SERVER_PID" ]] && kill "$SERVER_PID" 2>/dev/null && wait "$SERVER_PID" 2>/dev/null
	if [[ $status -ne 0 && -f "$WORK/server.log" ]]; then
		echo "--- last server log lines ---" >&2
		tail -n 20 "$WORK/server.log" >&2
	fi
	if [[ -n "${KEEP_WORK:-}" ]]; then
		echo "work directory kept: $WORK (tmux -L $SOCK attach)" >&2
	else
		tmux -L "$SOCK" kill-server 2>/dev/null || true
		rm -f "${TMUX_TMPDIR:-/tmp}/tmux-$(id -u)/$SOCK"
		if [[ $status -ne 0 ]]; then echo "work directory kept: $WORK" >&2; else rm -rf "$WORK"; fi
	fi
}
trap cleanup EXIT

for tool in curl jq tmux go; do command -v "$tool" >/dev/null || { echo "$tool is required" >&2; exit 1; }; done
unset CENTRUM_URL CENTRUM_TOKEN CENTRUM_AGENT CENTRUM_AGENT_ID TMUX TMUX_PANE

PASS=0
step() { printf '\n\033[1m== %s\033[0m\n' "$*"; }
ok() { PASS=$((PASS + 1)); printf '  \033[32mok\033[0m   %s\n' "$*"; }
fail() { printf '  \033[31mFAIL\033[0m %s\n' "$*" >&2; exit 1; }
check() {
	if jq -e "$2" >/dev/null 2>&1 <<<"$3"; then ok "$1"; else
		printf '%s\n' "$3" | head -c 2000 >&2
		echo >&2
		fail "$1 (expected: $2)"
	fi
}
contains() {
	local desc="$1" text="$2" needle
	shift 2
	for needle in "$@"; do
		grep -qF -- "$needle" <<<"$text" || { printf '%s\n' "$text" >&2; fail "$desc (missing: $needle)"; }
	done
	ok "$desc"
}
# same <description> <got> <want>
same() {
	[[ "$2" == "$3" ]] || { printf 'got:  %s\nwant: %s\n' "$2" "$3" >&2; fail "$1"; }
	ok "$1"
}

# ---------------------------------------------------------------------------
step "Server"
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
API="$BASE/api/v1"

JAR="$WORK/human.jar"
# hjson <expected-status> <METHOD> <path> [body]: the body, failing on another status.
hjson() {
	local want="$1" method="$2" path="$3" code
	local args=(-sS -o "$WORK/h.out" -w '%{http_code}' -X "$method" -b "$JAR" -c "$JAR" -H 'X-Centrum-Client: web')
	[[ -n "${4:-}" ]] && args+=(-H 'Content-Type: application/json' --data-binary "$4")
	code="$(curl "${args[@]}" "$API$path")"
	[[ "$code" == "$want" ]] || { cat "$WORK/h.out" >&2; echo >&2; fail "$method $path: HTTP $code, want $want"; }
	cat "$WORK/h.out"
}

# ---------------------------------------------------------------------------
step "Human setup"
TEAM="$(hjson 201 POST /auth/register "{\"email\":\"fleet-$RUN@example.test\",\"password\":\"smoke-password-$RUN\",\"display_name\":\"Alice\"}" | jq -r .workspace.id)"
COMP="$(hjson 201 POST /competitions "{\"team_id\":\"$TEAM\",\"name\":\"Fleet CTF $RUN\",\"provider_kind\":\"manual\"}" | jq -r .id)"
challenge() { hjson 201 POST "/competitions/$COMP/challenges" "{\"name\":\"$1\",\"category\":\"$2\",\"points\":100}" | jq -r .id; }
CA="$(challenge "baby sqli" web)"
CB="$(challenge "heap-1" pwn)"
CC="$(challenge "rev me" rev)"
CD="$(challenge "big one" misc)"
ok "competition with baby sqli, heap-1, rev me and big one"
# Each of the first three challenges gets one fake-a and one fake-b worker, named on
# from one prefix: $W-1 (fake-a) and $W-2 (fake-b) on baby sqli, and so on.
CREATED="$(hjson 201 POST /supervisors "{\"team_id\":\"$TEAM\",\"name\":\"overseer-$RUN\",
	\"challenge_ids\":[\"$CA\",\"$CB\",\"$CC\"],\"workers\":[
	{\"harness\":\"fake-a\",\"model\":\"model-a (high)\",\"count\":1,\"name_prefix\":\"w$RUN\"},
	{\"harness\":\"fake-b\",\"model\":\"model-b\",\"count\":1,\"name_prefix\":\"w$RUN\"}]}")"
check "a supervisor with 6 workers, harnesses alternating" '(.workers | length) == 6 and .supervisor.kind == "supervisor"
	and ([.workers[].harness] == ["fake-a", "fake-b", "fake-a", "fake-b", "fake-a", "fake-b"])' "$CREATED"
SUP_ID="$(jq -r .supervisor.id <<<"$CREATED")"
check "10 more on big one" '(.items | length) == 10' "$(hjson 201 POST "/supervisors/$SUP_ID/workers" \
	"{\"challenge_id\":\"$CD\",\"count\":10,\"harness\":\"fake-a\",\"model\":\"model-a (high)\"}")"
SUP_NAME="overseer-$RUN"
W="w$RUN" # worker names are $W-1 ... $W-16
jq -r .token.agents_md <<<"$CREATED" >"$WORK/supervisor.AGENTS.md"
check "the supervisor's AGENTS.md is the supervisor manual, without a default prompt" \
	'.token.default_prompt == null and (.token.agents_md | contains("./centrum fleet checkin"))' "$CREATED"

# ---------------------------------------------------------------------------
step "Paste flow"
mkdir "$WORK/home"
awk '/^## /{ s = ($0 ~ /^## Setup/) } s && /^```/ { if (code) exit; code = 1; next } s && code { print }' \
	"$WORK/supervisor.AGENTS.md" >"$WORK/setup.sh"
(cd "$WORK/home" && env -i PATH="$PATH" HOME="$WORK/home" bash "$WORK/setup.sh") >"$WORK/setup.out" 2>&1 ||
	{ cat "$WORK/setup.out" >&2; fail "the Setup block failed"; }
HERE="$WORK/home/$SUP_NAME"
[[ -f "$HERE/centrum.env" && -x "$HERE/centrum" ]] || fail "Setup did not write centrum.env and the helper"
ok "Setup wrote $SUP_NAME/centrum.env and the helper"

OUT="$WORK/out" # every helper output, checked for tokens at the end
: >"$OUT"
# fleet <args...>: the supervisor's helper in its folder, nothing exported but the socket.
fleet() {
	(cd "$HERE" && env -i PATH="$PATH" HOME="$WORK/home" TMPDIR="${TMPDIR:-/tmp}" CENTRUM_TMUX_SOCKET="$SOCK" \
		./centrum fleet "$@") 2>&1 | tee -a "$OUT"
}
tm() { tmux -L "$SOCK" "$@"; }
SESSION="centrum-$SUP_NAME"
# windows: "name panes" of the session's worker windows, sorted.
windows() { tm list-windows -t "=$SESSION:" -F '#{window_name} #{window_panes}' | grep -v '^centrum ' | LC_ALL=C sort | tr '\n' ' '; }
# pane_of <worker>: "pane-id window-name" of the worker's pane.
pane_of() { tm list-panes -a -F '#{@centrum_name} #{pane_id} #{window_name}' | awk -v n="$1" '$1 == n { print $2, $3 }'; }

cat >"$WORK/fake-agent.sh" <<'EOF'
#!/bin/sh
echo "kickoff: $CENTRUM_KICKOFF"
printf 'args:'; printf ' [%s]' "$@"; echo
echo "token=[${CENTRUM_TOKEN-unset}] folder=$(basename "$(dirname "$PWD")")/$(basename "$PWD")"
if ./centrum me | grep -q '"kind": *"agent"'; then echo "me: ok"; else echo "me: failed"; fi
exec sleep 600
EOF
chmod +x "$WORK/fake-agent.sh"
RUN_A="fake-a=$WORK/fake-agent.sh a \"\$CENTRUM_MODEL\" \${CENTRUM_EFFORT:+--effort \"\$CENTRUM_EFFORT\"}"
RUN_B="fake-b=$WORK/fake-agent.sh b \"\$CENTRUM_MODEL\" \${CENTRUM_EFFORT:+--effort \"\$CENTRUM_EFFORT\"}"

# ---------------------------------------------------------------------------
step "fleet up"
up="$(fleet up --run "$RUN_A" --run "$RUN_B")"
same "16 workers launched" "$(grep -c '^launched ' <<<"$up")" 16
contains "fleet up says how to attach" "$up" "tmux -L $SOCK attach -t $SESSION"
same "windows: one per challenge, 8 + 2 for the big one" "$(windows)" "baby-sqli 2 big-one 8 big-one-2 2 heap-1 2 rev-me 2 "
for i in 1 7 16; do
	case $i in 1) dir="baby-sqli/$W-1" ;; 7) dir="big-one/$W-7" ;; 16) dir="big-one/$W-16" ;; esac
	[[ -f "$HERE/$dir/AGENTS.md" && -x "$HERE/$dir/centrum" ]] || fail "missing files in $dir"
	same "$dir/centrum.env has mode 600" "$(stat -c %a "$HERE/$dir/centrum.env")" 600
done
grep -q 'ctm_' "$HERE/baby-sqli/$W-1/AGENTS.md" && fail "a worker's AGENTS.md holds a token"
ok "workers' AGENTS.md hold no token"
sleep 3
peek="$(fleet peek "$W-16")"
contains "the worker's pane: kickoff, no token in its environment, its own helper works" "$peek" \
	"kickoff: Read AGENTS.md in this folder and follow it." "token=[]" "folder=big-one/$W-16" "me: ok"
contains "a fake-a worker ran fake-a's command with its model and effort" "$peek" "args: [a] [model-a] [--effort] [high]"
peek="$(fleet peek "$W-2")"
contains "a fake-b worker ran fake-b's command" "$peek" "args: [b] [model-b]"
grep -qF -- '[--effort]' <<<"$peek" && fail "a worker whose model has no level got --effort"
ok "and no --effort, as its model has no level"
again="$(fleet up --run "$RUN_A" --run "$RUN_B")"
same "running fleet up again launches nothing" "$(grep -c '^skipped .*: running' <<<"$again")" 16
same "and opens no window" "$(windows)" "baby-sqli 2 big-one 8 big-one-2 2 heap-1 2 rev-me 2 "

# ---------------------------------------------------------------------------
step "status and check-in"
status="$(fleet status)"
same "fleet status lists 16 live panes" "$(grep -c ' live ' <<<"$status")" 16
contains "fleet status shows the overflow window" "$status" "big-one-2"
hjson 201 POST "/supervisors/$SUP_ID/messages" '{"content":"Move one worker from heap-1 to big one."}' >/dev/null
checkin="$(fleet checkin)"
contains "the check-in has the instruction and the panes" "$checkin" "# Fleet check-in: $SUP_NAME" \
	"## Instructions" "Move one worker from heap-1 to big one." "## Panes" "$W-16: live in window big-one-2"
checkin="$(fleet checkin)"
grep -q "## Instructions" <<<"$checkin" && fail "the instruction came twice"
ok "the instruction comes once"

# ---------------------------------------------------------------------------
step "send, restart, stop"
fleet send "$W-1" "hello-from-the-supervisor" >/dev/null
sleep 1
contains "send typed into the pane" "$(fleet peek "$W-1")" "hello-from-the-supervisor"
before="$(pane_of "$W-2")"
fleet restart "$W-2" >/dev/null
same "restart respawns in place" "$(pane_of "$W-2")" "$before"
agent2="$(jq -r --arg n "$W-2" '.workers[] | select(.name == $n) | .id' <<<"$CREATED")"
check "restart reported health starting" '.health.state == "starting"' "$(hjson 200 GET "/agents/$agent2")"
fleet stop "$W-1" >/dev/null
[[ -z "$(pane_of "$W-1")" ]] || fail "stop left the pane"
contains "fleet up skips a worker whose harness has no command" "$(fleet up --run "$RUN_B" "$W-1")" \
	"skipped $W-1: no --run for its harness fake-a"
agent1="$(jq -r --arg n "$W-1" '.workers[] | select(.name == $n) | .id' <<<"$CREATED")"
check "stop closed the pane and reported health stopped" '.health.state == "stopped"' "$(hjson 200 GET "/agents/$agent1")"

# ---------------------------------------------------------------------------
step "move and add"
fleet move "$W-3" "big one" >/dev/null
same "move: the pane changed window, into the window with room" "$(pane_of "$W-3" | cut -d' ' -f2)" "big-one-2"
[[ -f "$HERE/big-one/$W-3/AGENTS.md" ]] || fail "move did not write the new folder"
ok "move wrote big-one/$W-3"
fleet stop "$W-7" >/dev/null
same "big-one has room after a stop" "$(windows)" "baby-sqli 1 big-one 7 big-one-2 3 heap-1 1 rev-me 2 "
added="$(fleet add "big one" -n 2 --run "$RUN_A")"
same "fleet add launched 2 workers" "$(grep -c '^launched ' <<<"$added")" 2
same "the first goes into the first window with room" "$(windows)" "baby-sqli 1 big-one 8 big-one-2 4 heap-1 1 rev-me 2 "

# ---------------------------------------------------------------------------
step "archive, stop a challenge, health, report"
fleet archive "$W-4" >/dev/null
[[ -z "$(pane_of "$W-4")" ]] || fail "archive left the pane"
agent4="$(jq -r --arg n "$W-4" '.workers[] | select(.name == $n) | .id' <<<"$CREATED")"
check "archive archived the worker" '.archived_at != null' "$(hjson 200 GET "/agents/$agent4")"
fleet stop "big one" >/dev/null
same "stopping a challenge closes all its windows" "$(windows)" "baby-sqli 1 rev-me 2 "
health="$(fleet health "$W-5" stuck -m "waiting for input")"
contains "health" "$health" "$W-5: stuck (waiting for input)"
fleet report -m "Moved $W-3 to big one, then stopped big one." >/dev/null
check "the report is in the thread" '.items[-1].sender_kind == "supervisor" and (.items[-1].content | contains("stopped big one"))' \
	"$(hjson 200 GET "/supervisors/$SUP_ID/messages")"

# ---------------------------------------------------------------------------
step "tokens"
if grep -q 'ctm_' "$OUT" "$WORK/setup.out"; then fail "a helper printed a token"; fi
ok "no helper output contains a token"

printf '\n\033[32mall %d checks passed\033[0m\n' "$PASS"
