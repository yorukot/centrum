package openvpn

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Info is what the server assigned: the tunnel's addresses, the networks
// behind it, and its DNS servers.
type Info struct {
	// Addresses are this end's addresses, with the prefix of the tunnel's
	// subnet in subnet topology, or /32 in point-to-point topology.
	Addresses []netip.Prefix
	// Routes are the networks the server routes through the tunnel,
	// including the server's end of a point-to-point link.
	Routes []netip.Prefix
	// RedirectGateway is set when everything should go through the tunnel.
	RedirectGateway bool
	DNS             []netip.Addr
	MTU             int
}

// pushed holds the pushed options this client uses.
type pushed struct {
	addresses       []netip.Prefix
	routes          []netip.Prefix
	redirectGateway bool
	dns             []netip.Addr

	cipher        string
	peerID        int // -1 when none was pushed
	ping          time.Duration
	pingRestart   time.Duration
	authToken     string
	authTokenUser string
	mtu           int
	ekm           bool
	comp          compression
	compPushed    bool

	ifconfig []string
	topology string
}

// parsePush reads the options of one or more PUSH_REPLY messages, after the
// configuration's pull-filter and route-nopull.
func parsePush(cfg *Config, options []string) (*pushed, error) {
	p := &pushed{peerID: -1}
	for _, opt := range options {
		opt = strings.TrimSpace(opt)
		if opt == "" {
			continue
		}
		accept := true
		for _, f := range cfg.pullFilters {
			if strings.HasPrefix(opt, f.prefix) {
				if f.action == "reject" {
					return nil, fmt.Errorf("pull-filter rejects the pushed option %q", opt)
				}
				accept = f.action == "accept"
				break
			}
		}
		if !accept {
			continue
		}
		args, err := tokenize(opt)
		if err != nil || len(args) == 0 {
			continue
		}
		name := args[0]
		if cfg.routeNoPull && slices.Contains([]string{"route", "route-ipv6", "redirect-gateway", "dhcp-option", "dns"}, name) {
			continue
		}
		if err := p.apply(name, args[1:]); err != nil {
			return nil, fmt.Errorf("pushed %s: %w", name, err)
		}
	}
	if len(p.ifconfig) == 2 {
		local, err1 := netip.ParseAddr(p.ifconfig[0])
		second, err2 := netip.ParseAddr(p.ifconfig[1])
		if err1 != nil || err2 != nil || !local.Is4() || !second.Is4() {
			return nil, fmt.Errorf("pushed ifconfig %s is not two IPv4 addresses", strings.Join(p.ifconfig, " "))
		}
		bits, isMask := maskBits(second)
		if p.topology == "subnet" || (p.topology == "" && isMask) {
			if !isMask {
				return nil, fmt.Errorf("pushed ifconfig %s has a bad netmask", strings.Join(p.ifconfig, " "))
			}
			p.addresses = append(p.addresses, netip.PrefixFrom(local, bits))
		} else {
			p.addresses = append(p.addresses, netip.PrefixFrom(local, 32))
			p.routes = append(p.routes, netip.PrefixFrom(second, 32))
		}
	}
	if len(p.addresses) == 0 {
		return nil, errors.New("the server pushed no ifconfig")
	}
	return p, nil
}

