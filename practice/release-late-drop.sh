#!/usr/bin/env bash
# Releases (or hides again) the hidden "Late Drop" challenge through the CTFd admin API, so a tester
# can watch Centrum discover a newly released challenge on its next sync.
#
#   practice/release-late-drop.sh          # make Late Drop visible
#   practice/release-late-drop.sh --hide   # hide it again
#   practice/release-late-drop.sh --status # print its current state
#
# Requires curl and jq, and a seeded practice CTFd (practice/seed.sh).
set -euo pipefail
LOG_PREFIX=release-late-drop
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
require curl jq

ADMIN_TOKEN=$(env_get CENTRUM_PRACTICE_CTFD_ADMIN_TOKEN)
token_valid "$ADMIN_TOKEN" || die "no valid admin token in $PRACTICE_ENV_FILE; run practice/seed.sh"
id=$(challenge_id "$ADMIN_TOKEN" "Late Drop")
[ -n "$id" ] || die "Late Drop does not exist; run practice/seed.sh"

case "${1:-}" in
  "") state=visible ;;
  --hide) state=hidden ;;
  --status) ctfd "$ADMIN_TOKEN" GET "/api/v1/challenges/$id" | jq -r '"Late Drop (CTFd #\(.data.id)) is \(.data.state)"'; exit 0 ;;
  *) echo "usage: $0 [--hide|--status]" >&2; exit 2 ;;
esac
ctfd "$ADMIN_TOKEN" PATCH "/api/v1/challenges/$id" "{\"state\": \"$state\"}" | jq -r '"Late Drop (CTFd #\(.data.id)) is now \(.data.state)"'
[ "$state" = visible ] && log "Centrum picks it up on its next sync (or trigger one: POST /api/v1/competitions/<id>/sync)"
exit 0
