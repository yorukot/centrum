#!/usr/bin/env bash
# Local CTFd for Centrum development and end-to-end tests.
#
#   scripts/dev-ctfd.sh            # start (if needed) + set up + seed, then print the connection details
#   scripts/dev-ctfd.sh start      # same as above
#   scripts/dev-ctfd.sh env        # print the saved connection details (export lines)
#   scripts/dev-ctfd.sh stop       # remove the container
#
# The seed is idempotent: an instance that is already set up is not seeded again;
# the saved details are printed instead. `stop` then `start` gives a fresh instance.
#
# What gets created (teams mode, challenge visibility private):
#   admin     admin / centrum-admin-pass  (admin API token in CENTRUM_CTFD_ADMIN_TOKEN)
#   player    player1 / centrum-player-pass, member + captain of team "centrum-team"
#             (participant API token in CENTRUM_CTFD_TOKEN)
#   challenges (standard, static value):
#     web-warmup        web      100  visible, tag "easy", file readme.txt, connection info
#     heap-of-trouble   pwn      450  visible, tags "heap" "glibc", file chall.bin, connection info
#     rev-me            reverse  300  visible
#     secret-crypto     crypto   200  hidden   (released later by the e2e test)
#     locked-misc       misc     150  visible but requires web-warmup (anonymized "???" until solved)
#   flags: flag{<challenge-name>} for every challenge.
#
# Use with the Go e2e test:
#   eval "$(scripts/dev-ctfd.sh env)"
#   cd backend && CENTRUM_CTFD_E2E_URL=$CENTRUM_CTFD_URL go test -count=1 -run E2E -v ./internal/competition/provider/ctfd/
#
# Requires docker, curl and jq.
set -euo pipefail

NAME=${CENTRUM_CTFD_CONTAINER:-centrum-ctfd}
PORT=${CENTRUM_CTFD_PORT:-18000}
IMAGE=${CENTRUM_CTFD_IMAGE:-ctfd/ctfd:3.8.9}
URL=${CENTRUM_CTFD_URL:-http://localhost:$PORT}
STATE=${CENTRUM_CTFD_STATE:-${TMPDIR:-/tmp}/centrum-ctfd-$PORT.env}

ADMIN_NAME=admin
ADMIN_PASS=centrum-admin-pass
PLAYER_NAME=player1
PLAYER_PASS=centrum-player-pass
TEAM_NAME=centrum-team
TEAM_PASS=centrum-team-pass

for tool in docker curl jq; do
  command -v "$tool" >/dev/null || { echo "dev-ctfd: $tool is required" >&2; exit 1; }
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

log() { echo "dev-ctfd: $*" >&2; }

# nonce <html-file>: the CSRF nonce of a CTFd page.
nonce() { sed -n 's/.*csrfNonce'"'"': "\([0-9a-f]*\)".*/\1/p' "$1" | head -n1; }

start_container() {
  if [ "$(docker inspect -f '{{.State.Running}}' "$NAME" 2>/dev/null || true)" != "true" ]; then
    docker rm -f "$NAME" >/dev/null 2>&1 || true
    log "starting $IMAGE as $NAME on port $PORT"
    docker run -d --name "$NAME" -p "$PORT:8000" "$IMAGE" >/dev/null
  fi
  for _ in $(seq 1 90); do
    code=$(curl -s -o /dev/null -w '%{http_code}' "$URL/setup" || true)
    case "$code" in 200|302) return 0 ;; esac
    sleep 1
  done
  log "CTFd did not become ready at $URL"; exit 1
}

is_setup() {
  # /setup answers 302 (redirect to /) once the instance is set up.
  [ "$(curl -s -o /dev/null -w '%{http_code}' "$URL/setup")" = "302" ]
}

