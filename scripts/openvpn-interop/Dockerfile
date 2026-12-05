# The OpenVPN server for the interop tests of backend/internal/tunnel/openvpn.
# run.sh builds it; the server configurations and the PKI are mounted.
FROM alpine:3.25
RUN apk add --no-cache openvpn openssl busybox-extras
COPY entrypoint.sh gen-pki.sh /usr/local/bin/
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
