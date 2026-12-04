#!/usr/bin/env bash
# Connects the practice CTFd to a Centrum instance and checks the import.
#
#   practice/centrum-connect.sh          # create the competition (or refresh its CTFd token), sync, record IDs, check
#   practice/centrum-connect.sh check    # only check the import against CTFd (fields and attachment bytes)
#
# Settings (environment):
#   CENTRUM_URL              Centrum web/API base URL          default http://127.0.0.1:5173
#   CENTRUM_EMAIL            Centrum login                     default admin@centrum.local
#   CENTRUM_PASSWORD         Centrum password, or
#   CENTRUM_PASSWORD_FILE    a file holding it
#   CENTRUM_TEAM             Centrum team that owns it         default: the login's workspace
#   CENTRUM_PRACTICE_CTFD_URL_FOR_CENTRUM   CTFd URL as the Centrum backend sees it (default http://127.0.0.1:18100)
#
# Idempotent: an existing non-archived competition named "Centrum Practice CTF" in the team is reused,
# and only its integration (URL + participant token from .env.local) is refreshed. The competition and
# challenge IDs are written to practice/.env.local. It never touches other competitions and never
# creates agents or messages. Requires curl, jq and sha256sum; seed.sh must have run first.
set -euo pipefail
LOG_PREFIX=centrum-connect
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
require curl jq sha256sum

CENTRUM_URL=${CENTRUM_URL:-$(env_get CENTRUM_PRACTICE_URL)}
CENTRUM_URL=${CENTRUM_URL:-http://127.0.0.1:5173}
CENTRUM_URL=${CENTRUM_URL%/}
CENTRUM_EMAIL=${CENTRUM_EMAIL:-admin@centrum.local}
CENTRUM_TEAM=${CENTRUM_TEAM:-}
COMPETITION_NAME="Centrum Practice CTF"
CTFD_FOR_CENTRUM=${CENTRUM_PRACTICE_CTFD_URL_FOR_CENTRUM:-http://127.0.0.1:18100}
SYNC_INTERVAL=30

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
JAR="$work/centrum.jar"

PLAYER_TOKEN=$(env_get CENTRUM_PRACTICE_CTFD_TOKEN)
ADMIN_TOKEN=$(env_get CENTRUM_PRACTICE_CTFD_ADMIN_TOKEN)
token_valid "$PLAYER_TOKEN" || die "no valid participant token in $PRACTICE_ENV_FILE; run practice/seed.sh first"

# capi <method> <path> [json-body]: Centrum API call with the session cookie. Leaves the body in
# $work/body and the HTTP status in CAPI_STATUS. Dies on transport errors only.
capi() {
  local method=$1 path=$2 body=${3:-}
  local args=(-sS -m 60 -X "$method" -b "$JAR" -c "$JAR" -H "Content-Type: application/json"
    -H "X-Centrum-Client: web" -o "$work/body" -w '%{http_code}')
  [ -n "$body" ] && args+=(--data "$body")
  CAPI_STATUS=$(curl "${args[@]}" "$CENTRUM_URL/api/v1$path") || die "$method $path: request failed"
}

# capi_ok <expected-status...> -- <method> <path> [body]: like capi, prints the body, dies on other statuses.
capi_ok() {
  local want=() s
  while [ "$1" != "--" ]; do want+=("$1"); shift; done
  shift
  capi "$@"
  for s in "${want[@]}"; do [ "$CAPI_STATUS" = "$s" ] && { cat "$work/body"; return 0; }; done
  die "$1 $2 answered HTTP $CAPI_STATUS: $(head -c 2000 "$work/body")"
}

login() {
  local pass=${CENTRUM_PASSWORD:-}
  if [ -z "$pass" ] && [ -n "${CENTRUM_PASSWORD_FILE:-}" ]; then pass=$(tr -d '\n' <"$CENTRUM_PASSWORD_FILE"); fi
  [ -n "$pass" ] || die "set CENTRUM_PASSWORD or CENTRUM_PASSWORD_FILE"
  capi_ok 200 -- POST /auth/login "$(jq -n --arg e "$CENTRUM_EMAIL" --arg p "$pass" '{email: $e, password: $p}')" >/dev/null
  # One team per installation (the workspace); CENTRUM_TEAM picks another by name.
  local me
  me=$(capi_ok 200 -- GET /me)
  if [ -z "$CENTRUM_TEAM" ]; then
    TEAM_ID=$(jq -r '.workspace.id // empty' <<<"$me")
    CENTRUM_TEAM=$(jq -r '.workspace.name // empty' <<<"$me")
    [ -n "$TEAM_ID" ] || die "$CENTRUM_EMAIL is not in a workspace"
  else
    TEAM_ID=$(jq -r --arg n "$CENTRUM_TEAM" '[.teams[] | select(.name == $n) | .id][0] // empty' <<<"$me")
    [ -n "$TEAM_ID" ] || die "$CENTRUM_EMAIL is not in a team named \"$CENTRUM_TEAM\""
  fi
}

find_competition() {
  local id
  id=$(env_get CENTRUM_PRACTICE_COMPETITION_ID)
  if [ -n "$id" ]; then
    capi GET "/competitions/$id"
    cp "$work/body" "$work/comp.json"
    if [ "$CAPI_STATUS" = "200" ] && [ "$(jq -r '.archived_at // empty' "$work/comp.json")" = "" ] &&
       [ "$(jq -r '.name' "$work/comp.json")" = "$COMPETITION_NAME" ]; then
      COMPETITION_ID=$id; return 0
    fi
  fi
  COMPETITION_ID=$(capi_ok 200 -- GET "/competitions?team_id=$TEAM_ID" |
    jq -r --arg n "$COMPETITION_NAME" '[.items[] | select(.name == $n and .provider_kind == "ctfd") | .id][0] // empty')
}

integration_json() {
  jq -n --arg url "$CTFD_FOR_CENTRUM" --arg t "$PLAYER_TOKEN" \
    '{base_url: $url, auth_mode: "token", credentials: {token: $t}, settings: {user_mode: "teams"}}'
}

connect() {
  find_competition
  if [ -z "$COMPETITION_ID" ]; then
    log "creating competition \"$COMPETITION_NAME\" in team \"$CENTRUM_TEAM\""
    COMPETITION_ID=$(capi_ok 201 -- POST /competitions "$(jq -n --arg team "$TEAM_ID" --arg name "$COMPETITION_NAME" \
      --argjson integration "$(integration_json)" --argjson every "$SYNC_INTERVAL" \
      --arg desc "Practice CTF with real, solvable services on this machine (practice/ in the Centrum repo). Challenge services listen on 127.0.0.1:31001-31006; the CTFd is at http://127.0.0.1:18100. Vault Part 1 and Vault Part 2 share one service. One more challenge is released later." \
      '{team_id: $team, name: $name, provider_kind: "ctfd", description: $desc, sync_interval_seconds: $every,
        integration: $integration}')" | jq -r '.id')
  else
    log "reusing competition $COMPETITION_ID; refreshing its CTFd integration"
    capi_ok 200 -- PUT "/competitions/$COMPETITION_ID/integration" "$(integration_json)" >/dev/null
    capi POST "/competitions/$COMPETITION_ID/sync"
    case "$CAPI_STATUS" in 202|409) ;; *) die "could not start a sync (HTTP $CAPI_STATUS)" ;; esac
  fi
  env_set CENTRUM_PRACTICE_URL "$CENTRUM_URL"
  env_set CENTRUM_PRACTICE_TEAM_ID "$TEAM_ID"
  env_set CENTRUM_PRACTICE_COMPETITION_ID "$COMPETITION_ID"
}