# api <token> <method> <path> [json-body]: admin/participant API call; prints the JSON response.
api() {
  local token=$1 method=$2 path=$3 body=${4:-}
  local args=(-sS -X "$method" -H "Authorization: Token $token" -H "Content-Type: application/json")
  [ -n "$body" ] && args+=(--data "$body")
  local out
  out=$(curl "${args[@]}" "$URL$path")
  if [ "$(jq -r '.success // false' <<<"$out" 2>/dev/null)" != "true" ]; then
    log "$method $path failed: $out"; exit 1
  fi
  echo "$out"
}

# login <name> <password> <jar>: logs in through the HTML form.
login() {
  local name=$1 pass=$2 jar=$3
  curl -sS -c "$jar" -b "$jar" "$URL/login" -o "$work/login.html"
  local n; n=$(nonce "$work/login.html")
  local code
  code=$(curl -sS -o /dev/null -w '%{http_code}' -c "$jar" -b "$jar" "$URL/login" \
    --data-urlencode "name=$name" --data-urlencode "password=$pass" --data-urlencode "nonce=$n" --data-urlencode "_submit=Submit")
  [ "$code" = "302" ] || { log "login as $name failed (HTTP $code)"; exit 1; }
}

# session_token <jar> <description>: creates an API token for the logged-in session user.
session_token() {
  local jar=$1 desc=$2
  curl -sS -c "$jar" -b "$jar" "$URL/settings" -o "$work/page.html"
  local n; n=$(nonce "$work/page.html")
  curl -sS -c "$jar" -b "$jar" -X POST "$URL/api/v1/tokens" \
    -H "Content-Type: application/json" -H "CSRF-Token: $n" \
    --data "{\"description\": \"$desc\", \"expiration\": null}" | jq -er '.data.value'
}

setup_instance() {
  local jar="$work/admin.jar"
  curl -sS -c "$jar" "$URL/setup" -o "$work/setup.html"
  local n; n=$(nonce "$work/setup.html")
  local code
  code=$(curl -sS -o /dev/null -w '%{http_code}' -c "$jar" -b "$jar" "$URL/setup" \
    --data-urlencode "ctf_name=Centrum Dev CTF" \
    --data-urlencode "ctf_description=Local CTFd for Centrum development" \
    --data-urlencode "user_mode=teams" \
    --data-urlencode "challenge_visibility=private" \
    --data-urlencode "account_visibility=public" \
    --data-urlencode "score_visibility=public" \
    --data-urlencode "registration_visibility=public" \
    --data-urlencode "verify_emails=false" \
    --data-urlencode "social_shares=false" \
    --data-urlencode "team_size=" \
    --data-urlencode "ctf_theme=core" \
    --data-urlencode "theme_color=" \
    --data-urlencode "start=" \
    --data-urlencode "end=" \
    --data-urlencode "name=$ADMIN_NAME" \
    --data-urlencode "email=admin@centrum.test" \
    --data-urlencode "password=$ADMIN_PASS" \
    --data-urlencode "nonce=$n" \
    --data-urlencode "_submit=Finish")
  [ "$code" = "302" ] || { log "setup failed (HTTP $code)"; exit 1; }
  ADMIN_TOKEN=$(session_token "$jar" "centrum-seed") || { log "could not create the admin token"; exit 1; }
}

# challenge <name> <category> <value> <state> <description> <connection_info>: prints the new ID.
challenge() {
  local body
  body=$(jq -n --arg name "$1" --arg cat "$2" --argjson value "$3" --arg state "$4" \
    --arg desc "$5" --arg conn "$6" \
    '{name: $name, category: $cat, value: $value, state: $state, type: "standard",
      description: $desc, connection_info: $conn}')
  local id
  id=$(api "$ADMIN_TOKEN" POST /api/v1/challenges "$body" | jq -r '.data.id')
  api "$ADMIN_TOKEN" POST /api/v1/flags "{\"challenge\": $id, \"content\": \"flag{$1}\", \"type\": \"static\"}" >/dev/null
  echo "$id"
}

tag() { api "$ADMIN_TOKEN" POST /api/v1/tags "{\"challenge\": $1, \"value\": \"$2\"}" >/dev/null; }

