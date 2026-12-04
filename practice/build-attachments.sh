#!/usr/bin/env bash
# Rebuilds the challenge attachments under practice/challenges/*/dist from their sources.
# Everything runs in containers (python:3-slim, gcc:14); only docker is needed on the host.
#
#   practice/build-attachments.sh          # build missing attachments only
#   practice/build-attachments.sh --force  # rebuild all of them
#
# The outputs are deterministic for a given flag and compiler image, and seed.sh calls this
# script only when an attachment is missing, so the uploaded bytes stay stable between seeds.
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
CH="$HERE/challenges"
PY_IMAGE=${PRACTICE_PY_IMAGE:-python:3-slim}
CC_IMAGE=${PRACTICE_CC_IMAGE:-gcc:14}
FORCE=0
[ "${1:-}" = "--force" ] && FORCE=1

log() { echo "build-attachments: $*" >&2; }
run() { docker run --rm --user "$(id -u):$(id -g)" -v "$CH:/ch" -w /ch "$@"; }

need() { [ "$FORCE" = 1 ] || [ ! -s "$1" ]; }

if need "$CH/repeating-key/dist/message.enc"; then
  log "repeating-key/dist/message.enc"
  run "$PY_IMAGE" python repeating-key/encrypt.py /ch/repeating-key/dist/message.enc >&2
fi

if need "$CH/late-drop/dist/late-drop.txt"; then
  log "late-drop/dist/late-drop.txt"
  run "$PY_IMAGE" python late-drop/encode.py /ch/late-drop/dist/late-drop.txt >&2
fi

if need "$CH/check-me/dist/checkme"; then
  log "check-me/dist/checkme (stripped x86-64 ELF, built in $CC_IMAGE)"
  build=$(mktemp -d)
  trap 'rm -rf "$build"' EXIT
  docker run --rm --user "$(id -u):$(id -g)" -v "$CH:/ch:ro" -v "$build:/build" "$PY_IMAGE" \
    python /ch/check-me/gen_target.py /build/target.h >&2
  docker run --rm --user "$(id -u):$(id -g)" -v "$CH:/ch" -v "$build:/build:ro" -w /build "$CC_IMAGE" \
    gcc -O1 -s -fno-ident -Wl,--build-id=none -I/build -o /ch/check-me/dist/checkme /ch/check-me/checkme.c
  chmod 755 "$CH/check-me/dist/checkme"
fi

log "attachments:"
ls -l "$CH"/*/dist/* >&2
