#!/usr/bin/env bash
# Centrum practice CTF: starts the stack, sets up CTFd and creates the challenges, player and team.
#
#   practice/seed.sh                # start (if needed) + set up + seed (idempotent), then print the details
#   practice/seed.sh start          # same as above
#   practice/seed.sh env            # print the saved details as export lines: eval "$(practice/seed.sh env)"
#   practice/seed.sh reset-solves   # delete every submission (solves and fails) of the practice team
#   practice/seed.sh reset          # wipe CTFd (volumes included) and seed again from scratch
#
# Every run converges CTFd on the challenge table in lib.sh: missing challenges, flags, files, tags,
# the player, the team and the tokens are created; existing ones are updated in place, so CTFd IDs
# and tokens stay stable. The one exception is Late Drop's visibility: it is created hidden and later
# runs leave it alone (see release-late-drop.sh).
#
# Writes practice/.env.local (mode 600, gitignored). Requires docker, curl and jq.
set -euo pipefail
LOG_PREFIX=seed
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
require docker curl jq

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

declare -A DESCRIPTIONS=(
  [admin-notes]=$'Our intern built a note-taking app over the weekend. Every note is private, so only its owner can read it. Or so the intern says.\n\nLog in with the demo account `guest` / `guest` and find out what the admin has been writing down.'
  [path-finder]=$'The team file drop serves everything in its shared folder. Ops promise the download handler can never leave that folder: it strips `../` from every file name.\n\nThe flag is in `/flag.txt` on the server.'
  [lucky-number]=$'Guess my number five times in a row and the flag is yours. Every number is between 1 and 1,000,000, so luck alone will not get you there.\n\nThe server source is attached. Connect with `nc 127.0.0.1 31003`.'
  [repeating-key]=$'We intercepted a message sent over the new link cipher of a rival crew. It XORs every message with a short key that repeats for as long as needed.\n\nEvery flag in this CTF starts with `centrum{`.'
  [check-me]=$'This little program tells you whether your flag is right. It will not tell you what the right flag is.\n\nThe attachment is a stripped x86-64 Linux ELF. Run it as `./checkme <flag>` and make it say *Correct*.'
  [vault-part-1]=$'Vault is a brand-new secrets-as-a-service API in early access. The developers swear nothing leaks from their dev build.\n\n**Vault Part 1 and Vault Part 2 share the same service** at `http://127.0.0.1:31006`. Part 1 is the warm-up: find what the developers forgot to switch off before launch.'
  [vault-part-2]=$'Same service as **Vault Part 1**: `http://127.0.0.1:31006`. Only vault admins can read the master key from `/api/secrets`, and nobody can sign up as an admin.\n\nSomething you found in Part 1 should help. Solve Part 1 first.'
  [late-drop]=$'The organisers forgot to release this one on time. Sorry! The attachment holds the flag, lightly encoded.'
)
declare -A TAGS=(
  [admin-notes]="easy" [path-finder]="easy" [lucky-number]="medium" [repeating-key]="easy"
  [check-me]="medium" [vault-part-1]="easy vault-series" [vault-part-2]="medium vault-series" [late-drop]="easy"
)

# --- stack --------------------------------------------------------------------------

check_ports() {
  # Ports held by this stack are fine; anything else listening there is a conflict.
  local port owner
  for port in 18100 31001 31002 31003 31006; do
    if ss -ltnH "sport = :$port" 2>/dev/null | grep -q .; then
      owner=$(docker ps --filter "publish=$port" --format '{{.Names}}' | head -n1)
      case "$owner" in
        "$PRACTICE_PROJECT"-*) ;;
        *) die "port $port is already in use${owner:+ by container $owner}; free it first" ;;
      esac
    fi
  done
}

start_stack() {
  "$PRACTICE_DIR/build-attachments.sh" 2>/dev/null || "$PRACTICE_DIR/build-attachments.sh"
  command -v ss >/dev/null && check_ports
  log "starting compose project $PRACTICE_PROJECT"
  dc up -d --remove-orphans >&2 2>"$work/up.log" || { cat "$work/up.log" >&2; die "docker compose up failed"; }
  local want=5 healthy
  for _ in $(seq 1 120); do
    healthy=$(dc ps --format '{{.Service}} {{.Health}}' | awk '$2 == "healthy"' | wc -l)
    [ "$healthy" -ge "$want" ] && { log "all $want services are healthy"; return 0; }
    sleep 1
  done
  dc ps >&2
  die "services did not become healthy"
}

# --- CTFd session helpers (same technique as scripts/dev-ctfd.sh) ---------------------

