#!/usr/bin/env bash
# centrum: optional helper for agents that work in Centrum.
#
# Every command is one HTTP request to the agent layer (/api/v1/me/...) that
# AGENTS.md also shows as plain curl; the helper only saves typing. Needs
# bash and curl; jq is optional (prettier JSON and error messages).
#
# Supervisors use the `fleet` commands, which also need jq and tmux 3.0 or
# newer: they write each worker's folder under this script's folder and run
# the workers in tmux panes tagged with the worker's ID
# (docs/src/content/docs/agents/supervisor.md). CENTRUM_TMUX_SOCKET selects
# a tmux socket (tmux -L), for tests.
#
# Credentials: CENTRUM_URL and CENTRUM_TOKEN from the environment, otherwise
# the first centrum.env found in this script's directory, the current
# directory, or ~/.config/centrum/. Run `centrum help` for the commands.
#
# Output is Markdown (the server's compact format); --json switches to JSON.
# Requests failing with 429, 5xx or a network error are retried with
# exponential backoff (not a 429 asking to wait longer than 8 seconds). Each
# run sends one Idempotency-Key on its POST and reuses it on every retry, so a
# retry after a lost response never posts a message or stores a file twice.
set -euo pipefail

PROG="${0##*/}"
MAX_TRIES="${CENTRUM_MAX_TRIES:-5}"
FORMAT=markdown