// apply sets one option, pushed or from the configuration. It skips what it
// can't read, as OpenVPN skips options it doesn't know.
func (p *pushed) apply(name string, args []string) error {
	switch name {
	case "ifconfig":
		if len(args) >= 2 {
			p.ifconfig = args[:2]
		}
	case "ifconfig-ipv6":
		if len(args) >= 1 {
			if pfx, err := netip.ParsePrefix(args[0]); err == nil {
				p.addresses = append(p.addresses, pfx)
			}
		}
	case "topology":
		if len(args) == 1 {
			p.topology = args[0]
		}
	case "route":
		if pfx, ok := parseRoute(args); ok {
			p.routes = append(p.routes, pfx)
		}
	case "route-ipv6":
		if len(args) >= 1 {
			if pfx, err := netip.ParsePrefix(args[0]); err == nil && (len(args) < 2 || args[1] != "net_gateway") {
				p.routes = append(p.routes, pfx.Masked())
			}
		}
	case "redirect-gateway":
		p.redirectGateway = true
	case "dhcp-option":
		if len(args) == 2 && (args[0] == "DNS" || args[0] == "DNS6") {
			if a, err := netip.ParseAddr(args[1]); err == nil {
				p.dns = append(p.dns, a)
			}
		}
	case "dns":
		// dns server <n> address <addr[:port]>...
		if len(args) >= 4 && args[0] == "server" && args[2] == "address" {
			for _, s := range args[3:] {
				if a, err := netip.ParseAddr(s); err == nil {
					p.dns = append(p.dns, a)
				} else if ap, err := netip.ParseAddrPort(s); err == nil {
					p.dns = append(p.dns, ap.Addr())
				}
			}
		}
	case "cipher":
		if len(args) == 1 {
			p.cipher = strings.ToUpper(args[0])
		}
	case "peer-id":
		if len(args) == 1 {
			if n, err := strconv.Atoi(args[0]); err == nil && n >= 0 && n < 1<<24 {
				p.peerID = n
			}
		}
	case "ping":
		return setSeconds(&p.ping, args)
	case "ping-restart":
		return setSeconds(&p.pingRestart, args)
	case "auth-token":
		if len(args) == 1 {
			p.authToken = args[0]
		}
	case "auth-token-user":
		if len(args) == 1 {
			if b, err := base64.StdEncoding.DecodeString(args[0]); err == nil {
				p.authTokenUser = string(b)
			}
		}
	case "tun-mtu":
		if len(args) >= 1 {
			if n, err := strconv.Atoi(args[0]); err == nil && n >= 576 && n <= 65535 {
				p.mtu = n
			}
		}
	case "key-derivation":
		p.ekm = len(args) == 1 && args[0] == "tls-ekm"
	case "protocol-flags":
		p.ekm = slices.Contains(args, "tls-ekm")
	case "comp-lzo":
		p.comp, p.compPushed = compLZO, true
	case "compress":
		c, err := parseCompress(args)
		if err != nil {
			return err
		}
		p.comp, p.compPushed = c, true
	}
	return nil
}

// parseRoute reads route network [netmask [gateway [metric]]]. A route through
// net_gateway goes around the tunnel, so it is not one of the tunnel's.
func parseRoute(args []string) (netip.Prefix, bool) {
	if len(args) == 0 {
		return netip.Prefix{}, false
	}
	addr, err := netip.ParseAddr(args[0])
	if err != nil || !addr.Is4() {
		return netip.Prefix{}, false
	}
	bits := 32
	if len(args) >= 2 && args[1] != "default" {
		mask, err := netip.ParseAddr(args[1])
		if err != nil {
			return netip.Prefix{}, false
		}
		var ok bool
		if bits, ok = maskBits(mask); !ok {
			return netip.Prefix{}, false
		}
	}
	if len(args) >= 3 && args[2] == "net_gateway" {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(addr, bits).Masked(), true
}

// maskBits returns the prefix length of an IPv4 netmask such as
// 255.255.255.0, and false when the address is not a netmask.
func maskBits(mask netip.Addr) (int, bool) {
	if !mask.Is4() {
		return 0, false
	}
	b := mask.As4()
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	ones := 0
	for v&0x80000000 != 0 {
		ones++
		v <<= 1
	}
	return ones, v == 0
}

// info combines what the server pushed with the configuration's own routes
// and DNS servers.
func (p *pushed) info(cfg *Config) Info {
	in := Info{
		Addresses:       p.addresses,
		Routes:          append(slices.Clone(p.routes), cfg.routes...),
		RedirectGateway: p.redirectGateway || cfg.redirectGateway,
		DNS:             append(slices.Clone(p.dns), cfg.dns...),
		MTU:             cfg.mtu,
	}
	if p.mtu != 0 {
		in.MTU = p.mtu
	}
	return in
}