nonce() { sed -n 's/.*csrfNonce'"'"': "\([0-9a-f]*\)".*/\1/p' "$1" | head -n1; }

is_setup() { [ "$(curl -s -o /dev/null -w '%{http_code}' "$CTFD_URL/setup")" = "302" ]; }

login() {
  local name=$1 pass=$2 jar=$3 n code
  curl -sS -c "$jar" -b "$jar" "$CTFD_URL/login" -o "$work/login.html"
  n=$(nonce "$work/login.html")
  code=$(curl -sS -o /dev/null -w '%{http_code}' -c "$jar" -b "$jar" "$CTFD_URL/login" \
    --data-urlencode "name=$name" --data-urlencode "password=$pass" --data-urlencode "nonce=$n" --data-urlencode "_submit=Submit")
  [ "$code" = "302" ] || die "CTFd login as $name failed (HTTP $code)"
}

session_token() {
  local jar=$1 desc=$2 n
  curl -sS -c "$jar" -b "$jar" "$CTFD_URL/settings" -o "$work/settings.html"
  n=$(nonce "$work/settings.html")
  curl -sS -c "$jar" -b "$jar" -X POST "$CTFD_URL/api/v1/tokens" \
    -H "Content-Type: application/json" -H "CSRF-Token: $n" \
    --data "{\"description\": \"$desc\", \"expiration\": null}" | jq -er '.data.value'
}

setup_instance() {
  local jar="$work/setup.jar" n code
  log "running CTFd setup (teams mode)"
  curl -sS -c "$jar" "$CTFD_URL/setup" -o "$work/setup.html"
  n=$(nonce "$work/setup.html")
  code=$(curl -sS -o /dev/null -w '%{http_code}' -c "$jar" -b "$jar" "$CTFD_URL/setup" \
    --data-urlencode "ctf_name=Centrum Practice CTF" \
    --data-urlencode "ctf_description=Practice challenges for testing Centrum with real, solvable services on 127.0.0.1." \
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
    --data-urlencode "name=$CTFD_ADMIN_NAME" \
    --data-urlencode "email=$CTFD_ADMIN_EMAIL" \
    --data-urlencode "password=$CTFD_ADMIN_PASS" \
    --data-urlencode "nonce=$n" \
    --data-urlencode "_submit=Finish")
  [ "$code" = "302" ] || die "CTFd setup failed (HTTP $code)"
}

ensure_admin_token() {
  ADMIN_TOKEN=$(env_get CENTRUM_PRACTICE_CTFD_ADMIN_TOKEN)
  if token_valid "$ADMIN_TOKEN"; then return 0; fi
  log "creating a CTFd admin API token"
  login "$CTFD_ADMIN_NAME" "$CTFD_ADMIN_PASS" "$work/admin.jar"
  ADMIN_TOKEN=$(session_token "$work/admin.jar" "centrum-practice-admin") || die "could not create the admin token"
}

# --- challenges ------------------------------------------------------------------------