usage() {
	cat <<EOF
Usage: $PROG [--json] <command> [arguments]

  checkin [--status S] [--objective TEXT]
                         Heartbeat + everything new since your last check-in
                         (status: working, idle, blocked, finished).
  challenge              Your assigned challenge: description, connection,
                         files, participants, recent findings.
  messages [--after N]   Message history (default: the newest ones).
  post <kind> [FILE|-] [-m TEXT] [--to a,b] [--reply N]
                         Post a message; the body is FILE, TEXT or stdin.
                         kind: finding, progress, blocker, request, discussion.
  ack N...               Acknowledge messages by number (#41 or 41).
  files                  List the challenge's files (F1, F2, ...).
  get F3 [-o PATH] [--force]
                         Download a file into centrum-files/ next to this
                         script (never overwrites; -o PATH needs --force to
                         overwrite).
  upload PATH [--note TEXT] [--kind K] [--name NAME]
                         Upload a file; with --note also post a message.
  flag VALUE|- [--note TEXT] [--challenge NAME]
                         Propose a flag (- reads it from stdin). A human
                         submits it; the verdict arrives at check-in.
  flags                  Flags already proposed or tried, with results.
  me                     Who this token belongs to, and your assignment.

Supervisors (needs jq and tmux; NAME is a worker, CHALLENGE a challenge's
folder, name or ID):
  fleet [status]         Windows, workers, last seen, status, panes, health.
  fleet checkin          Your user's new instructions, fleet events, panes.
  fleet challenges [--all]
                         Challenges you can put workers on.
  fleet thread [--after N]
                         The thread with your user.
  fleet up --run CMD [NAME|CHALLENGE...]
                         Write the workers' folders and launch every worker
                         without a live pane (CMD runs in the worker's
                         folder; \$CENTRUM_KICKOFF holds the first prompt).
  fleet peek NAME [-n 40]
                         The last lines of the worker's pane.
  fleet send NAME TEXT   Type TEXT into the worker's pane, then Enter.
  fleet restart NAME [--run CMD]
                         Relaunch the worker in its folder (default: the
                         pane's last CMD).
  fleet stop NAME|CHALLENGE
                         Close the worker's pane or the challenge's windows.
  fleet health NAME STATE [-m NOTE]
                         Report health: starting, running, waiting, stuck,
                         crashed, stopped.
  fleet report [FILE|-] [-m TEXT]
                         Post a report to your user.
  fleet add CHALLENGE [-n N] [--harness H] [--model M] [--prefix P] [--run CMD]
                         Add workers (and launch them with --run).
  fleet move NAME CHALLENGE [--run CMD]
                         Move a worker and relaunch it in its new folder.
  fleet archive NAME     Archive a worker and close its pane.

Environment: CENTRUM_URL, CENTRUM_TOKEN (or a centrum.env file); CENTRUM_MAX_TRIES;
CENTRUM_TMUX_SOCKET.
Exit status: 0 ok, 1 request failed, 2 usage error, 3 token rejected (stop and
tell your user), 4 no assignment (ask your user to assign you a challenge).
EOF
}

die() {
	printf '%s: %s\n' "$PROG" "$*" >&2
	exit 2
}
have_jq() { command -v jq >/dev/null 2>&1; }

# HERE is the folder holding this script: the agent's own folder. SELF is
# the script itself (fleet up copies it into each worker's folder).
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" 2>/dev/null && pwd || echo .)"
SELF="$HERE/${BASH_SOURCE[0]##*/}"

# load_env: CENTRUM_* from the environment, else the first centrum.env found.
# The file's values are not exported, so the commands this script runs
# (tmux, and through it the workers' panes) never inherit the token.
load_env() {
	if [[ -z "${CENTRUM_URL:-}" || -z "${CENTRUM_TOKEN:-}" ]]; then
		local f
		for f in "$HERE/centrum.env" "./centrum.env" "${HOME:-}/.config/centrum/centrum.env"; do
			if [[ -r "$f" ]]; then
				# shellcheck disable=SC1090
				. "$f"
				break
			fi
		done
	fi
	[[ -n "${CENTRUM_URL:-}" ]] || die "CENTRUM_URL is not set and no centrum.env was found (see AGENTS.md)"
	[[ -n "${CENTRUM_TOKEN:-}" ]] || die "CENTRUM_TOKEN is not set and no centrum.env was found (see AGENTS.md)"
	CENTRUM_URL="${CENTRUM_URL%/}"
}

TMP="$(mktemp -d)"
# KEY is this run's Idempotency-Key, sent with the POST and its retries.
KEY="centrum-$(od -An -N12 -tx1 /dev/urandom 2>/dev/null | tr -d ' \n' || true)"
[[ "$KEY" != centrum- ]] || KEY="centrum-$(date +%s)-$$-$RANDOM$RANDOM"
trap 'rm -rf "$TMP"' EXIT

# urlencode <text>
urlencode() {
	local LC_ALL=C s="$1" out="" c i
	for ((i = 0; i < ${#s}; i++)); do
		c="${s:i:1}"
		case "$c" in
		[a-zA-Z0-9.~_-]) out+="$c" ;;
		*) out+="$(printf '%%%02X' "'$c")" ;;
		esac
	done
	printf '%s' "$out"
}

# request <METHOD> <path> [curl args...]: writes the body to $TMP/body and
# the headers to $TMP/headers, prints the HTTP status. Retries 429, 5xx and
# network errors with backoff, but not a 429 with a Retry-After above 8 s. A
# POST carries this run's Idempotency-Key ($KEY), the same on every retry.
# With NO_RETRY set only 429 is retried: for a POST the server does not
# replay, where a retry after a lost response would act twice.
NO_RETRY=""
request() {
	local method="$1" path="$2"
	shift 2
	local accept="text/markdown"
	[[ "$FORMAT" == json ]] && accept="application/json"
	local args=(-sS -o "$TMP/body" -D "$TMP/headers" -w '%{http_code}' -X "$method"
		-H "Authorization: Bearer $CENTRUM_TOKEN" -H "Accept: $accept")
	[[ "$method" == POST ]] && args+=(-H "Idempotency-Key: $KEY")
	local try=1 code delay after
	while :; do
		code="$(curl "${args[@]}" "$@" "$CENTRUM_URL$path" 2>"$TMP/err" || true)"
		[[ -n "$code" ]] || code=000
		case "$code" in
		000 | 429 | 5??)
			if ((try >= MAX_TRIES)); then break; fi
			if [[ -n "$NO_RETRY" && "$code" != 429 ]]; then break; fi
			after="$(sed -n 's/^[Rr]etry-[Aa]fter:[[:space:]]*\([0-9][0-9]*\).*/\1/p' "$TMP/headers" 2>/dev/null | tail -n 1)"
			if [[ "$code" == 429 && -n "$after" ]] && ((after > 8)); then break; fi
			delay=$((1 << (try - 1)))
			printf '%s: %s %s failed (%s), retrying in %ss\n' "$PROG" "$method" "$path" "$code" "$delay" >&2
			sleep "$delay"
			try=$((try + 1))
			;;
		*) break ;;
		esac
	done
	if [[ "$code" == 000 ]]; then
		printf '%s: %s %s: network error: %s\n' "$PROG" "$method" "$path" "$(cat "$TMP/err")" >&2
	fi
	printf '%s' "$code"
}

# problem <code>: prints the problem in $TMP/body to stderr.
problem() {
	if have_jq && jq -e . "$TMP/body" >/dev/null 2>&1; then
		jq -r '"HTTP \(.status) \((.type // "") | sub("urn:centrum:problem:"; "")): \(.detail // .title)"
			+ ((.errors // []) | map("\n  \(.field): \(.message)") | join(""))' "$TMP/body" >&2
	else
		printf 'HTTP %s: %s\n' "$1" "$(cat "$TMP/body")" >&2
	fi
}

# try <METHOD> <path> [curl args...]: request; on success the body is in
# $TMP/body. A failure prints the problem and returns 1; a rejected token
# (401) exits with 3.
try() {
	local code
	code="$(request "$@")"
	if [[ "$code" == 000 ]]; then return 1; fi
	if [[ "$code" == 401 ]]; then
		printf '%s: the token was rejected (401). Stop using Centrum and tell your user.\n' "$PROG" >&2
		exit 3
	fi
	if ((code >= 400)); then
		problem "$code"
		if [[ "$code" == 409 ]] && grep -q 'no-assignment' "$TMP/body"; then exit 4; fi
		return 1
	fi
}

# call <METHOD> <path> [curl args...]: try, but exit on failure (1, or 3 on
# 401, 4 on no-assignment).
call() {
	try "$@" || exit 1
}

# jtry / jcall: try / call with a JSON response.
jtry() {
	local FORMAT=json
	try "$@"
}
jcall() {
	local FORMAT=json
	call "$@"
}

show() {
	[[ -s "$TMP/body" ]] || return 0
	if [[ "$FORMAT" == json ]] && have_jq; then jq . "$TMP/body"; else cat "$TMP/body"; fi
}

cmd_checkin() {
	local q=""
	while (($#)); do
		case "$1" in
		--status) q+="&status=$(urlencode "${2:?--status needs a value}")"; shift 2 ;;
		--objective) q+="&objective=$(urlencode "${2?--objective needs a value}")"; shift 2 ;;
		*) die "checkin: unknown option $1" ;;
		esac
	done
	call POST "/me/checkin${q:+?${q#&}}"
	show
}

cmd_messages() {
	local q=""
	while (($#)); do
		case "$1" in
		--after) q="?after=${2:?--after needs a number}"; q="${q//#/}"; shift 2 ;;
		*) die "messages: unknown option $1" ;;
		esac
	done
	call GET "/me/messages$q"
	show
}

cmd_post() {
	local kind="${1:-}"
	[[ -n "$kind" ]] || die "usage: post <kind> [FILE|-] [-m TEXT] [--to a,b] [--reply N]"
	shift
	local src="-" text="" have_text=false q
	q="kind=$(urlencode "$kind")"
	while (($#)); do
		case "$1" in
		--to) q+="&to=$(urlencode "${2:?--to needs agent names}")"; shift 2 ;;
		--reply) q+="&reply=$(urlencode "${2:?--reply needs a message number}")"; shift 2 ;;
		-m | --message) text="${2?-m needs text}"; have_text=true; shift 2 ;;
		-*) [[ "$1" == - ]] || die "post: unknown option $1"; src=-; shift ;;
		*) src="$1"; shift ;;
		esac
	done
	if [[ "$have_text" == true ]]; then
		printf '%s' "$text" >"$TMP/content"
	elif [[ "$src" == - ]]; then
		cat >"$TMP/content"
	else
		[[ -r "$src" ]] || die "post: cannot read $src"
		cp "$src" "$TMP/content"
	fi
	[[ -s "$TMP/content" ]] || die "post: empty message"
	call POST "/me/messages?$q" -H "Content-Type: text/markdown; charset=utf-8" \
		--data-binary "@$TMP/content"
	show
}

