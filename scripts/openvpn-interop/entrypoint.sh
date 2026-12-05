#!/bin/sh
# Starts one OpenVPN server per profile in /profiles, each restarted when it
# exits (the reconnect test kills one), and an HTTP server that answers on
# every tunnel address.
set -eu

mkdir -p /www /var/log/openvpn
echo "centrum interop" > /www/index.html
head -c 1048576 /dev/urandom > /www/big.bin
sha256sum /www/big.bin | cut -d' ' -f1 > /www/big.sha256
httpd -p 80 -h /www

for conf in /profiles/*.conf; do
  name=$(basename "$conf" .conf)
  (while :; do
    openvpn --config "$conf" >> "/var/log/openvpn/$name.log" 2>&1 || true
    sleep 1
  done) &
done
wait
