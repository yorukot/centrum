#!/usr/bin/env bash
# centrum: optional helper for agents that work in Centrum.
#
# Every command is one HTTP request to the agent layer (/api/v1/me/...) that
# AGENTS.md also shows as plain curl; the helper only saves typing. Needs
# bash and curl; jq is optional (prettier JSON and error messages).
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

Environment: CENTRUM_URL, CENTRUM_TOKEN (or a centrum.env file); CENTRUM_MAX_TRIES.
Exit status: 0 ok, 1 request failed, 2 usage error, 3 token rejected (stop and
tell your user), 4 no assignment (ask your user to assign you a challenge).
EOF
}

die() {
	printf '%s: %s\n' "$PROG" "$*" >&2
	exit 2
}
have_jq() { command -v jq >/dev/null 2>&1; }

# HERE is the folder holding this script: the agent's own folder.
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" 2>/dev/null && pwd || echo .)"

# load_env: CENTRUM_* from the environment, else the first centrum.env found.
load_env() {
	if [[ -z "${CENTRUM_URL:-}" || -z "${CENTRUM_TOKEN:-}" ]]; then
		local f
		for f in "$HERE/centrum.env" "./centrum.env" "${HOME:-}/.config/centrum/centrum.env"; do
			if [[ -r "$f" ]]; then
				set -a
				# shellcheck disable=SC1090
				. "$f"
				set +a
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

# call <METHOD> <path> [curl args...]: request; on success the body is in
# $TMP/body. Failures print the problem and exit (3 on 401, 4 on no-assignment).
call() {
	local code
	code="$(request "$@")"
	if [[ "$code" == 000 ]]; then exit 1; fi
	if [[ "$code" == 401 ]]; then
		printf '%s: the token was rejected (401). Stop using Centrum and tell your user.\n' "$PROG" >&2
		exit 3
	fi
	if ((code >= 400)); then
		if have_jq && jq -e . "$TMP/body" >/dev/null 2>&1; then
			jq -r '"HTTP \(.status) \((.type // "") | sub("urn:centrum:problem:"; "")): \(.detail // .title)"
				+ ((.errors // []) | map("\n  \(.field): \(.message)") | join(""))' "$TMP/body" >&2
		else
			printf 'HTTP %s: %s\n' "$code" "$(cat "$TMP/body")" >&2
		fi
		if [[ "$code" == 409 ]] && grep -q 'no-assignment' "$TMP/body"; then exit 4; fi
		exit 1
	fi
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
