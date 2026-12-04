# Shared helpers for the practice CTF scripts. Source it; do not run it.
# shellcheck shell=bash

PRACTICE_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
PRACTICE_PROJECT=centrum-practice
PRACTICE_ENV_FILE=${PRACTICE_ENV_FILE:-$PRACTICE_DIR/.env.local}
CTFD_URL=${CENTRUM_PRACTICE_CTFD_URL:-http://127.0.0.1:18100}

CTFD_ADMIN_NAME=admin
CTFD_ADMIN_EMAIL=admin@practice.centrum.test
CTFD_ADMIN_PASS=practice-admin-pass
PLAYER_NAME=practice-player
PLAYER_EMAIL=player@practice.centrum.test
PLAYER_PASS=practice-player-pass
TEAM_NAME=practice-team
TEAM_EMAIL=team@practice.centrum.test
TEAM_PASS=practice-team-pass

# Challenge table: slug|name|category|points|initial state|connection info|attachment (relative to challenges/)
# The order is the CTFd creation order, so a fresh instance always gets IDs 1-8 in this order.
CHALLENGES=(
  "admin-notes|Admin Notes|web|100|visible|http://127.0.0.1:31001|"
  "path-finder|Path Finder|web|150|visible|http://127.0.0.1:31002|"
  "lucky-number|Lucky Number|misc|200|visible|nc 127.0.0.1 31003|lucky-number/lucky_number.py"
  "repeating-key|Repeating Key|crypto|150|visible||repeating-key/dist/message.enc"
  "check-me|Check Me|rev|200|visible||check-me/dist/checkme"
  "vault-part-1|Vault Part 1|web|150|visible|http://127.0.0.1:31006|"
  "vault-part-2|Vault Part 2|web|300|visible|http://127.0.0.1:31006|"
  "late-drop|Late Drop|misc|100|hidden||late-drop/dist/late-drop.txt"
)

# flag_file <slug>: the file that holds the challenge's flag.
flag_file() {
  case "$1" in
    vault-part-1) echo "$PRACTICE_DIR/challenges/vault/flag1.txt" ;;
    vault-part-2) echo "$PRACTICE_DIR/challenges/vault/flag2.txt" ;;
    *) echo "$PRACTICE_DIR/challenges/$1/flag.txt" ;;
  esac
}

log() { echo "${LOG_PREFIX:-practice}: $*" >&2; }
die() { log "$*"; exit 1; }

require() {
  local tool
  for tool in "$@"; do command -v "$tool" >/dev/null || die "$tool is required"; done
}

dc() { docker compose -p "$PRACTICE_PROJECT" -f "$PRACTICE_DIR/compose.yaml" "$@"; }

# env_get <KEY>: value of an `export KEY='value'` line in .env.local (empty if missing).
env_get() {
  [ -f "$PRACTICE_ENV_FILE" ] || return 0
  sed -n "s/^export $1='\(.*\)'\$/\1/p" "$PRACTICE_ENV_FILE" | tail -n1
}

# env_set <KEY> <value>: adds or replaces an export line in .env.local (mode 600).
env_set() {
  local key=$1 value=$2 tmp
  tmp=$(mktemp "$PRACTICE_ENV_FILE.XXXXXX")
  if [ -f "$PRACTICE_ENV_FILE" ]; then grep -v "^export $key=" "$PRACTICE_ENV_FILE" >"$tmp" || true; fi
  printf "export %s='%s'\n" "$key" "$value" >>"$tmp"
  chmod 600 "$tmp"
  mv "$tmp" "$PRACTICE_ENV_FILE"
}

# ctfd <token> <method> <path> [json-body]: CTFd API call; prints the JSON response, dies unless success.
ctfd() {
  local token=$1 method=$2 path=$3 body=${4:-} out
  local args=(-sS -m 30 -X "$method" -H "Authorization: Token $token" -H "Content-Type: application/json")
  [ -n "$body" ] && args+=(--data "$body")
  out=$(curl "${args[@]}" "$CTFD_URL$path") || die "$method $path: request failed"
  if [ "$(jq -r '.success // false' <<<"$out" 2>/dev/null)" != "true" ]; then
    die "$method $path failed: $out"
  fi
  printf '%s\n' "$out"
}

# token_valid <token>: true when CTFd accepts the token.
token_valid() {
  [ -n "$1" ] && [ "$(curl -s -m 10 -o /dev/null -w '%{http_code}' -H "Authorization: Token $1" \
    -H "Content-Type: application/json" "$CTFD_URL/api/v1/users/me")" = "200" ]
}

# challenge_id <admin-token> <name>: CTFd ID of the challenge with that exact name (empty if none).
challenge_id() {
  ctfd "$1" GET "/api/v1/challenges?view=admin" | jq -r --arg n "$2" '[.data[] | select(.name == $n) | .id][0] // empty'
}