wait_for_sync() {
  local s
  for _ in $(seq 1 90); do
    s=$(capi_ok 200 -- GET "/competitions/$COMPETITION_ID/sync?limit=1")
    if [ "$(jq -r '.current_run == null and .last_sync_status != "running" and .last_sync_status != null' <<<"$s")" = "true" ]; then
      log "sync $(jq -r '.last_sync_status' <<<"$s") at $(jq -r '.last_sync_finished_at' <<<"$s")"
      [ "$(jq -r '.last_sync_status' <<<"$s")" = "succeeded" ] || die "sync failed: $(jq -c '.last_sync_error' <<<"$s")"
      return 0
    fi
    sleep 1
  done
  die "sync did not finish within 90 s"
}

record_ids() {
  local list row slug name cid map="" var
  list=$(capi_ok 200 -- GET "/competitions/$COMPETITION_ID/challenges")
  for row in "${CHALLENGES[@]}"; do
    IFS='|' read -r slug name _ <<<"$row"
    cid=$(jq -r --arg n "$name" '[.items[] | select(.name == $n and .provider_presence == "present") | .id][0] // empty' <<<"$list")
    var=CENTRUM_PRACTICE_CHALLENGE_$(tr 'a-z-' 'A-Z_' <<<"$slug")
    env_set "$var" "$cid"
    [ -n "$cid" ] && map+="${map:+ }$slug=$cid"
  done
  env_set CENTRUM_PRACTICE_CHALLENGE_IDS "$map"
}

fail=0
problems=()
bad() { problems+=("$*"); fail=1; }
flush() { local p; for p in "${problems[@]}"; do echo "      FAIL $p"; done; problems=(); }

