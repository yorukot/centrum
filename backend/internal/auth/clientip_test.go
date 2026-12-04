package auth

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/yorukot/centrum/backend/internal/config"
)

func TestClientIP(t *testing.T) {
	compose, err := config.ParseTrustedProxies("private")
	if err != nil {
		t.Fatal(err)
	}
	caddy, err := config.ParseTrustedProxies("172.18.0.0/16, 2001:db8:ffff::7")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		remote  string
		xff     []string
		trusted []netip.Prefix
		want    string
	}{
		{"no proxies trusted: peer", "203.0.113.9:5000", []string{"198.51.100.1"}, nil, "203.0.113.9"},
		{"untrusted peer: XFF ignored", "203.0.113.9:5000", []string{"198.51.100.1"}, caddy, "203.0.113.9"},
		{"trusted peer, no XFF: peer", "172.18.0.5:41000", nil, caddy, "172.18.0.5"},
		{"trusted peer: XFF client", "172.18.0.5:41000", []string{"198.51.100.1"}, caddy, "198.51.100.1"},
		{"right-most untrusted wins over spoofed left entries", "172.18.0.5:41000",
			[]string{"1.1.1.1, 9.9.9.9, 198.51.100.1"}, caddy, "198.51.100.1"},
		{"trusted hops are skipped", "172.18.0.5:41000",
			[]string{"1.1.1.1, 198.51.100.1, 172.18.0.9"}, caddy, "198.51.100.1"},
		{"several header lines are one list", "172.18.0.5:41000",
			[]string{"1.1.1.1", "198.51.100.1, 172.18.0.9"}, caddy, "198.51.100.1"},
		{"all entries trusted: left-most", "172.18.0.5:41000", []string{"192.168.1.50"}, compose, "192.168.1.50"},
		{"ports and IPv6 brackets", "[2001:db8:ffff::7]:443", []string{"[2001:db8::42]:51000"}, caddy, "2001:db8::42"},
		{"IPv4 with port in XFF", "172.18.0.5:41000", []string{"198.51.100.1:8443"}, caddy, "198.51.100.1"},
		{"IPv4-mapped IPv6 peer is trusted as IPv4", "[::ffff:172.18.0.5]:41000", []string{"198.51.100.1"}, caddy, "198.51.100.1"},
		{"malformed right-most entry: peer", "172.18.0.5:41000", []string{"198.51.100.1, unknown"}, caddy, "172.18.0.5"},
		{"malformed entry behind the client is never reached", "172.18.0.5:41000",
			[]string{"garbage, 198.51.100.1"}, caddy, "198.51.100.1"},
		{"malformed entry between trusted hops: peer", "172.18.0.5:41000",
			[]string{"198.51.100.1, _hidden, 172.18.0.9"}, caddy, "172.18.0.5"},
		{"empty entries are malformed", "172.18.0.5:41000", []string{"198.51.100.1,,"}, caddy, "172.18.0.5"},
		{"empty header value", "172.18.0.5:41000", []string{""}, caddy, "172.18.0.5"},
		{"unparsable RemoteAddr is kept", "not-an-address", []string{"198.51.100.1"}, caddy, "not-an-address"},
		{"over-long entry is malformed", "172.18.0.5:41000",
			[]string{"198.51.100.1, " + string(make([]byte, 100))}, caddy, "172.18.0.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
			r.RemoteAddr = tc.remote
			for _, v := range tc.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := clientIP(r, tc.trusted); got != tc.want {
				t.Errorf("clientIP = %q, want %q", got, tc.want)
			}
		})
	}
}