file() {
  local id=$1 name=$2 content=$3
  printf '%s' "$content" >"$work/$name"
  local out
  out=$(curl -sS -X POST "$URL/api/v1/files" -H "Authorization: Token $ADMIN_TOKEN" \
    -F "file=@$work/$name" -F "challenge=$id" -F "type=challenge")
  [ "$(jq -r '.success' <<<"$out")" = "true" ] || { log "upload $name failed: $out"; exit 1; }
}

seed() {
  log "seeding challenges"
  local web pwn rev crypto misc
  web=$(challenge web-warmup web 100 visible $'Find the flag on the **warm-up** page.\n\nStart at `/`.' "http://web.ctfd.test:8080")
  tag "$web" easy
  file "$web" readme.txt "Read me first."
  pwn=$(challenge heap-of-trouble pwn 450 visible 'Our note-taking service is *totally* safe.' "nc pwn.ctfd.test 1337")
  tag "$pwn" heap
  tag "$pwn" glibc
  file "$pwn" chall.bin $'\x7fELF fake binary'
  rev=$(challenge rev-me reverse 300 visible 'Reverse the custom VM.' "")
  crypto=$(challenge secret-crypto crypto 200 hidden 'Released later.' "")
  misc=$(challenge locked-misc misc 150 visible 'Unlocked after web-warmup.' "")
  api "$ADMIN_TOKEN" PATCH "/api/v1/challenges/$misc" \
    "{\"requirements\": {\"prerequisites\": [$web], \"anonymize\": true}}" >/dev/null

  log "creating participant and team"
  local uid tid
  uid=$(api "$ADMIN_TOKEN" POST /api/v1/users \
    "{\"name\": \"$PLAYER_NAME\", \"email\": \"player1@centrum.test\", \"password\": \"$PLAYER_PASS\", \"verified\": true}" | jq -r '.data.id')
  tid=$(api "$ADMIN_TOKEN" POST /api/v1/teams \
    "{\"name\": \"$TEAM_NAME\", \"email\": \"team@centrum.test\", \"password\": \"$TEAM_PASS\"}" | jq -r '.data.id')
  api "$ADMIN_TOKEN" POST "/api/v1/teams/$tid/members" "{\"user_id\": $uid}" >/dev/null
  api "$ADMIN_TOKEN" PATCH "/api/v1/teams/$tid" "{\"captain_id\": $uid}" >/dev/null

  local jar="$work/player.jar"
  login "$PLAYER_NAME" "$PLAYER_PASS" "$jar"
  PLAYER_TOKEN=$(session_token "$jar" "centrum")

  cat >"$STATE" <<EOF
export CENTRUM_CTFD_URL='$URL'
export CENTRUM_CTFD_TOKEN='$PLAYER_TOKEN'
export CENTRUM_CTFD_ADMIN_TOKEN='$ADMIN_TOKEN'
export CENTRUM_CTFD_USERNAME='$PLAYER_NAME'
export CENTRUM_CTFD_PASSWORD='$PLAYER_PASS'
export CENTRUM_CTFD_TEAM='$TEAM_NAME'
export CENTRUM_CTFD_CHALLENGE_IDS='web-warmup=$web heap-of-trouble=$pwn rev-me=$rev secret-crypto=$crypto locked-misc=$misc'
EOF
  chmod 600 "$STATE"
}

print_env() {
  [ -f "$STATE" ] || { log "no saved state at $STATE; run: $0 start"; exit 1; }
  cat "$STATE"
}

cmd=${1:-start}
case "$cmd" in
  start)
    start_container
    if is_setup; then
      log "$URL is already set up; not seeding again"
    else
      log "setting up $URL"
      setup_instance
      seed
    fi
    print_env
    log "participant: $PLAYER_NAME / $PLAYER_PASS (team $TEAM_NAME); admin: $ADMIN_NAME / $ADMIN_PASS"
    ;;
  env) print_env ;;
  stop) docker rm -f "$NAME" >/dev/null && log "removed $NAME"; rm -f "$STATE" ;;
  *) echo "usage: $0 [start|env|stop]" >&2; exit 2 ;;
esac
