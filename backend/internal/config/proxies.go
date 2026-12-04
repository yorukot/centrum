package config

import (
	"fmt"
	"net/netip"
	"strings"
)

// PrivateRanges is what the "private" shorthand of CENTRUM_TRUSTED_PROXIES
// expands to: loopback, RFC 1918 private IPv4, and IPv6 unique local
// addresses. Container networks (the Compose default network) use these.
var PrivateRanges = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
}

// ParseTrustedProxies parses a comma-separated list of CIDR prefixes
// (10.0.0.0/8, fd00::/8), single addresses (192.0.2.7) and the shorthands
// "private" (PrivateRanges) and "none" (adds nothing: an explicit way to trust
// nobody where an empty value means "use the default", as in compose.yaml).
// Whitespace and empty items are ignored.
func ParseTrustedProxies(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		switch {
		case item == "", strings.EqualFold(item, "none"):
			continue
		case strings.EqualFold(item, "private"):
			out = append(out, PrivateRanges...)
		case strings.Contains(item, "/"):
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, fmt.Errorf("%q is not a CIDR prefix", item)
			}
			if p.Addr().Is4In6() && p.Bits() >= 96 { // ::ffff:10.0.0.0/104 -> 10.0.0.0/8
				p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
			}
			out = append(out, p.Masked())
		default:
			a, err := netip.ParseAddr(item)
			if err != nil || a.Zone() != "" {
				return nil, fmt.Errorf("%q is not an IP address, a CIDR prefix or \"private\"", item)
			}
			a = a.Unmap()
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	return out, nil
}
