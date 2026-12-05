// Package openvpn is a userspace OpenVPN client: it connects to an OpenVPN
// server over UDP or TCP and carries IP packets, without root, a tun device
// or any change to the host's routes. The caller feeds the packets to a
// userspace network stack.
//
// It covers the subset of OpenVPN that CTF organizers use: TLS mode with
// tls-auth or tls-crypt, key method 2, pushed options, the AEAD and the
// legacy CBC data channel ciphers, compression framing, keepalive with
// reconnects, and renegotiation started by the server.
//
// It was written from the OpenVPN wire protocol draft
// (github.com/OpenVPN/openvpn-rfc) and the OpenVPN reference manual only,
// without reading the source of any other OpenVPN implementation, and is
// tested against a real OpenVPN server (scripts/openvpn-interop).
package openvpn
