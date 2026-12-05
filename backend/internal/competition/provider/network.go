package provider

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// Network is the outbound address policy of provider HTTP clients: the guard
// against server-side request forgery through provider URLs. It is checked in
// the dialer's Control hook, i.e. on the resolved IP address of every
// connection (redirects included) right before connecting, so DNS rebinding
// cannot bypass it.
//
// The zero value blocks every non-public address.
type Network struct {
	// AllowPrivate disables the check (CENTRUM_PROVIDER_ALLOW_PRIVATE), for a
	// CTFd on the LAN or on the same host.
	AllowPrivate bool
	// Allowed are reachable even though they are not public
	// (CENTRUM_PROVIDER_ALLOWED_NETWORKS).
	Allowed []netip.Prefix
}

// ErrBlockedAddress is wrapped by dial errors for refused addresses.
var ErrBlockedAddress = errors.New("the provider address is not public (loopback, private, link-local or reserved); " +
	"set CENTRUM_PROVIDER_ALLOW_PRIVATE=true or CENTRUM_PROVIDER_ALLOWED_NETWORKS to allow it")

// nonPublic are the reserved ranges netip's predicates do not cover.
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),      // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),  // carrier-grade NAT (RFC 6598)
	netip.MustParsePrefix("192.0.0.0/24"),   // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),  // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),    // reserved, including broadcast
	netip.MustParsePrefix("64:ff9b:1::/48"), // local-use NAT64
	netip.MustParsePrefix("100::/64"),       // discard-only
	netip.MustParsePrefix("2001:db8::/32"),  // documentation
	netip.MustParsePrefix("fec0::/10"),      // deprecated site-local
	netip.MustParsePrefix("2002::/16"),      // 6to4: may embed any IPv4 address
	netip.MustParsePrefix("2001::/32"),      // Teredo: may embed any IPv4 address
	netip.MustParsePrefix("::/96"),          // IPv4-compatible (deprecated)
	netip.MustParsePrefix("255.255.255.255/32"),
}

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// IsPublic reports whether ip is a globally routable unicast address.
func IsPublic(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if !ip.IsValid() {
		return false
	}
	if nat64.Contains(ip) { // 64:ff9b::a.b.c.d reaches a.b.c.d
		b := ip.As16()
		return IsPublic(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// Check returns an error wrapping ErrBlockedAddress when ip may not be dialled.
func (n Network) Check(ip netip.Addr) error {
	if n.AllowPrivate {
		return nil
	}
	ip = ip.Unmap().WithZone("")
	for _, p := range n.Allowed {
		if p.Contains(ip) {
			return nil
		}
	}
	if IsPublic(ip) {
		return nil
	}
	return ErrBlockedAddress
}

// Control is a net.Dialer Control hook enforcing Check on the address being
// connected to.
func (n Network) Control(_, address string, _ syscall.RawConn) error {
	if n.AllowPrivate {
		return nil
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		host, _, splitErr := net.SplitHostPort(address)
		if splitErr != nil {
			return fmt.Errorf("%w (%v)", ErrBlockedAddress, splitErr)
		}
		ip, perr := netip.ParseAddr(host)
		if perr != nil {
			return fmt.Errorf("%w (%v)", ErrBlockedAddress, perr)
		}
		return n.Check(ip)
	}
	return n.Check(ap.Addr())
}

// Dialer is a direct dialer whose every connection is checked by n.
func (n Network) Dialer() *net.Dialer {
	return &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: n.Control}
}

// Transport returns an HTTP transport whose every connection is checked by n,
// or opened by dial when it is set (a tunnel, which checks what it dials
// outside itself). Outbound proxies from the environment (HTTPS_PROXY) are
// not used: through a proxy the check would only see the proxy's address.
func (n Network) Transport(verifyTLS bool, responseHeaderTimeout time.Duration,
	dial func(ctx context.Context, network, address string) (net.Conn, error)) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = n.Dialer().DialContext
	if dial != nil {
		t.DialContext = dial
	}
	t.ResponseHeaderTimeout = responseHeaderTimeout
	t.MaxIdleConnsPerHost = 8
	if !verifyTLS {
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // explicit integration setting
	}
	return t
}
