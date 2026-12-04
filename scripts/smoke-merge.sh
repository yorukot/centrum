#!/usr/bin/env bash
# End-to-end smoke test of challenge merging (workspaces) with curl.
#
#   scripts/smoke-merge.sh
#   DATABASE_URL=postgres://... scripts/smoke-merge.sh
#   SMOKE_URL=http://127.0.0.1:8080 scripts/smoke-merge.sh   # use a running server
#
# Builds and starts the server on a free port (unless SMOKE_URL is set), then:
#   1. as a human: registers (joining the workspace), creates a manual competition, two challenges
#      ("part 1" and "part 2") and two agents with tokens;
#   2. agent P works in part 1, agent S in part 2; both post and poll their inbox; S is
#      also assigned to part 2 and checks in through integrations/scripts/centrum.sh;
#   3. agents may not merge (403); the human merges part 2 into part 1;
#   4. reads through part 2 now show the workspace (merged_into, workspace_challenge_id,
#      list rows, history), messages posted through part 2 land in part 1;
#   5. both agents follow the cursor rule (workspace_challenge_id/workspace_epoch changed:
#      drop the cursor, after=last, dedupe by id) and see every message exactly once;
#      S's check-in (centrum.sh) reports the merge as an important event;
#   6. unmerge: part 2 starts empty, part 1 keeps everything, S's check-in reports the
#      split; validation errors.
#
# Requires bash, curl, jq and go (to build). Exits non-zero on the first failure.
# KEEP_WORK=1 keeps the work directory (server log).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DATABASE_URL="${DATABASE_URL:-postgres://centrum:centrum@localhost:55432/centrum?sslmode=disable}"
WORK="$(mktemp -d)"
RUN="$(date +%s)-$RANDOM"
SERVER_PID=""

cleanup() {
	local status=$?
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

# ---------------------------------------------------------------------------
step "Server"
if [[ -n "${SMOKE_URL:-}" ]]; then
	BASE="${SMOKE_URL%/}"
	ok "using running server at $BASE"
else
	(cd "$ROOT/backend" && go build -o "$WORK/centrum" ./cmd/server)
	PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])' 2>/dev/null ||
		echo $((20000 + RANDOM % 20000)))"
	BASE="http://127.0.0.1:$PORT"
	DATABASE_URL="$DATABASE_URL" CENTRUM_ADDR="127.0.0.1:$PORT" CENTRUM_PUBLIC_URL="$BASE" \
		CENTRUM_DATA_DIR="$WORK/data" CENTRUM_ALLOW_SIGNUP=true \
		"$WORK/centrum" >"$WORK/server.log" 2>&1 &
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

# call <expected-status> <METHOD> <path> [json-body] [auth: human|<token>]: the body.
JAR="$WORK/human.jar"
call() {
	local want="$1" method="$2" path="$3" body="${4:-}" who="${5:-human}" code
	local args=(-sS -o "$WORK/out" -w '%{http_code}' -X "$method")
	if [[ "$who" == human ]]; then
		args+=(-b "$JAR" -c "$JAR" -H 'X-Centrum-Client: web')
	else
		args+=(-H "Authorization: Bearer $who")
	fi
	[[ -n "$body" ]] && args+=(-H 'Content-Type: application/json' --data-binary "$body")
	code="$(curl "${args[@]}" "$API$path")"
	[[ "$code" == "$want" ]] || { cat "$WORK/out" >&2; echo >&2; fail "$method $path: HTTP $code, want $want"; }
	cat "$WORK/out"
}

# follow <token> <challenge> <state-prefix>: drain the inbox like AGENTS.md says. State
# files: <prefix>.cursor, <prefix>.workspace ("<id> <epoch>") and <prefix>.seen (ids).
# Prints the number of new (deduplicated) messages.
follow() {
	local tok="$1" ch="$2" st="$3" after page ws saved new=0 id
	after="$(cat "$st.cursor" 2>/dev/null || echo last)"
	saved="$(cat "$st.workspace" 2>/dev/null || true)"
	touch "$st.seen"
	while :; do
		page="$(call 200 GET "/challenges/$ch/inbox?after=$after&limit=2" "" "$tok")"
		for id in $(jq -r '.items[].id' <<<"$page"); do
			grep -qx "$id" "$st.seen" || { echo "$id" >>"$st.seen"; new=$((new + 1)); }
		done
		ws="$(jq -r '"\(.workspace_challenge_id) \(.workspace_epoch)"' <<<"$page")"
		if [[ -n "$saved" && "$ws" != "$saved" ]]; then
			after=last # the seq space changed: drop the cursor, resume from the server cursor
		else
			after="$(jq -r .next_cursor <<<"$page")"
			[[ "$(jq -r .has_more <<<"$page")" == true ]] || { saved="$ws"; break; }
		fi
		saved="$ws"
	done
	echo "$after" >"$st.cursor"
	echo "$saved" >"$st.workspace"
	echo "$new"
}

