---
title: Tunnels
description: How the server and a supervisor's machine reach a competition behind a VPN, an SSH jump host or a proxy.
order: 5
code:
  - backend/internal/tunnel/
  - backend/internal/integration/cache.go
  - backend/internal/integration/tunnels.go
  - backend/internal/store/queries/tunnel.sql
  - backend/migrations/00506_tunnels.sql
  - scripts/openvpn-interop/
---

Many CTFs put their hosts, and sometimes the CTFd itself, behind a VPN:
OpenVPN most often, then WireGuard, then SSH jump hosts. A tunnel is one such
config, stored with its competition. It is used in one of two places:

- **The server** (`for_server`), to reach a CTFd that only answers inside the
  VPN. The server connects in userspace, inside its own process.
- **A supervisor's machine** (`supervisor_id`), so the workers it runs reach
  the challenges' hosts. The supervisor connects it with the system's tools
  (`./centrum vpn up`), and the workers use real networking, so every tool
  they run works.

A tunnel has at most one of the two, never both, and a competition has at
most one server tunnel and one tunnel per supervisor
(`tunnels_one_user`, `tunnels_server_key`, `tunnels_supervisor_key`). One
config works in one place at a time: two WireGuard clients with one key take
the peer's endpoint from each other at every handshake, and an OpenVPN server
drops the older of two connections with the same certificate unless it allows
duplicates (`duplicate-cn`). A team that needs the VPN in two places enters two
configs.

## Kinds

| Kind        | Input                                                                 | Refused                                                                                                                              | Server             | Agent machine                                      |
| ----------- | --------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ | ------------------ | -------------------------------------------------- |
| `wireguard` | A wg-quick `.conf`                                                    | `PreUp`, `PostUp`, `PreDown`, `PostDown`; a peer without `Endpoint`                                                                  | wireguard-go       | `sudo -n wg-quick up`                              |
| `openvpn`   | The `.ovpn`, certificates and keys inline, and a username and password | File references, `plugin`, `fragment`, `dev tap`, `compress lz4*`, scripts (`up`, `down` …), and directives that write files or open a management port | Our own client     | `sudo -n openvpn --config F --script-security 1`   |
| `ssh`       | `ssh://user@host:port`, a private key or a password, the host's key    | A key with a passphrase, a password in the URL                                                                                       | `x/crypto/ssh`     | `ssh -D`, a local SOCKS proxy                      |
| `socks5`    | `socks5://[user:password@]host:port`                                   |                                                                                                                                      | `x/net/proxy`      | The workers' proxy variables                       |
| `http`      | `http(s)://[user:password@]host:port`, through `CONNECT`               |                                                                                                                                      | Our own `CONNECT`  | The workers' proxy variables                       |

The refusals come from where the configs run. On an agent machine wg-quick
and openvpn run as root, so a hook in a `.conf` would run any command as root
there; an `.ovpn` directive that names a file would read or write it as root.
The helper passes `--script-security 1` after `--config`, which overrides the
config's own level, and openvpn then exits on an `up` or `down` script it may
not run, so the server refuses scripts with that reason instead of letting the
tunnel fail on the machine. An `.ovpn` directive Centrum doesn't use and that
does no harm is kept, and listed in `summary.ignored`.

