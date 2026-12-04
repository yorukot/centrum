#!/usr/bin/env bash
# Stops the practice CTF.
#
#   practice/down.sh          # stop and remove the containers; CTFd data (volumes) is kept
#   practice/down.sh --wipe   # also delete the CTFd volumes; the next seed.sh starts from scratch
#
# Nothing in Centrum is changed. After --wipe, practice/seed.sh creates new CTFd tokens; run
# practice/centrum-connect.sh afterwards to hand the new participant token to Centrum.
set -euo pipefail
LOG_PREFIX=down
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
require docker

case "${1:-}" in
  "") dc down --remove-orphans; log "stopped; CTFd data kept (practice/seed.sh starts it again)" ;;
  --wipe)
    dc down -v --remove-orphans
    if [ -f "$PRACTICE_ENV_FILE" ]; then
      env_set CENTRUM_PRACTICE_CTFD_TOKEN ""
      env_set CENTRUM_PRACTICE_CTFD_ADMIN_TOKEN ""
    fi
    log "stopped and wiped; run practice/seed.sh to start over"
    ;;
  *) echo "usage: $0 [--wipe]" >&2; exit 2 ;;
esac
