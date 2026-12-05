package tunnel

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/httpapi"
)

// WireGuard takes a wg-quick .conf. The server runs it with wireguard-go on
// a userspace stack; agent machines run it with wg-quick, as root, which is
// why its hooks (PreUp, PostUp, PreDown, PostDown) are refused.

// wgConfig is a parsed wg-quick .conf.
type wgConfig struct {
	privateKey []byte
	addresses  []netip.Prefix
	dns        []netip.Addr
	mtu        int
	peers      []wgPeer
}

type wgPeer struct {
	publicKey, presharedKey []byte
	allowedIPs              []netip.Prefix
	endpoint                string // host:port
	keepalive               int
}

// wgDefaultMTU is wg-quick's default for an IPv4 endpoint (1500 - 80).
const wgDefaultMTU = 1420

// wgHooks run commands as root under wg-quick.
var wgHooks = map[string]bool{"preup": true, "postup": true, "predown": true, "postdown": true}

// parseWireGuard parses a .conf; each problem is one message.
func parseWireGuard(text string) (wgConfig, []string) {
	var c wgConfig
	var problems []string
	bad := func(line int, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("line %d: ", line)+fmt.Sprintf(format, args...))
	}
	section := ""
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			switch strings.ToLower(line) {
			case "[interface]":
				section = "interface"
			case "[peer]":
				section = "peer"
				c.peers = append(c.peers, wgPeer{})
			default:
				bad(n, "unknown section %s", line)
				section = "?"
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			bad(n, "expected Key = Value")
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		lower := strings.ToLower(key)
		if wgHooks[lower] {
			bad(n, "%s is refused: wg-quick runs it as root", key)
			continue
		}
		switch section {
		case "interface":
			switch lower {
			case "privatekey":
				if c.privateKey = wgKey(value); c.privateKey == nil {
					bad(n, "PrivateKey is not a WireGuard key")
				}
			case "address":
				for _, a := range list(value) {
					p, err := netip.ParsePrefix(a)
					if err != nil {
						ip, ipErr := netip.ParseAddr(a)
						if ipErr != nil {
							bad(n, "Address %q is not an IP address", a)
							continue
						}
						p = netip.PrefixFrom(ip, ip.BitLen())
					}
					c.addresses = append(c.addresses, p)
				}
			case "dns":
				for _, a := range list(value) {
					if ip, err := netip.ParseAddr(a); err == nil {
						c.dns = append(c.dns, ip)
					} // anything else is a search domain
				}
			case "mtu":
				m, err := strconv.Atoi(value)
				if err != nil || m < 576 || m > 9000 {
					bad(n, "MTU must be a number between 576 and 9000")
				}
				c.mtu = m
			case "listenport", "fwmark", "table", "saveconfig":
				// The server picks its own port and touches no routes.
			default:
				bad(n, "unknown key %s in [Interface]", key)
			}
		case "peer":
			p := &c.peers[len(c.peers)-1]
			switch lower {
			case "publickey":
				if p.publicKey = wgKey(value); p.publicKey == nil {
					bad(n, "PublicKey is not a WireGuard key")
				}
			case "presharedkey":
				if p.presharedKey = wgKey(value); p.presharedKey == nil {
					bad(n, "PresharedKey is not a WireGuard key")
				}
			case "allowedips":
				for _, a := range list(value) {
					pr, err := netip.ParsePrefix(a)
					if err != nil {
						bad(n, "AllowedIPs %q is not a network", a)
						continue
					}
					p.allowedIPs = append(p.allowedIPs, pr.Masked())
				}
			case "endpoint":
				if _, _, ok := hostPort(value); !ok {
					bad(n, "Endpoint must be host:port")
				}
				p.endpoint = value
			case "persistentkeepalive":
				if value == "off" {
					continue
				}
				k, err := strconv.Atoi(value)
				if err != nil || k < 0 || k > 65535 {
					bad(n, "PersistentKeepalive must be a number of seconds")
				}
				p.keepalive = k
			default:
				bad(n, "unknown key %s in [Peer]", key)
			}
		case "":
			bad(n, "%s is outside [Interface] and [Peer]", key)
		}
	}
	if c.privateKey == nil {
		problems = append(problems, "[Interface] needs a PrivateKey")
	}
	if len(c.addresses) == 0 {
		problems = append(problems, "[Interface] needs an Address")
	}
	if len(c.peers) == 0 {
		problems = append(problems, "needs a [Peer]")
	}
	for i, p := range c.peers {
		if p.publicKey == nil {
			problems = append(problems, fmt.Sprintf("peer %d needs a PublicKey", i+1))
		}
		if p.endpoint == "" {
			problems = append(problems, fmt.Sprintf("peer %d needs an Endpoint: Centrum connects to it, it never listens", i+1))
		}
	}
	return c, problems
}

// wgKey decodes a base64 WireGuard key (nil unless 32 bytes).
func wgKey(s string) []byte {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 32 {
		return nil
	}
	return b
}

