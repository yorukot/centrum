package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// clientIP returns the address recorded for a new session.
//
// Without trusted proxies it is the TCP peer (r.RemoteAddr). When the peer is
// in trusted (CENTRUM_TRUSTED_PROXIES), X-Forwarded-For is read from the right:
// every hop appends the address it received the request from, so the
// right-most address that is not itself a trusted proxy is the client. The
// entries to its left were supplied by the client and are never believed. If
// every entry is trusted, the left-most one is returned (a client on a
// trusted network). A malformed entry stops the walk: the peer address is
// returned, because nothing beyond it can be attributed to a trusted hop.
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	peer, ok := parseHostAddr(r.RemoteAddr)
	if !ok {
		return truncate(r.RemoteAddr, 64)
	}
	if !isTrusted(peer, trusted) {
		return peer.String()
	}
	hops := forwardedFor(r.Header)
	if len(hops) == 0 {
		return peer.String()
	}
	var last netip.Addr
	for i := len(hops) - 1; i >= 0; i-- {
		a, ok := parseHostAddr(hops[i])
		if !ok {
			return peer.String()
		}
		if !isTrusted(a, trusted) {
			return a.String()
		}
		last = a
	}
	return last.String()
}

// forwardedFor returns the X-Forwarded-For entries of every header line, in order.
func forwardedFor(h http.Header) []string {
	var out []string
	for _, line := range h.Values("X-Forwarded-For") {
		for _, item := range strings.Split(line, ",") {
			out = append(out, strings.TrimSpace(item))
		}
	}
	return out
}

// parseHostAddr parses "1.2.3.4", "1.2.3.4:5678", "2001:db8::1" or
// "[2001:db8::1]:443". Zones are dropped and IPv4-mapped IPv6 addresses are
// unmapped.
func parseHostAddr(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return netip.Addr{}, false
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = s[1 : len(s)-1]
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		host, _, splitErr := net.SplitHostPort(s)
		if splitErr != nil {
			return netip.Addr{}, false
		}
		if a, err = netip.ParseAddr(host); err != nil {
			return netip.Addr{}, false
		}
	}
	return a.WithZone("").Unmap(), true
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
