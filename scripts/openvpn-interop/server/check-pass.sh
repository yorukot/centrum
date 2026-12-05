#!/bin/sh
# auth-user-pass-verify via-file: $1 holds the username and the password.
[ "$(sed -n 1p "$1")" = centrum ] && [ "$(sed -n 2p "$1")" = interop-pass ]