# ---------------------------------------------------------------------------
step "Setup"
# One team per installation: Alice creates the workspace (fresh database) or joins it.
TEAM="$(call 201 POST /auth/register "{\"email\":\"merge-$RUN@example.test\",\"password\":\"smoke-password-$RUN\",\"display_name\":\"Alice\"}" | jq -r .workspace.id)"
COMP="$(call 201 POST /competitions "{\"team_id\":\"$TEAM\",\"name\":\"Merge CTF\",\"provider_kind\":\"manual\"}" | jq -r .id)"
P1="$(call 201 POST "/competitions/$COMP/challenges" '{"name":"vm part 1","category":"rev","points":200}' | jq -r .id)"
P2="$(call 201 POST "/competitions/$COMP/challenges" '{"name":"vm part 2","category":"rev","points":300}' | jq -r .id)"
mk_agent() {
	local id
	id="$(call 201 POST /agents "{\"team_id\":\"$TEAM\",\"name\":\"$1-$RUN\"}" | jq -r .id)"
	call 201 POST "/agents/$id/tokens" '{"name":"smoke"}' | jq -r .secret
}
TOK_P="$(mk_agent p)"
TOK_S="$(mk_agent s)"
ok "team, competition, challenges part 1 ($P1) and part 2 ($P2), agents P and S"

call 201 PUT "/challenges/$P1/participation" '{"objective":"VM dispatcher"}' "$TOK_P" >/dev/null
call 201 PUT "/challenges/$P2/participation" '{"objective":"VM bytecode"}' "$TOK_S" >/dev/null
call 201 POST "/challenges/$P1/messages" '{"content":"part 1: dispatcher at 0x401000"}' >/dev/null
call 201 POST "/challenges/$P1/messages" '{"content":"P: opcode table found","kind":"finding"}' "$TOK_P" >/dev/null
call 201 POST "/challenges/$P2/messages" '{"content":"part 2 uses the same VM"}' >/dev/null
call 201 POST "/challenges/$P2/messages" '{"content":"S: bytecode is XORed with 0x37","kind":"finding"}' "$TOK_S" >/dev/null
[[ "$(follow "$TOK_P" "$P1" "$WORK/p")" == 2 ]] || fail "P should see 2 messages in part 1"
[[ "$(follow "$TOK_S" "$P2" "$WORK/s")" == 2 ]] || fail "S should see 2 messages in part 2"
call 201 POST "/challenges/$P2/messages" '{"content":"part 2: unseen before the merge"}' >/dev/null
ok "both agents polled their own challenge; one message in part 2 is still unseen"

HELPER="$ROOT/integrations/scripts/centrum.sh"
export CENTRUM_URL="$API"
S_ID="$(call 200 GET /me "" "$TOK_S" | jq -r .agent.id)"
call 200 PUT "/agents/$S_ID/assignment" "{\"challenge_id\":\"$P2\"}" >/dev/null
out="$(CENTRUM_TOKEN="$TOK_S" bash "$HELPER" --json checkin)" || fail "centrum.sh checkin before the merge"
check "S checks in on part 2 (its own workspace) and gets the unseen message" \
	".challenge.id == \"$P2\" and .challenge.workspace_challenge_id == \"$P2\" and ([.messages[].content] == [\"part 2: unseen before the merge\"])" "$out"

# ---------------------------------------------------------------------------
step "Merge"
out="$(curl -sS -X POST -H "Authorization: Bearer $TOK_P" -H 'Content-Type: application/json' \
	--data-binary "{\"into_challenge_id\":\"$P1\"}" "$API/challenges/$P2/merge")"
check "agents may not merge (403 agent-forbidden)" '.status == 403 and (.type | endswith("agent-forbidden"))' "$out"
call 422 POST "/challenges/$P2/merge" "{\"into_challenge_id\":\"$P2\"}" >/dev/null
ok "merging a challenge into itself is 422"
out="$(call 200 POST "/challenges/$P2/merge" "{\"into_challenge_id\":\"$P1\"}")"
check "merge returns the primary with part 2 merged" \
	".id == \"$P1\" and .merged_count == 1 and .merged_challenges[0].id == \"$P2\" and .message_seq == 5" "$out"