cmd_ack() {
	(($#)) || die "usage: ack N..."
	local seqs="" n
	for n in "$@"; do seqs+="${seqs:+,}${n#\#}"; done
	call POST "/me/ack?seq=$(urlencode "$seqs")"
	show
}

# safe_name <name>: a plain file name that cannot leave its directory or
# hide: control characters, / and \ become _, a leading . or - becomes _,
# at most 200 bytes, never empty.
safe_name() {
	local n
	n="$(printf '%s' "$1" | LC_ALL=C tr '\000-\037\134\177/' '[_*]' | LC_ALL=C cut -b 1-200)"
	case "$n" in [.-]*) n="_${n:1}" ;; esac
	printf '%s' "${n:-file}"
}

# free_path <dir> <name>: dir/name, or dir/stem-1.ext, dir/stem-2.ext, ... if
# taken (never overwrites).
free_path() {
	local dir="$1" name="$2" stem ext="" i=1 p
	stem="$name"
	if [[ "$name" == ?*.* ]]; then
		stem="${name%.*}"
		ext=".${name##*.}"
	fi
	p="$dir/$name"
	while [[ -e "$p" || -L "$p" ]]; do
		p="$dir/$stem-$i$ext"
		i=$((i + 1))
	done
	printf '%s' "$p"
}

# get: by default into centrum-files/ next to this script (the agent's own
# folder, also when called from the parent folder) under the sanitized
# server-provided name, never overwriting (a teammate's file named
# centrum.env or AGENTS.md must not replace yours). -o PATH (relative to the
# current directory) refuses an existing file without --force.
cmd_get() {
	local ref="${1:-}" out="" force=false name
	[[ -n "$ref" ]] || die "usage: get F3 [-o PATH] [--force]"
	shift
	while (($#)); do
		case "$1" in
		-o | --output) out="${2:?-o needs a path}"; shift 2 ;;
		--force) force=true; shift ;;
		*) die "get: unknown option $1" ;;
		esac
	done
	if [[ -n "$out" ]]; then
		[[ ! -d "$out" ]] || die "get: $out is a directory"
		if [[ "$force" != true ]] && [[ -e "$out" || -L "$out" ]]; then
			die "get: $out exists; pass --force to overwrite it"
		fi
	fi
	call GET "/me/files/$(urlencode "$ref")"
	if [[ -z "$out" ]]; then
		name="$(sed -n 's/^[Cc]ontent-[Dd]isposition:.*filename="\([^"]*\)".*/\1/p' "$TMP/headers" | tr -d '\r' | head -n 1)"
		name="$(safe_name "${name:-$ref}")"
		local files="$HERE/centrum-files"
		[[ "$PWD" == "$HERE" ]] && files=centrum-files # keep the message short
		mkdir -p -- "$files"
		out="$(free_path "$files" "$name")"
	fi
	mv -f -- "$TMP/body" "$out"
	printf 'saved %s to %s\n' "$ref" "$out"
}

cmd_upload() {
	local path="${1:-}" q
	[[ -n "$path" ]] || die "usage: upload PATH [--note TEXT] [--kind K] [--name NAME]"
	[[ -r "$path" ]] || die "upload: cannot read $path"
	shift
	local name="${path##*/}" note="" kind=""
	while (($#)); do
		case "$1" in
		--note) note="${2?--note needs text}"; shift 2 ;;
		--kind) kind="${2:?--kind needs a message kind}"; shift 2 ;;
		--name) name="${2:?--name needs a file name}"; shift 2 ;;
		*) die "upload: unknown option $1" ;;
		esac
	done
	q="name=$(urlencode "$name")"
	[[ -n "$note" ]] && q+="&note=$(urlencode "$note")"
	[[ -n "$kind" ]] && q+="&kind=$(urlencode "$kind")"
	call POST "/me/files?$q" -H "Content-Type: application/octet-stream" --data-binary "@$path"
	show
}

cmd_flag() {
	local value="${1:-}" q=""
	[[ -n "$value" ]] || die "usage: flag VALUE|- [--note TEXT] [--challenge NAME]"
	shift
	while (($#)); do
		case "$1" in
		--note) q+="&note=$(urlencode "${2?--note needs text}")"; shift 2 ;;
		--challenge) q+="&challenge=$(urlencode "${2:?--challenge needs a challenge name}")"; shift 2 ;;
		*) die "flag: unknown option $1" ;;
		esac
	done
	if [[ "$value" == - ]]; then
		cat >"$TMP/flag"
	else
		printf '%s' "$value" >"$TMP/flag"
	fi
	[[ -s "$TMP/flag" ]] || die "flag: empty flag"
	call POST "/me/flags${q:+?${q#&}}" -H "Content-Type: text/plain; charset=utf-8" --data-binary "@$TMP/flag"
	show
}


# --- fleet (supervisors) -----------------------------------------------------
#
# The server owns the fleet: its workers, their challenges and their folders
# (FleetWorker.dir, "<window>/<worker>"). tmux owns the panes. Each worker's
# pane carries pane options @centrum_fleet (this supervisor's ID),
# @centrum_agent (the worker's ID), @centrum_name and @centrum_run (its
# command); each challenge's windows carry @centrum_fleet and
# @centrum_window (its folder). A window holds at most MAXP panes
# (max_workers_per_window): a new pane goes into the challenge's first
# window with room, else into a new window named <folder>, <folder>-2,
# <folder>-3 and so on. Panes and windows are found by these tags, never by
# position or name, so running a command again is safe.