// list splits a comma-separated value.
func list(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func validateWireGuard(v *httpapi.Validator, prefix string, cfg Config) api.TunnelSummary {
	s := emptySummary()
	if strings.TrimSpace(cfg.Conf) == "" {
		v.Add(prefix+"conf", "is required")
		return s
	}
	c, problems := parseWireGuard(cfg.Conf)
	for _, p := range problems {
		v.Add(prefix+"conf", p)
	}
	if len(problems) > 0 {
		return s
	}
	s.Endpoint = c.peers[0].endpoint
	for _, a := range c.addresses {
		s.Addresses = append(s.Addresses, a.String())
	}
	for _, p := range c.peers {
		for _, r := range p.allowedIPs {
			s.Routes = append(s.Routes, r.String())
		}
	}
	for _, d := range c.dns {
		s.DNS = append(s.DNS, d.String())
	}
	return s
}

// handshakeTimeout bounds the wait for the first handshake: wireguard-go
// retries every 5 seconds.
const handshakeTimeout = 12 * time.Second

// openWireGuard runs the .conf with wireguard-go on a userspace stack and
// waits for a peer's first handshake.
func openWireGuard(ctx context.Context, cfg Config, guard provider.Network) (Tunnel, error) {
	c, problems := parseWireGuard(cfg.Conf)
	if len(problems) > 0 {
		return nil, fmt.Errorf("invalid config: %s", problems[0])
	}
	// The endpoints go through the guard here: the UDP socket has no
	// Control hook. Roaming is off below, so a peer can't move them.
	endpoints := make([]netip.AddrPort, len(c.peers))
	var routes []netip.Prefix
	for i, p := range c.peers {
		ap, err := resolveEndpoint(ctx, p.endpoint, guard)
		if err != nil {
			return nil, err
		}
		endpoints[i] = ap
		routes = append(routes, p.allowedIPs...)
	}
	addrs := make([]netip.Addr, len(c.addresses))
	for i, a := range c.addresses {
		addrs[i] = a.Addr()
	}
	mtu := c.mtu
	if mtu == 0 {
		mtu = wgDefaultMTU
	}
	dev, t, err := newStack(addrs, c.dns, mtu, routes, guard)
	if err != nil {
		return nil, err
	}
	wg := device.NewDevice(dev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	t.close = wg.Close
	wg.DisableSomeRoamingForBrokenMobileSemantics()
	var ipc strings.Builder
	fmt.Fprintf(&ipc, "private_key=%s\n", hex.EncodeToString(c.privateKey))
	for i, p := range c.peers {
		fmt.Fprintf(&ipc, "public_key=%s\nendpoint=%s\n", hex.EncodeToString(p.publicKey), endpoints[i])
		if p.presharedKey != nil {
			fmt.Fprintf(&ipc, "preshared_key=%s\n", hex.EncodeToString(p.presharedKey))
		}
		if p.keepalive > 0 {
			fmt.Fprintf(&ipc, "persistent_keepalive_interval=%d\n", p.keepalive)
		}
		for _, r := range p.allowedIPs {
			fmt.Fprintf(&ipc, "allowed_ip=%s\n", r)
		}
	}
	if err := wg.IpcSet(ipc.String()); err != nil {
		wg.Close()
		return nil, err
	}
	if err := wg.Up(); err != nil {
		wg.Close()
		return nil, err
	}
	for _, p := range c.peers {
		if peer := wg.LookupPeer(device.NoisePublicKey(p.publicKey)); peer != nil {
			peer.SendKeepalive() // starts the handshake
		}
	}
	if err := awaitHandshake(ctx, wg); err != nil {
		wg.Close()
		return nil, err
	}
	return t, nil
}

// resolveEndpoint resolves a peer's host:port to the first address the guard
// allows.
func resolveEndpoint(ctx context.Context, endpoint string, guard provider.Network) (netip.AddrPort, error) {
	host, port, _ := hostPort(endpoint)
	n, _ := strconv.Atoi(port)
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return netip.AddrPort{}, unreachable(err, "cannot resolve the endpoint %s", host)
	}
	var blocked error
	for _, ip := range ips {
		if blocked = guard.Check(ip); blocked == nil {
			return netip.AddrPortFrom(ip.Unmap(), uint16(n)), nil
		}
	}
	return netip.AddrPort{}, unreachable(blocked, "the endpoint %s: %v", host, provider.ErrBlockedAddress)
}

// awaitHandshake waits until a peer has completed a handshake.
func awaitHandshake(ctx context.Context, wg *device.Device) error {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		state, err := wg.IpcGet()
		if err != nil {
			return err
		}
		for _, line := range strings.Split(state, "\n") {
			if v, ok := strings.CutPrefix(line, "last_handshake_time_sec="); ok && v != "0" {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return unreachable(ctx.Err(), "handshake did not complete")
		case <-tick.C:
		}
	}
}