call 409 POST "/challenges/$P2/merge" "{\"into_challenge_id\":\"$P1\"}" >/dev/null
ok "merging an already merged challenge is 409"

out="$(call 200 GET "/challenges/$P2")"
check "part 2 detail shows its workspace" \
	".merged_into.id == \"$P1\" and .merged_into_id == \"$P1\" and .workspace_challenge_id == \"$P1\" and .message_count == 5 and .points == 300" "$out"
out="$(call 200 GET "/competitions/$COMP/challenges")"
check "list rows: part 2 nested under part 1 with the workspace's values" \
	"(.items | map(select(.id == \"$P2\"))[0] | .merged_into_id == \"$P1\" and .message_count == 5 and .agent_participant_count == 2) and
	 (.items | map(select(.id == \"$P1\"))[0] | .merged_count == 1)" "$out"
out="$(call 200 GET "/challenges/$P2/messages")"
check "history through part 2 is the workspace timeline (seq 1-5, origins kept)" \
	".workspace_challenge_id == \"$P1\" and .workspace_epoch == 1 and ([.items[].seq] == [1,2,3,4,5]) and
	 ([.items[] | select(.origin_challenge_id == \"$P2\")] | length) == 3" "$out"
out="$(call 201 POST "/challenges/$P2/messages" '{"content":"S: posted through part 2 after the merge"}' "$TOK_S")"
check "a message posted through part 2 lands in part 1" ".challenge_id == \"$P1\" and .origin_challenge_id == \"$P2\" and .seq == 6" "$out"

# ---------------------------------------------------------------------------
step "Agent cursors"
[[ "$(follow "$TOK_P" "$P1" "$WORK/p")" == 4 ]] || fail "P should see the 3 moved messages and 1 new one"
ok "P (primary's agent) sees the moved and new messages exactly once"
n="$(follow "$TOK_S" "$P2" "$WORK/s")"
[[ "$n" == 4 ]] || fail "S should see 4 new messages after dedupe, saw $n"
[[ "$(sort -u "$WORK/s.seen" | wc -l)" -eq 6 && "$(wc -l <"$WORK/s.seen")" -eq 6 ]] || fail "S lost or repeated messages"
[[ "$(cat "$WORK/s.workspace")" == "$P1 1" ]] || fail "S did not store the new workspace"
ok "S (merged challenge's agent) followed the cursor rule: all 6 messages, none twice"
out="$(CENTRUM_TOKEN="$TOK_S" bash "$HELPER" checkin)" || fail "centrum.sh checkin after the merge"
if ! grep -qF "vm part 2 was merged into vm part 1" <<<"$out" || ! grep -qF "merged with: vm part 1" <<<"$out"; then
	printf '%s\n' "$out" >&2
	fail "S's check-in did not report the merge"
fi
ok "S's check-in (centrum.sh) reports the merge as an important event"

# ---------------------------------------------------------------------------
step "Unmerge"
out="$(call 200 DELETE "/challenges/$P2/merge")"
check "unmerge returns part 2 on its own" ".id == \"$P2\" and .merged_into_id == null and .workspace_challenge_id == \"$P2\" and .message_count == 0" "$out"
call 409 DELETE "/challenges/$P2/merge" >/dev/null
ok "unmerging a challenge that is not merged is 409"
out="$(call 200 GET "/challenges/$P1/messages")"
check "part 1 keeps every message" ".workspace_epoch == 2 and (.items | length) == 6" "$out"
out="$(call 200 GET "/challenges/$P2/messages")"
check "part 2 starts with an empty thread" ".workspace_challenge_id == \"$P2\" and .latest_seq == 0 and (.items | length) == 0" "$out"
out="$(call 201 POST "/challenges/$P2/messages" '{"content":"part 2 again"}')"
check "part 2 works independently" ".challenge_id == \"$P2\" and .seq == 1" "$out"
out="$(CENTRUM_TOKEN="$TOK_S" bash "$HELPER" --json checkin)" || fail "centrum.sh checkin after the unmerge"
check "S's check-in reports the split and part 2's own thread" \
	".events[0].type == \"unmerged\" and .challenge.workspace_challenge_id == \"$P2\" and ([.messages[].content] == [\"part 2 again\"])" "$out"

printf '\n\033[32mmerge smoke test passed\033[0m (%d checks)\n' "$PASS"