check() {
  local ctfd_list centrum_list n_ctfd n_centrum ctfd_id name detail ch cid att aid aname meta_sha
  local local_rel local_sha dl_sha code files
  COMPETITION_ID=${COMPETITION_ID:-$(env_get CENTRUM_PRACTICE_COMPETITION_ID)}
  [ -n "$COMPETITION_ID" ] || die "no competition ID recorded; run $0 first"
  ctfd_list=$(ctfd "$PLAYER_TOKEN" GET /api/v1/challenges)
  centrum_list=$(capi_ok 200 -- GET "/competitions/$COMPETITION_ID/challenges")
  n_ctfd=$(jq '.data | length' <<<"$ctfd_list")
  n_centrum=$(jq '[.items[] | select(.provider_presence == "present")] | length' <<<"$centrum_list")
  echo "Centrum competition $COMPETITION_ID: $n_centrum present challenge(s); CTFd shows the player $n_ctfd"
  [ "$n_ctfd" = "$n_centrum" ] || bad "challenge count differs"
  flush

  for ctfd_id in $(jq -r '.data[].id' <<<"$ctfd_list"); do
    detail=$(ctfd "$PLAYER_TOKEN" GET "/api/v1/challenges/$ctfd_id" | jq '.data')
    name=$(jq -r '.name' <<<"$detail")
    cid=$(jq -r --arg e "$ctfd_id" '[.items[] | select(.external_id == $e) | .id][0] // empty' <<<"$centrum_list")
    if [ -z "$cid" ]; then bad "$name (CTFd #$ctfd_id) was not imported"; flush; continue; fi
    ch=$(capi_ok 200 -- GET "/challenges/$cid")
    jq -e --argjson d "$detail" '.name == $d.name and .category == $d.category and .points == $d.value' <<<"$ch" >/dev/null ||
      bad "$name: name, category or points differ"
    jq -e --argjson d "$detail" '.description == $d.description' <<<"$ch" >/dev/null || bad "$name: description differs"
    jq -e --argjson d "$detail" '(.connection_info // "") == ($d.connection_info // "")' <<<"$ch" >/dev/null ||
      bad "$name: connection info differs"
    att=$(capi_ok 200 -- GET "/challenges/$cid/attachments?kind=provider")
    [ "$(jq '.items | length' <<<"$att")" = "$(jq '.files | length' <<<"$detail")" ] || bad "$name: attachment count differs"
    files=""
    for aid in $(jq -r '.items[].id' <<<"$att"); do
      aname=$(jq -r --arg a "$aid" '.items[] | select(.id == $a) | .name' <<<"$att")
      local_rel=$(printf '%s\n' "${CHALLENGES[@]}" | awk -F'|' -v n="$name" '$2 == n {print $7}')
      local_sha=$(sha256sum "$PRACTICE_DIR/challenges/$local_rel" | cut -d' ' -f1)
      code=$(curl -sS -m 60 -b "$JAR" -H "X-Centrum-Client: web" -o "$work/dl" -w '%{http_code}' \
        "$CENTRUM_URL/api/v1/attachments/$aid/download")
      dl_sha=$(sha256sum "$work/dl" | cut -d' ' -f1)
      # Centrum records an attachment's sha256 once it has fetched the file, so read it after the download.
      meta_sha=$(capi_ok 200 -- GET "/challenges/$cid/attachments?kind=provider" |
        jq -r --arg a "$aid" '.items[] | select(.id == $a) | .sha256 // empty')
      if [ "$code" != "200" ] || [ "$dl_sha" != "$local_sha" ]; then
        bad "$name: download of $aname (HTTP $code) does not match practice/challenges/$local_rel"
      elif [ -n "$meta_sha" ] && [ "$meta_sha" != "$local_sha" ]; then
        bad "$name: $aname downloads correctly but its sha256 metadata is $meta_sha"
      else
        files+="${files:+, }$aname ($(wc -c <"$work/dl") bytes, identical)"
      fi
    done
    printf '  %-14s %-7s %4s pts  %-23s %s\n' "$name" "$(jq -r '.category' <<<"$ch")" "$(jq -r '.points' <<<"$ch")" \
      "$(jq -r '.connection_info // "" | if . == "" then "-" else . end' <<<"$ch")" "${files:-no files}"
    flush
  done

  # Hidden challenges must not leak into Centrum before they are released.
  if [ -n "$ADMIN_TOKEN" ] && token_valid "$ADMIN_TOKEN"; then
    local hidden
    for row in "${CHALLENGES[@]}"; do
      IFS='|' read -r _ name _ <<<"$row"
      ctfd_id=$(challenge_id "$ADMIN_TOKEN" "$name")
      [ "$(ctfd "$ADMIN_TOKEN" GET "/api/v1/challenges/$ctfd_id" | jq -r '.data.state')" = "hidden" ] || continue
      hidden=$(jq -r --arg e "$ctfd_id" '[.items[] | select(.external_id == $e and .provider_presence == "present")] | length' <<<"$centrum_list")
      if [ "$hidden" = "0" ]; then echo "  $name is hidden in CTFd and not visible in Centrum (as expected)"; else bad "$name is hidden in CTFd but present in Centrum"; fi
    done
    flush
  fi
  [ "$fail" = 0 ] && echo "import check: OK" || { echo "import check: FAILED"; return 1; }
}

cmd=${1:-connect}
login
case "$cmd" in
  connect)
    connect
    wait_for_sync
    record_ids
    log "recorded IDs in $PRACTICE_ENV_FILE"
    grep -E '^export CENTRUM_PRACTICE_(URL|TEAM_ID|COMPETITION_ID|CHALLENGE_)' "$PRACTICE_ENV_FILE"
    check
    ;;
  check) check ;;
  *) echo "usage: $0 [connect|check]" >&2; exit 2 ;;
esac