ensure_challenge() {
  local slug=$1 name=$2 cat=$3 value=$4 state=$5 conn=$6 desc id body
  desc=${DESCRIPTIONS[$slug]}
  id=$(challenge_id "$ADMIN_TOKEN" "$name")
  if [ -z "$id" ]; then
    body=$(jq -n --arg name "$name" --arg cat "$cat" --argjson value "$value" --arg state "$state" \
      --arg desc "$desc" --arg conn "$conn" \
      '{name: $name, category: $cat, value: $value, state: $state, type: "standard",
        description: $desc, connection_info: $conn}')
    id=$(ctfd "$ADMIN_TOKEN" POST /api/v1/challenges "$body" | jq -r '.data.id')
    log "created  #$id $name ($cat, $value, $state)"
  else
    # Late Drop keeps whatever visibility it has now; everything else is forced visible.
    body=$(jq -n --arg cat "$cat" --argjson value "$value" --arg desc "$desc" --arg conn "$conn" \
      --arg state "$state" \
      '{category: $cat, value: $value, description: $desc, connection_info: $conn}
       + (if $state == "visible" then {state: "visible"} else {} end)')
    ctfd "$ADMIN_TOKEN" PATCH "/api/v1/challenges/$id" "$body" >/dev/null
    log "updated  #$id $name"
  fi
  CHALLENGE_IDS[$slug]=$id
}

ensure_flag() {
  local id=$1 flag=$2 flags
  flags=$(ctfd "$ADMIN_TOKEN" GET "/api/v1/challenges/$id/flags")
  if [ "$(jq --arg f "$flag" '[.data[] | select(.type == "static" and .content == $f)] | length' <<<"$flags")" = "1" ] &&
     [ "$(jq '.data | length' <<<"$flags")" = "1" ]; then
    return 0
  fi
  for fid in $(jq -r '.data[].id' <<<"$flags"); do ctfd "$ADMIN_TOKEN" DELETE "/api/v1/flags/$fid" >/dev/null; done
  ctfd "$ADMIN_TOKEN" POST /api/v1/flags "$(jq -n --argjson c "$id" --arg f "$flag" \
    '{challenge: $c, content: $f, type: "static", data: ""}')" >/dev/null
  log "         set flag for #$id"
}

ensure_file() {
  local id=$1 rel=$2 path name sha files out fid
  path="$PRACTICE_DIR/challenges/$rel"
  name=$(basename "$path")
  sha=$(sha1sum "$path" | cut -d' ' -f1)
  files=$(ctfd "$ADMIN_TOKEN" GET "/api/v1/challenges/$id/files")
  if [ "$(jq --arg n "$name" --arg s "$sha" \
      '[.data[] | select((.location | split("/") | last) == $n and .sha1sum == $s)] | length' <<<"$files")" = "1" ] &&
     [ "$(jq '.data | length' <<<"$files")" = "1" ]; then
    return 0
  fi
  for fid in $(jq -r '.data[].id' <<<"$files"); do ctfd "$ADMIN_TOKEN" DELETE "/api/v1/files/$fid" >/dev/null; done
  out=$(curl -sS -m 60 -X POST "$CTFD_URL/api/v1/files" -H "Authorization: Token $ADMIN_TOKEN" \
    -F "file=@$path;filename=$name" -F "challenge=$id" -F "type=challenge")
  [ "$(jq -r '.success' <<<"$out")" = "true" ] || die "upload of $name failed: $out"
  log "         uploaded $name for #$id"
}

ensure_tags() {
  local id=$1 want=$2 have tag
  have=$(ctfd "$ADMIN_TOKEN" GET "/api/v1/challenges/$id/tags" | jq -r '.data[].value')
  for tag in $want; do
    grep -qxF "$tag" <<<"$have" || ctfd "$ADMIN_TOKEN" POST /api/v1/tags \
      "$(jq -n --argjson c "$id" --arg v "$tag" '{challenge: $c, value: $v}')" >/dev/null
  done
}

seed_challenges() {
  local row slug name cat value state conn file
  for row in "${CHALLENGES[@]}"; do
    IFS='|' read -r slug name cat value state conn file <<<"$row"
    ensure_challenge "$slug" "$name" "$cat" "$value" "$state" "$conn"
    ensure_flag "${CHALLENGE_IDS[$slug]}" "$(tr -d '\n' <"$(flag_file "$slug")")"
    [ -n "$file" ] && ensure_file "${CHALLENGE_IDS[$slug]}" "$file"
    ensure_tags "${CHALLENGE_IDS[$slug]}" "${TAGS[$slug]}"
  done
}

# --- player and team -------------------------------------------------------------------------

lookup() { # lookup users|teams <name>: exact-name ID or empty
  ctfd "$ADMIN_TOKEN" GET "/api/v1/$1?field=name&q=$2" | jq -r --arg n "$2" '[.data[] | select(.name == $n) | .id][0] // empty'
}

ensure_player() {
  local uid tid member
  uid=$(lookup users "$PLAYER_NAME")
  if [ -z "$uid" ]; then
    uid=$(ctfd "$ADMIN_TOKEN" POST /api/v1/users "$(jq -n --arg n "$PLAYER_NAME" --arg e "$PLAYER_EMAIL" --arg p "$PLAYER_PASS" \
      '{name: $n, email: $e, password: $p, verified: true}')" | jq -r '.data.id')
    log "created user $PLAYER_NAME (#$uid)"
  fi
  tid=$(lookup teams "$TEAM_NAME")
  if [ -z "$tid" ]; then
    tid=$(ctfd "$ADMIN_TOKEN" POST /api/v1/teams "$(jq -n --arg n "$TEAM_NAME" --arg e "$TEAM_EMAIL" --arg p "$TEAM_PASS" \
      '{name: $n, email: $e, password: $p}')" | jq -r '.data.id')
    log "created team $TEAM_NAME (#$tid)"
  fi
  member=$(ctfd "$ADMIN_TOKEN" GET "/api/v1/users/$uid" | jq -r '.data.team_id // empty')
  if [ "$member" != "$tid" ]; then
    ctfd "$ADMIN_TOKEN" POST "/api/v1/teams/$tid/members" "{\"user_id\": $uid}" >/dev/null
    ctfd "$ADMIN_TOKEN" PATCH "/api/v1/teams/$tid" "{\"captain_id\": $uid}" >/dev/null
    log "added $PLAYER_NAME to $TEAM_NAME as captain"
  fi
  TEAM_ID=$tid
  PLAYER_TOKEN=$(env_get CENTRUM_PRACTICE_CTFD_TOKEN)
  if ! token_valid "$PLAYER_TOKEN"; then
    log "creating a participant API token"
    login "$PLAYER_NAME" "$PLAYER_PASS" "$work/player.jar"
    PLAYER_TOKEN=$(session_token "$work/player.jar" "centrum-practice") || die "could not create the participant token"
  fi
}

write_env() {
  local row slug map=""
  for row in "${CHALLENGES[@]}"; do
    slug=${row%%|*}
    map+="${map:+ }$slug=${CHALLENGE_IDS[$slug]}"
  done
  env_set CENTRUM_PRACTICE_CTFD_URL "$CTFD_URL"
  env_set CENTRUM_PRACTICE_CTFD_TOKEN "$PLAYER_TOKEN"
  env_set CENTRUM_PRACTICE_CTFD_ADMIN_TOKEN "$ADMIN_TOKEN"
  env_set CENTRUM_PRACTICE_CTFD_USERNAME "$PLAYER_NAME"
  env_set CENTRUM_PRACTICE_CTFD_PASSWORD "$PLAYER_PASS"
  env_set CENTRUM_PRACTICE_CTFD_TEAM "$TEAM_NAME"
  env_set CENTRUM_PRACTICE_CTFD_TEAM_ID "$TEAM_ID"
  env_set CENTRUM_PRACTICE_CTFD_ADMIN_USERNAME "$CTFD_ADMIN_NAME"
  env_set CENTRUM_PRACTICE_CTFD_ADMIN_PASSWORD "$CTFD_ADMIN_PASS"
  env_set CENTRUM_PRACTICE_CTFD_CHALLENGE_IDS "$map"
}

print_env() {
  [ -f "$PRACTICE_ENV_FILE" ] || die "no saved state at $PRACTICE_ENV_FILE; run: $0"
  cat "$PRACTICE_ENV_FILE"
}

reset_solves() {
  local admin tid page ids n=0
  admin=$(env_get CENTRUM_PRACTICE_CTFD_ADMIN_TOKEN)
  tid=$(env_get CENTRUM_PRACTICE_CTFD_TEAM_ID)
  token_valid "$admin" || die "no valid admin token in $PRACTICE_ENV_FILE; run: $0"
  [ -n "$tid" ] || die "no team ID in $PRACTICE_ENV_FILE; run: $0"
  while :; do
    page=$(ctfd "$admin" GET "/api/v1/submissions?team_id=$tid&per_page=100")
    ids=$(jq -r '.data[].id' <<<"$page")
    [ -z "$ids" ] && break
    for id in $ids; do ctfd "$admin" DELETE "/api/v1/submissions/$id" >/dev/null; n=$((n + 1)); done
  done
  log "deleted $n submission(s) of team $TEAM_NAME; every challenge is unsolved again"
}

seed_all() {
  declare -gA CHALLENGE_IDS=()
  start_stack
  is_setup || setup_instance
  ensure_admin_token
  seed_challenges
  ensure_player
  write_env
  print_env
  log "CTFd $CTFD_URL  admin: $CTFD_ADMIN_NAME / $CTFD_ADMIN_PASS  player: $PLAYER_NAME / $PLAYER_PASS (team $TEAM_NAME)"
  log "Late Drop is $(ctfd "$ADMIN_TOKEN" GET "/api/v1/challenges/${CHALLENGE_IDS[late-drop]}" | jq -r '.data.state')"
}

cmd=${1:-start}
case "$cmd" in
  start) seed_all ;;
  env) print_env ;;
  reset-solves) reset_solves ;;
  reset)
    log "wiping the practice CTFd (containers and volumes)"
    dc down -v --remove-orphans >&2
    # Tokens die with the database; keep the Centrum lines.
    for key in CENTRUM_PRACTICE_CTFD_TOKEN CENTRUM_PRACTICE_CTFD_ADMIN_TOKEN; do env_set "$key" ""; done
    seed_all
    log "the participant token changed: run practice/centrum-connect.sh to hand it to Centrum"
    ;;
  *) echo "usage: $0 [start|env|reset-solves|reset]" >&2; exit 2 ;;
esac