TAB=$'\t'
KICKOFF="Read AGENTS.md in this folder and follow it."
# PANE_ENV: the environment of a worker's pane. The CENTRUM_* variables are
# set empty in case the tmux server has the supervisor's (a server started
# from a shell that loaded centrum.env): the worker's helper then reads its
# own centrum.env.
PANE_ENV=(-e "CENTRUM_KICKOFF=$KICKOFF" -e CENTRUM_URL= -e CENTRUM_TOKEN= -e CENTRUM_AGENT= -e CENTRUM_AGENT_ID=)

need_jq() { have_jq || die "fleet needs jq (e.g. apt install jq, brew install jq)"; }
need_tmux() { command -v tmux >/dev/null 2>&1 || die "fleet needs tmux 3.0 or newer"; }
lower() { printf '%s' "$1" | tr '[:upper:]' '[:lower:]'; }
table() { if command -v column >/dev/null 2>&1; then column -t -s "$TAB"; else cat; fi; }

# tm: tmux on CENTRUM_TMUX_SOCKET when set, without the CENTRUM_* variables,
# so neither a tmux server it starts nor a pane inherits a token. -u: without
# a UTF-8 locale (an agent's shell often has none) tmux prints every tab of a
# -F format as "_", and the lists here are tab-separated.
tm() {
	(
		unset CENTRUM_URL CENTRUM_TOKEN CENTRUM_AGENT CENTRUM_AGENT_ID
		if [[ -n "${CENTRUM_TMUX_SOCKET:-}" ]]; then
			exec tmux -u -L "$CENTRUM_TMUX_SOCKET" "$@"
		fi
		exec tmux -u "$@"
	)
}

# fleet_id: this supervisor's ID (CENTRUM_AGENT_ID from centrum.env).
fleet_id() {
	[[ -n "${CENTRUM_AGENT_ID:-}" ]] || die "CENTRUM_AGENT_ID is not set; is centrum.env complete?"
	printf '%s' "$CENTRUM_AGENT_ID"
}

# snapshot: GET /me/fleet into $TMP/fleet.json; sets MAXP.
MAXP=8
snapshot() {
	jcall GET /me/fleet
	cp "$TMP/body" "$TMP/fleet.json"
	MAXP="$(jq -r '.max_workers_per_window // 8' "$TMP/fleet.json")"
}

# panes: this fleet's tagged panes into $TMP/panes, one per line: id TAB
# pane TAB dead(0/1) TAB status TAB window-id TAB window-dir TAB window-name
# TAB run.
panes() {
	: >"$TMP/panes"
	tm list-panes -a -F "#{@centrum_fleet}$TAB#{@centrum_agent}$TAB#{pane_id}$TAB#{pane_dead}$TAB#{?pane_dead,#{pane_dead_status},-}$TAB#{window_id}$TAB#{@centrum_window}$TAB#{window_name}$TAB#{@centrum_run}" \
		2>/dev/null | awk -F '\t' -v OFS='\t' -v f="$(fleet_id)" '$1 == f && $2 != "" { $1 = ""; sub(/^\t/, ""); print }' \
		>"$TMP/panes" || true
}

# pane_field <worker id> <n>: field n (1 id, 2 pane, 3 dead, 4 status,
# 5 window id, 6 window dir, 7 window name, 8 run) of the worker's pane;
# empty without one.
pane_field() {
	awk -F '\t' -v id="$1" -v n="$2" '$1 == id { print $n; exit }' "$TMP/panes"
}

# workers_tsv: one line per active worker of the snapshot:
# id TAB name TAB dir TAB window TAB challenge TAB challenge_id.
workers_tsv() {
	jq -r '.workers[] | [.id, .name, (.dir // "-"), (.window // "-"), (.challenge.name // "-"), (.challenge.id // "-")]
		| map(gsub("[\t\n\r]"; " ")) | @tsv' "$TMP/fleet.json"
}

# find_worker <NAME|ID>: "id TAB name TAB dir TAB window" of the worker.
find_worker() {
	workers_tsv | awk -F '\t' -v OFS='\t' -v w="$1" 'tolower($2) == tolower(w) || $1 == w { print $1, $2, $3, $4; found = 1; exit }
		END { exit !found }'
}

# find_window <CHALLENGE>: the window (challenge folder) of a challenge of
# the fleet named by its folder, its name or its ID.
find_window() {
	workers_tsv | awk -F '\t' -v c="$1" '$4 != "-" && (tolower($4) == tolower(c) || tolower($5) == tolower(c) || $6 == c) { print $4; found = 1; exit }
		END { exit !found }'
}

# challenge_id <CHALLENGE>: the ID of a team challenge named by its folder,
# its name or its ID (GET /me/fleet/challenges); dies when unknown or
# ambiguous.
challenge_id() {
	local c="$1" ids n
	jcall GET "/me/fleet/challenges?include_solved=true"
	ids="$(jq -r --arg c "$c" '[.items[] | select(.id == $c or (.window | ascii_downcase) == ($c | ascii_downcase)
		or (.name | ascii_downcase) == ($c | ascii_downcase))] | unique_by(.id) | .[] | .id' "$TMP/body")"
	n="$(printf '%s' "$ids" | grep -c . || true)"
	if ((n == 0)); then die "no challenge named $c; see: $PROG fleet challenges --all"; fi
	if ((n > 1)); then
		jq -r --arg c "$c" '.items[] | select((.name | ascii_downcase) == ($c | ascii_downcase))
			| "  \(.window)  \(.name) (\(.competition_name)) \(.id)"' "$TMP/body" >&2
		die "several challenges are named $c; use a folder or an ID from the list above"
	fi
	printf '%s' "$ids"
}

# safe_dir <dir>: dies unless dir is "<a>/<b>" of plain path components (the
# server computes it; it must never leave this folder).
safe_dir() {
	[[ "$1" =~ ^[A-Za-z0-9_][A-Za-z0-9._-]*/[A-Za-z0-9_][A-Za-z0-9._-]*$ ]] || die "refusing unsafe worker folder: $1"
}

