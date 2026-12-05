#!/usr/bin/env bash
# Interop tests of the userspace OpenVPN client (backend/internal/tunnel/openvpn)
# and the server's OpenVPN tunnel driver (backend/internal/tunnel)
# against a real OpenVPN server in Docker.
#
#   scripts/openvpn-interop/run.sh                 # or: mise run test:openvpn
#   scripts/openvpn-interop/run.sh 'Interop/tcp'   # one profile
#
# Builds a small Alpine image with OpenVPN, generates a throwaway PKI, starts
# one container with a server per profile (server/*.conf) and an HTTP server on
# the tunnel addresses, writes the client .ovpn files, then runs the Go tests
# with CENTRUM_OPENVPN_INTEROP=1. The container (centrum-ovpn-test-*) and the
# PKI are removed on exit; KEEP_WORK=1 keeps them for debugging.
#
# Requires bash, docker (with /dev/net/tun) and go.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
IMAGE=centrum-ovpn-test
NAME="centrum-ovpn-test-$$-$RANDOM"
WORK="$(mktemp -d)"
PATTERN="${1:-Interop}"

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    for log in htb modern tcp userpass reneg; do
      echo "--- server log: $log (last 30 lines)"
      docker exec "$NAME" tail -n 30 "/var/log/openvpn/$log.log" 2>/dev/null || true
    done
  fi
  if [ "${KEEP_WORK:-}" = 1 ]; then
    echo "kept container $NAME and $WORK"
  else
    docker rm -f "$NAME" >/dev/null 2>&1 || true
    rm -rf "$WORK"
  fi
  exit "$status"
}
trap cleanup EXIT INT TERM

echo "building $IMAGE"
docker build -q -t "$IMAGE" "$HERE" >/dev/null

mkdir -p "$WORK/pki" "$WORK/clients"
docker run --rm --name "$NAME-pki" --user "$(id -u):$(id -g)" -v "$WORK/pki:/pki" \
  --entrypoint /usr/local/bin/gen-pki.sh "$IMAGE" /pki

docker run -d --name "$NAME" --cap-add NET_ADMIN --device /dev/net/tun \
  -v "$WORK/pki:/pki:ro" -v "$HERE/server:/profiles:ro" \
  -p 127.0.0.1::1194/udp -p 127.0.0.1::1195/udp -p 127.0.0.1::1196/tcp \
  -p 127.0.0.1::1197/udp -p 127.0.0.1::1198/udp \
  "$IMAGE" >/dev/null

echo "waiting for the servers in $NAME"
for _ in $(seq 60); do
  ready=$(docker exec "$NAME" sh -c 'grep -l "Initialization Sequence Completed" /var/log/openvpn/*.log 2>/dev/null | wc -l' || echo 0)
  [ "$ready" -ge 5 ] && break
  sleep 1
done
if [ "$ready" -lt 5 ]; then
  echo "the servers did not start"
  exit 1
fi

port() { docker port "$NAME" "$1" | head -n 1 | sed 's/.*://'; }
inline() { printf '<%s>\n%s\n</%s>\n' "$1" "$(cat "$WORK/pki/$2")" "$1"; }

{
  cat <<EOF
client
dev tun
proto udp
remote 127.0.0.1 $(port 1194/udp)
resolv-retry infinite
nobind
persist-key
persist-tun
remote-cert-tls server
comp-lzo
verb 3
cipher AES-128-CBC
data-ciphers AES-256-CBC:AES-256-CFB:AES-256-OFB:AES-256-GCM
auth SHA256
key-direction 1
EOF
  inline ca ca.crt
  inline cert client.crt
  inline key client.key
  inline tls-auth ta.key
} > "$WORK/clients/htb.ovpn"

modern() {
  cat <<EOF
client
dev tun
proto udp
remote 127.0.0.1 $(port 1195/udp)
remote-cert-tls server
verify-x509-name server name
EOF
  inline ca ca.crt
  inline cert client.crt
  inline key client.key
  inline tls-crypt tc.key
}
modern > "$WORK/clients/modern.ovpn"
{ modern; echo "data-ciphers CHACHA20-POLY1305"; } > "$WORK/clients/modern-chacha.ovpn"

{
  cat <<EOF
client
dev tun
proto tcp
remote 127.0.0.1 $(port 1196/tcp)
remote-cert-tls server
verify-x509-name 'C=TW, O=Centrum, CN=server'
EOF
  inline ca ca.crt
  inline cert client.crt
  inline key client.key
  inline tls-auth ta.key
} > "$WORK/clients/tcp.ovpn"

{
  cat <<EOF
client
dev tun
proto udp
remote 127.0.0.1 $(port 1197/udp)
remote-cert-tls server
auth-user-pass
EOF
  inline ca ca.crt
} > "$WORK/clients/userpass.ovpn"

{
  cat <<EOF
client
dev tun
proto udp
remote 127.0.0.1 $(port 1198/udp)
remote-cert-tls server
EOF
  inline ca ca.crt
  inline cert client.crt
  inline key client.key
} > "$WORK/clients/reneg.ovpn"

cd "$ROOT/backend"
CENTRUM_OPENVPN_INTEROP=1 \
  CENTRUM_OPENVPN_INTEROP_DIR="$WORK/clients" \
  CENTRUM_OPENVPN_INTEROP_CONTAINER="$NAME" \
  go test -count=1 -v -timeout 20m -run "$PATTERN" ./internal/tunnel/ ./internal/tunnel/openvpn/