The server's OpenVPN client supports less than openvpn does, and refuses the
rest when it opens the tunnel, so a server tunnel with such an `.ovpn` fails
its check on save ([The server's OpenVPN client](#the-servers-openvpn-client)).

## The config is a secret

`tunnels.encrypted_config` is the config as JSON, sealed with
`CENTRUM_SECRET_KEY` and the tunnel's ID as associated data, like the
provider credentials ([Sync](/server/sync/)). `tunnels.summary` holds the
facts read from it when it is saved, which anyone in the workspace may see:
the endpoint, the user name, the addresses, the routes, the DNS servers and
the SSH host key's fingerprint. The list never returns the config.

Two kinds of caller read it: an owner or admin, through
`GET /tunnels/{tunnelId}/config`, to connect a machine by hand, and the
supervisor it is assigned to, through `GET /me/fleet/tunnels/{tunnelId}`.
Any other tunnel answers that supervisor `404`. Changes are an owner's or
admin's, as for the integration: a tunnel decides where the server's and a
machine's traffic goes. On update each config field omitted keeps its stored
value and `null` clears it, so a form can change a name without sending the
key again.

An SSH tunnel without a host key is pinned on save: the server connects to
the host once, without logging in, and stores the key it shows. That trusts
the first connection, so an admin who has the key enters it. A new
`ssh://` host drops the old key and pins again, unless the request brings the
key.

## How the server connects

The packet tunnels, WireGuard and OpenVPN, run on a userspace
TCP/IP stack: gVisor's, through wireguard-go's `tun/netstack`
(`backend/internal/tunnel/netstack.go`). The stack owns the tunnel's
addresses, so the server needs no root, no `/dev/net/tun`, and touches no
host route. Its cost is the dependency: gVisor at the version wireguard-go
pins. A packet source that reads and writes one packet at a time, as the
OpenVPN client does, joins the same stack through `bridge`, two goroutines.

The tunnel dials per destination:

- A name resolves through the tunnel's DNS servers (WireGuard's `DNS`, the
  DNS servers OpenVPN pushes), then the host's resolver.
- An address inside the tunnel's routes goes through the tunnel: WireGuard's
  `AllowedIPs`, or the routes OpenVPN pushes, its address's subnet, and
  everything with `redirect-gateway`.
- Any other address is dialled directly, so CTFd files redirected to public
  storage still download.

The SSH tunnel opens a `direct-tcpip` channel per connection, and the jump
host resolves names. It reconnects on the next dial after the connection is
lost, and sends a keepalive every 30 seconds. The proxies hold no connection:
opening one connects nothing, and each dial goes through the proxy, which
resolves names (SOCKS5 sends them as names).

### The guard

Every address the server dials outside a tunnel passes the
[network guard](/server/sync/#the-network-guard), the tunnel's own endpoint
included: the WireGuard endpoint, the OpenVPN remote, the SSH host, the
proxy. Addresses inside a
tunnel skip it: they are the organizer's network, and a userspace stack
can't reach the host's own. The WireGuard endpoint is checked before the
device starts, since its UDP socket has no `Control` hook, and roaming is off
(`DisableSomeRoamingForBrokenMobileSemantics`), so a peer can't move the
endpoint to an address the guard never saw.

### Lifecycle

The [adapter cache](/server/sync/#the-adapter-cache) owns the server's
tunnel. Its key holds the server tunnel's ID and `updated_at` beside the
integration's, so a changed tunnel builds a new adapter, and dropping an
entry closes its tunnel. One lock per competition (`integration.Lock`)
covers opening, verifying and changing, so one config never runs twice:

1. A sync or a download opens the tunnel the first time it needs it, under
   the lock: after a restart the server is `idle` until then. Opening waits
   for WireGuard's first handshake, at most 12 seconds, the SSH login, or
   the addresses an OpenVPN server pushes, at most 15 seconds
   (`OpenTimeout`).
2. A change to a tunnel that is or becomes the server's takes the lock and
   closes the running tunnel first (`Forget`). When the tunnel is the
   server's afterwards and its config changed or it just became the
   server's, the server opens it for the check, fetches the competition
   through it, closes it, and only then stores the change. A failed check
   answers `422 provider-error` with the reason, such as `tunnel: handshake
   did not complete`, and stores nothing.
3. A new competition with `tunnel` is verified through it before anything is
   created. A change to the integration of a competition with a server tunnel
   is verified through it the same way.
4. Archiving the competition and deleting the tunnel close it; so does
   shutdown, after the background services stop (`integration.CloseAll`).
5. An OpenVPN session that stops by itself marks its tunnel down
   (`tunnel.Down`), and the next sync or download opens a new one. That
   happens when the server halts the session, or assigns other addresses
   after a reconnect, which the stack can't take.

`server_state`, in memory, says where the server's connection is: `idle`,
`connecting`, `up`, or `failed` with the reason. Only the cache's tunnel sets
it; the one opened for a check doesn't. A tunnel that went down by itself
stays `up` until the next sync opens it again.

### The server's OpenVPN client

`backend/internal/tunnel/openvpn` is our own client. The existing pure-Go
clients are GPL-3.0 (minivpn, sing-openvpn), and minivpn's authors warn
against using it, so we wrote one without reading them: from the protocol's
draft specification (github.com/OpenVPN/openvpn-rfc) and the OpenVPN manual.
It needs only the standard library and `x/crypto`. Its cost is ours to keep:
about 2,900 lines that follow a protocol with many options.

It covers what CTF organizers hand out, from HackTheBox's legacy setup to a
current OpenVPN 2.7 server:

- UDP, and TCP with length framing; the control channel's reliability layer;
  `tls-auth` and `tls-crypt`.
- TLS through `crypto/tls`, with the inline `<ca>`, a client certificate,
  `auth-user-pass` and its auth-token, `remote-cert-tls server` and
  `verify-x509-name`. Keys come from `tls-ekm` or the older TLS PRF.
- AES-GCM and ChaCha20-Poly1305, and AES-CBC with an HMAC; the `comp-lzo`
  and `compress stub` framing, and LZO decompression.
- What the server pushes: the address (`net30` or `subnet`), routes, DNS,
  the cipher, `peer-id` and the pings. The session reconnects by itself
  after `ping-restart` or a server's restart, and follows the server's
  renegotiations.

`openvpn.Parse` refuses the rest, such as `tls-crypt-v2`, `compress lz4`,
static keys, proxies and `<connection>` blocks; the refusal is the reason a
server tunnel's check fails. The client never starts a renegotiation itself,
since servers start one by default every hour, and it needs an IPv4 address
in the tunnel: an IPv6-only VPN isn't supported.

## On a supervisor's machine

`Fleet.tunnels` lists the tunnels assigned to the supervisor, without an
archived competition's, and `./centrum vpn up` fetches each config into
`vpn/` (mode 600) and connects it ([The helper](/agents/helper/#tunnels)).
WireGuard and OpenVPN need root: the helper runs them through `sudo -n` and,
when sudo asks for a password, prints the command and exits with 3, so the
supervisor asks its owner to run it. SSH and the proxies need none: the
helper gives the panes of that competition's workers the proxy variables,
with `NO_PROXY` keeping Centrum direct.

The check-in reports `tunnel_changed` when a tunnel is assigned to the
supervisor, changed, or taken away, from the tunnel IDs and `updated_at` in
`agents.checkin_state` ([Check-ins](/agents/supervisor/#check-ins)), and
`vpn up` then connects what is new or changed and takes down the rest.

An agent's challenge says `behind_tunnel` when its competition has any tunnel,
so an agent that can't reach a host says so instead of concluding the service
is down.

## Testing

`backend/internal/tunnel/` tests each driver against an in-process far end
(`tunnel/tunneltest`): a WireGuard peer on its own userspace stack over
loopback UDP, with an HTTP server and a DNS server that only the tunnel
reaches; an SSH jump host, with a wrong pinned key refused; SOCKS5 and HTTP
`CONNECT` proxies with and without credentials. `TestServerTunnel` in
`backend/internal/integration/` creates a competition whose fake CTFd listens
only on the peer's network and imports it through the tunnel.
`backend/internal/agent/agentsmd/helper_vpn_test.go` runs the helper's `vpn`
commands and `fleet up` with fake `sudo`, `wg-quick`, `openvpn` and `ssh` on
`PATH`, and checks the commands, the file modes and that no secret is
printed.

The OpenVPN client is tested against real OpenVPN 2.7 servers in Docker:
`mise run test:openvpn` (`scripts/openvpn-interop/run.sh`) runs five
profiles, from an HTB-like UDP server with `tls-auth`, AES-CBC and
`comp-lzo` to a server that renegotiates every 60 seconds during a 3-minute
transfer, and opens the server's tunnel driver through three of them
(`TestOpenVPNInterop`). It takes minutes and needs Docker, so `mise run test`
skips it; run it after a change to `tunnel/openvpn`. The real server never
compresses, so the LZO decompressor is checked only against liblzo2's test
vectors.