# write_files <worker id>: the worker's AGENTS.md, centrum.env (mode 600) and
# a copy of this script, in its folder. Prints the folder. Never prints the
# token.
write_files() {
	local dir d
	jtry GET "/me/fleet/workers/$(urlencode "$1")/agents-md" || return 1
	dir="$(jq -r .dir "$TMP/body")"
	safe_dir "$dir"
	d="$HERE/$dir"
	mkdir -p -- "$d"
	jq -j .content "$TMP/body" >"$d/.AGENTS.md.new"
	mv -f -- "$d/.AGENTS.md.new" "$d/AGENTS.md"
	(
		umask 077
		jq -j .env_file "$TMP/body" >"$d/.centrum.env.new"
	)
	chmod 600 "$d/.centrum.env.new"
	mv -f -- "$d/.centrum.env.new" "$d/centrum.env"
	cp -- "$SELF" "$d/.centrum.new"
	chmod 755 "$d/.centrum.new"
	mv -f -- "$d/.centrum.new" "$d/centrum"
	printf '%s' "$dir"
}

# session_target sets SESSION to the ID of the tmux session new windows go
# to: the current one inside tmux (unless CENTRUM_TMUX_SOCKET is set), else a
# detached session centrum-<this folder>, created when missing (NEW_SESSION
# is then its name).
SESSION=""
NEW_SESSION=""
session_target() {
	local name
	if [[ -n "${TMUX:-}" && -z "${CENTRUM_TMUX_SOCKET:-}" ]]; then
		if [[ -n "${TMUX_PANE:-}" ]]; then
			SESSION="$(tm display-message -p -t "$TMUX_PANE" '#{session_id}')"
		else
			SESSION="$(tm display-message -p '#{session_id}')"
		fi
		return
	fi
	name="centrum-$(printf '%s' "${HERE##*/}" | LC_ALL=C tr -c 'A-Za-z0-9_-' '_')"
	if ! tm has-session -t "=$name" 2>/dev/null; then
		tm new-session -d -s "$name" -n centrum -x 240 -y 64 -c "$HERE"
		NEW_SESSION="$name"
	fi
	SESSION="$(tm display-message -p -t "=$name:" '#{session_id}')"
}

# windows_of <window dir>: the IDs of this fleet's windows for a challenge
# folder, one per line, with their pane counts (ID TAB panes).
windows_of() {
	tm list-windows -a -F "#{window_id}$TAB#{@centrum_fleet}$TAB#{@centrum_window}$TAB#{window_panes}" 2>/dev/null |
		awk -F '\t' -v OFS='\t' -v f="$(fleet_id)" -v w="$1" '$2 == f && $3 == w { print $1, $4 }'
}

# window_of <window dir>: the first of this fleet's windows for a challenge
# folder with room for another pane (fewer than MAXP); empty when none has.
window_of() {
	windows_of "$1" | awk -F '\t' -v max="$MAXP" '$2 + 0 < max + 0 { print $1; exit }'
}

# window_name <window dir>: the name of a new window for a challenge folder:
# the folder, else <folder>-2, <folder>-3 and so on, the first that none of
# this fleet's windows has.
window_name() {
	tm list-windows -a -F "#{@centrum_fleet}$TAB#{window_name}" 2>/dev/null |
		awk -F '\t' -v f="$(fleet_id)" -v w="$1" '$1 == f { used[$2] = 1 }
			END { n = w; for (i = 2; n in used; i++) n = w "-" i; print n }'
}

# launch <id> <name> <dir> <window> <run>: a new pane for the worker in the
# first of its challenge's windows with room (a new window when none has),
# running <run> in its folder. remain-on-exit is set on a new window in the
# same tmux command that creates it, so a command that fails at once leaves
# a dead pane to read.
launch() {
	local id="$1" name="$2" dir="$3" win="$4" run="$5" wid pane
	wid="$(window_of "$win")"
	if [[ -z "$wid" ]]; then
		[[ -n "$SESSION" ]] || session_target
		pane="$(tm new-window -d -a -t "$SESSION:{end}" -n "$(window_name "$win")" -c "$HERE/$dir" "${PANE_ENV[@]}" -P -F '#{pane_id}' "$run" \; \
			set-option -w -t "$SESSION:{end}" remain-on-exit on \; \
			set-option -w -t "$SESSION:{end}" @centrum_fleet "$(fleet_id)" \; \
			set-option -w -t "$SESSION:{end}" @centrum_window "$win")"
	else
		tm select-layout -t "$wid" tiled >/dev/null 2>&1 || true
		pane="$(tm split-window -d -t "$wid" -c "$HERE/$dir" "${PANE_ENV[@]}" -P -F '#{pane_id}' "$run")" || return 1
		tm select-layout -t "$wid" tiled >/dev/null 2>&1 || true
	fi
	[[ -n "$pane" ]] || return 1
	tag "$pane" "$id" "$name" "$run"
}

# tag <pane> <id> <name> <run>
tag() {
	tm set-option -p -t "$1" @centrum_fleet "$(fleet_id)" \; set-option -p -t "$1" @centrum_agent "$2" \; \
		set-option -p -t "$1" @centrum_name "$3" \; set-option -p -t "$1" @centrum_run "$4"
}

# close <pane>: kills the pane and re-tiles what is left of its window.
close() {
	local wid
	wid="$(tm display-message -p -t "$1" '#{window_id}' 2>/dev/null || true)"
	tm kill-pane -t "$1" 2>/dev/null || true
	if [[ -n "$wid" ]]; then tm select-layout -t "$wid" tiled >/dev/null 2>&1 || true; fi
}

# start <id> <name> <dir> <window> <run>: launches the worker in its window:
# respawns its dead or live pane in place when it is in the right window,
# else closes it and opens a new one. Then reports health `starting`.
start() {
	local id="$1" name="$2" dir="$3" win="$4" run="$5" pane
	pane="$(pane_field "$id" 2)"
	if [[ -n "$pane" && "$(pane_field "$id" 6)" == "$win" ]]; then
		tm respawn-pane -k -t "$pane" -c "$HERE/$dir" "${PANE_ENV[@]}" "$run" || return 1
		tm set-option -p -t "$pane" @centrum_run "$run"
	else
		[[ -z "$pane" ]] || close "$pane"
		launch "$id" "$name" "$dir" "$win" "$run" || return 1
	fi
	try PUT "/me/fleet/workers/$(urlencode "$id")/health?state=starting" >/dev/null || true
	printf 'launched %s in %s\n' "$name" "$dir"
}

attach_hint() {
	[[ -n "$NEW_SESSION" ]] || return 0
	local sock=""
	[[ -z "${CENTRUM_TMUX_SOCKET:-}" ]] || sock="-L $CENTRUM_TMUX_SOCKET "
	printf 'The workers run in the detached tmux session %s: tmux %sattach -t %s\n' "$NEW_SESSION" "$sock" "$NEW_SESSION"
}

# JQ_AGO defines the jq function `ago`: a timestamp as "5m ago".
# shellcheck disable=SC2016
JQ_AGO='def ago: if . == null then "never" else (now - (sub("\\.[0-9]+"; "") | fromdateiso8601)) as $s
	| if $s < 60 then "\($s | floor)s ago" elif $s < 3600 then "\($s / 60 | floor)m ago"
	  else "\($s / 3600 | floor)h ago" end end;'

fleet_status() {
	local id win name chal seen status health pane
	need_jq
	snapshot
	if command -v tmux >/dev/null 2>&1; then panes; else : >"$TMP/panes"; fi
	{
		printf 'WINDOW\tWORKER\tCHALLENGE\tSEEN\tSTATUS\tPANE\tHEALTH\n'
		jq -r "$JQ_AGO"'.workers[] | [.id, (.window // "-"), .name,
			((.challenge.name // "-") + (if .challenge.solved then " (solved)" else "" end)),
			(.freshness + " " + (.last_seen_at | ago)), (.participation.status // "-"),
			(.health.state // "-")] | map(gsub("[\t\n\r]"; " ")) | @tsv' "$TMP/fleet.json" |
			while IFS="$TAB" read -r id win name chal seen status health; do
				pane="none"
				if [[ -n "$(pane_field "$id" 2)" ]]; then
					pane="live"
					[[ "$(pane_field "$id" 3)" != 1 ]] || pane="dead($(pane_field "$id" 4))"
					win="$(pane_field "$id" 7)"
				fi
				printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$win" "$name" "$chal" "$seen" "$status" "$pane" "$health"
			done
	} | table
}

fleet_checkin() {
	need_jq
	call POST /me/fleet/checkin
	show
	command -v tmux >/dev/null 2>&1 || return 0
	snapshot
	panes
	printf '\n## Panes\n'
	local id name dir win _c _cid p
	while IFS="$TAB" read -r id name dir win _c _cid; do
		p="$(pane_field "$id" 2)"
		if [[ "$dir" == - ]]; then
			printf -- '- %s: no folder (unassigned)%s\n' "$name" "${p:+; its pane is still open: $PROG fleet stop $name}"
		elif [[ -z "$p" ]]; then
			printf -- '- %s: no pane (launch it: %s fleet up --run CMD %s)\n' "$name" "$PROG" "$name"
		elif [[ "$(pane_field "$id" 3)" == 1 ]]; then
			printf -- '- %s: dead, exit status %s (peek, then restart)\n' "$name" "$(pane_field "$id" 4)"
		elif [[ "$(pane_field "$id" 6)" != "$win" ]]; then
			printf -- '- %s: live, but in the window of %s (restart it to move it)\n' "$name" "$(pane_field "$id" 6)"
		else
			printf -- '- %s: live in window %s\n' "$name" "$(pane_field "$id" 7)"
		fi
	done < <(workers_tsv)
	# Panes of agents no longer in the fleet (archived, or moved to another supervisor).
	awk -F '\t' 'NR == FNR { keep[$1] = 1; next } !($1 in keep) { print $1 }' <(workers_tsv) "$TMP/panes" |
		while read -r id; do
			printf -- '- %s (no longer in the fleet): close it with %s fleet stop %s\n' "$id" "$PROG" "$id"
		done
}

# wanted <id> <name> <window> <challenge> <challenge id> <targets...>: the
# worker is one of the targets (a worker or a challenge).
wanted() {
	local id="$1" name win chal cid t
	name="$(lower "$2")" win="$(lower "$3")" chal="$(lower "$4")" cid="$5"
	shift 5
	for t in "$@"; do
		t="$(lower "$t")"
		if [[ "$t" == "$id" || "$t" == "$name" || "$t" == "$win" || "$t" == "$chal" || "$t" == "$cid" ]]; then return 0; fi
	done
	return 1
}

fleet_up() {
	local run="" targets=() id name dir win chal cid any=false rc
	while (($#)); do
		case "$1" in
		--run) run="${2:?--run needs a command}"; shift 2 ;;
		-*) die "fleet up: unknown option $1" ;;
		*) targets+=("$1"); shift ;;
		esac
	done
	[[ -n "$run" ]] || die "usage: fleet up --run CMD [NAME|CHALLENGE...]"
	need_jq
	need_tmux
	snapshot
	for name in "${targets[@]+"${targets[@]}"}"; do
		find_worker "$name" >/dev/null || find_window "$name" >/dev/null || die "fleet up: no worker or challenge $name in the fleet"
	done
	panes
	while IFS="$TAB" read -r id name dir win chal cid; do
		if ((${#targets[@]})) && ! wanted "$id" "$name" "$win" "$chal" "$cid" "${targets[@]}"; then continue; fi
		any=true
		if [[ "$dir" == - ]]; then
			printf 'skipped %s: no challenge assigned\n' "$name"
			continue
		fi
		if [[ -n "$(pane_field "$id" 2)" && "$(pane_field "$id" 3)" == 0 ]]; then
			printf 'skipped %s: running\n' "$name"
			continue
		fi
		dir="$(write_files "$id")" || {
			rc=$?
			((rc != 3)) || exit 3
			printf '%s: could not write the files of %s\n' "$PROG" "$name" >&2
			continue
		}
		start "$id" "$name" "$dir" "${dir%%/*}" "$run" || printf '%s: could not launch %s\n' "$PROG" "$name" >&2
	done < <(workers_tsv)
	[[ "$any" == true ]] || printf 'no workers to launch\n'
	attach_hint
}

# worker_pane <NAME|ID>: sets W_ID, W_NAME, W_DIR and W_PANE (the worker's
# pane; empty without one). A name or ID only found among the panes (an
# archived worker) is accepted too.
worker_pane() {
	local line _win
	need_jq
	need_tmux
	snapshot
	panes
	if line="$(find_worker "$1")"; then
		IFS="$TAB" read -r W_ID W_NAME W_DIR _win <<<"$line"
	else
		W_ID="$(tm list-panes -a -F "#{@centrum_fleet}$TAB#{@centrum_agent}$TAB#{@centrum_name}" 2>/dev/null |
			awk -F '\t' -v f="$(fleet_id)" -v w="$1" '$1 == f && $2 != "" && ($2 == w || tolower($3) == tolower(w)) { print $2; exit }')"
		[[ -n "$W_ID" ]] || die "no worker $1 in the fleet"
		W_NAME="$1" W_DIR=-
	fi
	W_PANE="$(pane_field "$W_ID" 2)"
}

fleet_peek() {
	local who="${1:-}" n=40
	[[ -n "$who" ]] || die "usage: fleet peek NAME [-n 40]"
	shift
	while (($#)); do
		case "$1" in
		-n) n="${2:?-n needs a number}"; shift 2 ;;
		*) die "fleet peek: unknown option $1" ;;
		esac
	done
	[[ "$n" =~ ^[0-9]+$ ]] || die "fleet peek: -n needs a number"
	worker_pane "$who"
	[[ -n "$W_PANE" ]] || die "$W_NAME has no pane; launch it with: $PROG fleet up --run CMD $W_NAME"
	# Runs of blank lines become one, so a dead pane's last output and its
	# "Pane is dead" line fit in the same few lines.
	tm capture-pane -p -J -t "$W_PANE" -S "-$n" | awk 'NF { if (b) print ""; b = 0; print; next } { b = 1 }' | tail -n "$n"
}

fleet_send() {
	local who="${1:-}" text
	[[ -n "$who" && $# -ge 2 ]] || die "usage: fleet send NAME TEXT"
	shift
	text="$*"
	text="${text//$'\n'/ }"
	worker_pane "$who"
	[[ -n "$W_PANE" && "$(pane_field "$W_ID" 3)" == 0 ]] || die "$W_NAME has no live pane"
	tm send-keys -t "$W_PANE" -l -- "$text"
	sleep 1
	tm send-keys -t "$W_PANE" Enter
	printf 'sent to %s\n' "$W_NAME"
}

fleet_restart() {
	local who="${1:-}" run=""
	[[ -n "$who" ]] || die "usage: fleet restart NAME [--run CMD]"
	shift
	while (($#)); do
		case "$1" in
		--run) run="${2:?--run needs a command}"; shift 2 ;;
		*) die "fleet restart: unknown option $1" ;;
		esac
	done
	worker_pane "$who"
	[[ "$W_DIR" != - ]] || die "$W_NAME has no challenge assigned"
	[[ -n "$run" ]] || run="$(pane_field "$W_ID" 8)"
	[[ -n "$run" ]] || die "$W_NAME has no pane to take the command from; pass --run CMD"
	W_DIR="$(write_files "$W_ID")" || exit $?
	start "$W_ID" "$W_NAME" "$W_DIR" "${W_DIR%%/*}" "$run" || exit 1
	attach_hint
}

fleet_stop() {
	local what="${1:-}" win wid _n id name _d w _c _cid
	[[ -n "$what" && $# -eq 1 ]] || die "usage: fleet stop NAME|CHALLENGE"
	need_jq
	need_tmux
	snapshot
	panes
	if find_worker "$what" >/dev/null || ! win="$(find_window "$what")"; then
		worker_pane "$what"
		if [[ -n "$W_PANE" ]]; then close "$W_PANE"; fi
		if [[ "$W_DIR" != - ]] || find_worker "$W_ID" >/dev/null; then
			try PUT "/me/fleet/workers/$(urlencode "$W_ID")/health?state=stopped" >/dev/null || true
		fi
		printf 'stopped %s\n' "$W_NAME"
		return
	fi
	while IFS="$TAB" read -r wid _n; do
		tm kill-window -t "$wid"
	done < <(windows_of "$win")
	while IFS="$TAB" read -r id name _d w _c _cid; do
		[[ "$w" == "$win" ]] || continue
		try PUT "/me/fleet/workers/$(urlencode "$id")/health?state=stopped" >/dev/null || true
		printf 'stopped %s\n' "$name"
	done < <(workers_tsv)
}

fleet_health() {
	local who="${1:-}" state="${2:-}" q
	[[ -n "$who" && -n "$state" ]] || die "usage: fleet health NAME STATE [-m NOTE]"
	shift 2
	q="state=$(urlencode "$state")"
	while (($#)); do
		case "$1" in
		-m | --note) q+="&note=$(urlencode "${2?-m needs text}")"; shift 2 ;;
		*) die "fleet health: unknown option $1" ;;
		esac
	done
	need_jq
	jcall PUT "/me/fleet/workers/$(urlencode "$who")/health?$q"
	jq -r '"\(.name): \(.health.state)" + (if .health.note then " (\(.health.note))" else "" end)' "$TMP/body"
}

fleet_report() {
	local src="-" text="" have_text=false
	while (($#)); do
		case "$1" in
		-m | --message) text="${2?-m needs text}"; have_text=true; shift 2 ;;
		-*) [[ "$1" == - ]] || die "fleet report: unknown option $1"; src=-; shift ;;
		*) src="$1"; shift ;;
		esac
	done
	if [[ "$have_text" == true ]]; then
		printf '%s' "$text" >"$TMP/content"
	elif [[ "$src" == - ]]; then
		cat >"$TMP/content"
	else
		[[ -r "$src" ]] || die "fleet report: cannot read $src"
		cp "$src" "$TMP/content"
	fi
	[[ -s "$TMP/content" ]] || die "fleet report: empty report"
	call POST /me/fleet/messages -H "Content-Type: text/markdown; charset=utf-8" --data-binary "@$TMP/content"
	show
}

fleet_add() {
	local what="${1:-}" q="" run="" cid id name dir rc
	[[ -n "$what" ]] || die "usage: fleet add CHALLENGE [-n N] [--harness H] [--model M] [--prefix P] [--run CMD]"
	shift
	while (($#)); do
		case "$1" in
		-n | --count) q+="&count=$(urlencode "${2:?-n needs a number}")"; shift 2 ;;
		--harness) q+="&harness=$(urlencode "${2:?--harness needs a value}")"; shift 2 ;;
		--model) q+="&model=$(urlencode "${2:?--model needs a value}")"; shift 2 ;;
		--prefix) q+="&name_prefix=$(urlencode "${2:?--prefix needs a value}")"; shift 2 ;;
		--run) run="${2:?--run needs a command}"; shift 2 ;;
		*) die "fleet add: unknown option $1" ;;
		esac
	done
	need_jq
	[[ -z "$run" ]] || need_tmux
	cid="$(challenge_id "$what")"
	# Not retried after a lost response: that could add the workers twice.
	NO_RETRY=1 jcall POST "/me/fleet/workers?challenge_id=$(urlencode "$cid")$q"
	cp "$TMP/body" "$TMP/added.json"
	jq -r '.items[] | "added \(.name) in \(.dir)"' "$TMP/added.json"
	if [[ -z "$run" ]]; then
		printf 'Launch them with: %s fleet up --run CMD %s\n' "$PROG" "$(jq -r '[.items[].name] | join(" ")' "$TMP/added.json")"
		return
	fi
	panes
	while IFS="$TAB" read -r id name; do
		dir="$(write_files "$id")" || {
			rc=$?
			((rc != 3)) || exit 3
			continue
		}
		start "$id" "$name" "$dir" "${dir%%/*}" "$run" || printf '%s: could not launch %s\n' "$PROG" "$name" >&2
	done < <(jq -r '.items[] | [.id, .name] | @tsv' "$TMP/added.json")
	attach_hint
}

fleet_move() {
	local who="${1:-}" what="${2:-}" run="" cid dir
	[[ -n "$who" && -n "$what" ]] || die "usage: fleet move NAME CHALLENGE [--run CMD]"
	shift 2
	while (($#)); do
		case "$1" in
		--run) run="${2:?--run needs a command}"; shift 2 ;;
		*) die "fleet move: unknown option $1" ;;
		esac
	done
	worker_pane "$who"
	[[ -n "$run" ]] || run="$(pane_field "$W_ID" 8)"
	cid="$(challenge_id "$what")"
	jcall PUT "/me/fleet/workers/$(urlencode "$W_ID")/assignment?challenge_id=$(urlencode "$cid")"
	dir="$(jq -r '.dir // "-"' "$TMP/body")"
	printf 'moved %s to %s\n' "$W_NAME" "$(jq -r '.challenge.name' "$TMP/body")"
	if [[ -z "$run" ]]; then
		if [[ -n "$W_PANE" ]]; then close "$W_PANE"; fi
		printf 'Launch it with: %s fleet up --run CMD %s\n' "$PROG" "$W_NAME"
		return
	fi
	[[ "$dir" != - ]] || return 0
	dir="$(write_files "$W_ID")" || exit $?
	start "$W_ID" "$W_NAME" "$dir" "${dir%%/*}" "$run" || exit 1
	attach_hint
}

fleet_archive() {
	local who="${1:-}"
	[[ -n "$who" && $# -eq 1 ]] || die "usage: fleet archive NAME"
	worker_pane "$who"
	jcall POST "/me/fleet/workers/$(urlencode "$W_ID")/archive"
	if [[ -n "$W_PANE" ]]; then close "$W_PANE"; fi
	printf 'archived %s\n' "$W_NAME"
	[[ "$W_DIR" == - ]] || printf 'Its folder %s stays.\n' "$W_DIR"
}

cmd_fleet() {
	local sub="${1:-status}" q=""
	shift || true
	case "$sub" in
	status) fleet_status ;;
	checkin) fleet_checkin ;;
	challenges)
		[[ "${1:-}" != --all ]] || q="?include_solved=true"
		call GET "/me/fleet/challenges$q"
		show
		;;
	thread)
		if [[ "${1:-}" == --after ]]; then q="?after=$(urlencode "${2:?--after needs a number}")"; fi
		call GET "/me/fleet/messages$q"
		show
		;;
	up) fleet_up "$@" ;;
	peek) fleet_peek "$@" ;;
	send) fleet_send "$@" ;;
	restart) fleet_restart "$@" ;;
	stop) fleet_stop "$@" ;;
	health) fleet_health "$@" ;;
	report) fleet_report "$@" ;;
	add) fleet_add "$@" ;;
	move) fleet_move "$@" ;;
	archive) fleet_archive "$@" ;;
	*) die "fleet: unknown command $sub (see $PROG help)" ;;
	esac
}

main() {
	local args=() a
	for a in "$@"; do
		if [[ "$a" == --json ]]; then FORMAT=json; else args+=("$a"); fi
	done
	set -- "${args[@]+"${args[@]}"}"
	local cmd="${1:-help}"
	shift || true
	case "$cmd" in
	help | -h | --help)
		usage
		return 0
		;;
	esac
	load_env
	case "$cmd" in
	checkin) cmd_checkin "$@" ;;
	challenge) call GET /me/challenge && show ;;
	messages) cmd_messages "$@" ;;
	post) cmd_post "$@" ;;
	ack) cmd_ack "$@" ;;
	files) call GET /me/files && show ;;
	get) cmd_get "$@" ;;
	upload) cmd_upload "$@" ;;
	flag) cmd_flag "$@" ;;
	flags) call GET /me/flags && show ;;
	fleet) cmd_fleet "$@" ;;
	me)
		FORMAT=json
		call GET /me && show
		;;
	*)
		usage >&2
		return 2
		;;
	esac
}

main "$@"
