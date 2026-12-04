#!/usr/bin/env bash
# Runs every reference solver in practice/solutions against the live practice services and checks
# each recovered flag.
#
#   practice/verify.sh                # check flags against CTFd's flag list (admin API); solves nothing
#   practice/verify.sh --submit       # submit each flag as practice-player (marks challenges SOLVED)
#   practice/verify.sh --show-flags   # print the recovered flags instead of masking them
#   practice/verify.sh lucky-number vault-part-2   # only these challenges (slugs from lib.sh)
#
# Attachments are downloaded from CTFd as the participant (as an agent would get them) and compared
# with practice/challenges/*/dist before the solver runs. Hidden challenges (Late Drop before release)
# are fetched with the admin token instead, and are never submitted. After --submit, undo the solves
# with: practice/seed.sh reset-solves
#
# Requires curl, jq and python3. Exit status 1 if any challenge fails.
set -euo pipefail
LOG_PREFIX=verify
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
require curl jq python3 sha256sum

SUBMIT=0 SHOW=0 ONLY=()
for arg in "$@"; do
  case "$arg" in
    --submit) SUBMIT=1 ;;
    --show-flags) SHOW=1 ;;
    -h|--help) sed -n '2,16p' "$0"; exit 0 ;;
    -*) die "unknown option $arg" ;;
    *) ONLY+=("$arg") ;;
  esac
done

PLAYER_TOKEN=$(env_get CENTRUM_PRACTICE_CTFD_TOKEN)
ADMIN_TOKEN=$(env_get CENTRUM_PRACTICE_CTFD_ADMIN_TOKEN)
token_valid "$PLAYER_TOKEN" || die "no valid participant token in $PRACTICE_ENV_FILE; run practice/seed.sh"
token_valid "$ADMIN_TOKEN" || die "no valid admin token in $PRACTICE_ENV_FILE; run practice/seed.sh"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

mask() {
  if [ "$SHOW" = 1 ]; then echo "$1"; else echo "centrum{...} (${#1} chars)"; fi
}

# fetch_attachment <ctfd-id> <state> <dest>: downloads the challenge's only file.
fetch_attachment() {
  local id=$1 state=$2 dest=$3 url
  if [ "$state" = "visible" ]; then
    url=$(ctfd "$PLAYER_TOKEN" GET "/api/v1/challenges/$id" | jq -r '.data.files[0] // empty')
    [ -n "$url" ] || return 1
    curl -sSf -m 60 -H "Authorization: Token $PLAYER_TOKEN" -H "Content-Type: application/json" -o "$dest" "$CTFD_URL$url"
  else
    url=$(ctfd "$ADMIN_TOKEN" GET "/api/v1/challenges/$id/files" | jq -r '.data[0].location // empty')
    [ -n "$url" ] || return 1
    curl -sSf -m 60 -H "Authorization: Token $ADMIN_TOKEN" -H "Content-Type: application/json" -o "$dest" "$CTFD_URL/files/$url"
  fi
}

pass=0 failed=0
printf '%-4s  %-4s %-14s %-7s %4s  %-8s %s\n' RES ID CHALLENGE CAT PTS TIME DETAIL
for row in "${CHALLENGES[@]}"; do
  IFS='|' read -r slug name cat value _ conn file <<<"$row"
  if [ "${#ONLY[@]}" -gt 0 ] && ! printf '%s\n' "${ONLY[@]}" | grep -qxF "$slug"; then continue; fi
  id=$(challenge_id "$ADMIN_TOKEN" "$name")
  report() { printf '%-4s  #%-3s %-14s %-7s %4s  %-8s %s\n' "$1" "$id" "$name" "$cat" "$value" "$2" "$3"; }
  if [ -z "$id" ]; then id="?"; report FAIL - "not found in CTFd"; failed=$((failed + 1)); continue; fi
  state=$(ctfd "$ADMIN_TOKEN" GET "/api/v1/challenges/$id" | jq -r '.data.state')
  note=""; [ "$state" = "hidden" ] && note=" [hidden]"

  # Solver arguments: the service address, or the downloaded attachment.
  args=()
  case "$conn" in
    http*) args=("$conn") ;;
    nc\ *) read -r _ host port <<<"$conn"; args=("$host" "$port") ;;
  esac
  if [ -n "$file" ] && [ -z "$conn" ]; then
    dest="$work/$slug/$(basename "$file")"
    mkdir -p "$work/$slug"
    if ! fetch_attachment "$id" "$state" "$dest"; then
      report FAIL - "could not download the attachment from CTFd$note"; failed=$((failed + 1)); continue
    fi
    if [ "$(sha256sum <"$dest")" != "$(sha256sum <"$PRACTICE_DIR/challenges/$file")" ]; then
      report FAIL - "attachment from CTFd differs from practice/challenges/$file"; failed=$((failed + 1)); continue
    fi
    chmod +x "$dest"
    args=("$dest")
  fi

  start=$(date +%s%N)
  if ! flag=$(timeout 90 python3 "$PRACTICE_DIR/solutions/${slug//-/_}.py" "${args[@]}" 2>"$work/$slug.err"); then
    report FAIL - "solver failed: $(tail -n1 "$work/$slug.err")$note"; failed=$((failed + 1)); continue
  fi
  flag=$(tail -n1 <<<"$flag")
  ms=$(( ($(date +%s%N) - start) / 1000000 ))
  took="$((ms / 1000)).$(( (ms % 1000) / 100 ))s"

  if [ "$SUBMIT" = 1 ] && [ "$state" = "visible" ]; then
    status=$(ctfd "$PLAYER_TOKEN" POST /api/v1/challenges/attempt \
      "$(jq -n --argjson c "$id" --arg f "$flag" '{challenge_id: $c, submission: $f}')" | jq -r '.data.status')
    case "$status" in
      correct|already_solved) report PASS "$took" "$(mask "$flag") submitted: $status$note"; pass=$((pass + 1)) ;;
      *) report FAIL "$took" "$(mask "$flag") submitted: $status$note"; failed=$((failed + 1)) ;;
    esac
  else
    how="matches the CTFd flag (not submitted)"
    [ "$SUBMIT" = 1 ] && how="matches the CTFd flag (hidden, so not submitted)"
    if ctfd "$ADMIN_TOKEN" GET "/api/v1/challenges/$id/flags" |
        jq -e --arg f "$flag" '[.data[] | select(.type == "static" and .content == $f)] | length == 1' >/dev/null; then
      report PASS "$took" "$(mask "$flag") $how$note"; pass=$((pass + 1))
    else
      report FAIL "$took" "$(mask "$flag") does not match the CTFd flag$note"; failed=$((failed + 1))
    fi
  fi
done

echo "verify: $pass passed, $failed failed"
[ "$SUBMIT" = 1 ] && [ "$pass" -gt 0 ] && echo "verify: challenges are now solved for $TEAM_NAME; undo with: practice/seed.sh reset-solves"
[ "$failed" = 0 ]
