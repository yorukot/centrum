package openvpn

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func prefixes(s ...string) []netip.Prefix {
	var out []netip.Prefix
	for _, p := range s {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

// split splits a PUSH_REPLY's options as the client does.
func split(reply string) []string {
	return strings.Split(strings.TrimPrefix(reply, "PUSH_REPLY,"), ",")
}

func TestParsePushNet30(t *testing.T) {
	// What an HTB-like server pushes in net30 topology.
	reply := "PUSH_REPLY,route 10.10.10.0 255.255.254.0,route 10.129.0.0 255.255.0.0,route-ipv6 dead:beef::/64,route-gateway 10.10.14.1,topology net30,ping 10,ping-restart 120,ifconfig-ipv6 dead:beef:2::1001/64 dead:beef:2::1,ifconfig 10.10.14.6 10.10.14.5,peer-id 3,cipher AES-256-CBC"
	cfg := &Config{mtu: 1500}
	p, err := parsePush(cfg, split(reply))
	if err != nil {
		t.Fatal(err)
	}
	in := p.info(cfg)
	if want := prefixes("dead:beef:2::1001/64", "10.10.14.6/32"); !slices.Equal(in.Addresses, want) {
		t.Errorf("addresses %v, want %v", in.Addresses, want)
	}
	if want := prefixes("10.10.10.0/23", "10.129.0.0/16", "dead:beef::/64", "10.10.14.5/32"); !slices.Equal(in.Routes, want) {
		t.Errorf("routes %v, want %v", in.Routes, want)
	}
	if p.cipher != "AES-256-CBC" || p.peerID != 3 || p.ping != 10*time.Second || p.pingRestart != 120*time.Second || p.ekm {
		t.Errorf("cipher %s, peer-id %d, ping %v, ping-restart %v, tls-ekm %v", p.cipher, p.peerID, p.ping, p.pingRestart, p.ekm)
	}
	if in.MTU != 1500 || in.RedirectGateway {
		t.Errorf("MTU %d, redirect-gateway %v", in.MTU, in.RedirectGateway)
	}
}

func TestParsePushSubnet(t *testing.T) {
	reply := "PUSH_REPLY,redirect-gateway def1 bypass-dhcp,dhcp-option DNS 10.8.0.1,dhcp-option DOMAIN lab,dns server 0 address 10.8.0.2 [fd00::53]:53,route 0.0.0.0 0.0.0.0 net_gateway,route 172.16.0.0 255.240.0.0,topology subnet,ifconfig 10.8.0.7 255.255.255.0,peer-id 0,cipher AES-256-GCM,key-derivation tls-ekm,auth-token SESS_ID_AT_abc,auth-token-user Y2VudHJ1bQ==,tun-mtu 1420,compress stub-v2,protocol-flags cc-exit tls-ekm dyn-tls-crypt,unknown-option 1"
	cfg := &Config{mtu: 1500, routes: prefixes("192.168.50.0/24"), dns: []netip.Addr{netip.MustParseAddr("9.9.9.9")}}
	p, err := parsePush(cfg, split(reply))
	if err != nil {
		t.Fatal(err)
	}
	in := p.info(cfg)
	if want := prefixes("10.8.0.7/24"); !slices.Equal(in.Addresses, want) {
		t.Errorf("addresses %v, want %v", in.Addresses, want)
	}
	if want := prefixes("172.16.0.0/12", "192.168.50.0/24"); !slices.Equal(in.Routes, want) {
		t.Errorf("routes %v, want %v (no net_gateway route)", in.Routes, want)
	}
	wantDNS := []netip.Addr{netip.MustParseAddr("10.8.0.1"), netip.MustParseAddr("10.8.0.2"), netip.MustParseAddr("fd00::53"), netip.MustParseAddr("9.9.9.9")}
	if !slices.Equal(in.DNS, wantDNS) {
		t.Errorf("DNS %v, want %v", in.DNS, wantDNS)
	}
	if !in.RedirectGateway || in.MTU != 1420 {
		t.Errorf("redirect-gateway %v, MTU %d", in.RedirectGateway, in.MTU)
	}
	if !p.ekm || p.authToken != "SESS_ID_AT_abc" || p.authTokenUser != "centrum" || p.comp != compStubV2 || !p.compPushed {
		t.Errorf("tls-ekm %v, token %q for %q, compression %d", p.ekm, p.authToken, p.authTokenUser, p.comp)
	}
}

func TestParsePushFilters(t *testing.T) {
	reply := split("PUSH_REPLY,route 10.1.0.0 255.255.0.0,route 10.2.0.0 255.255.0.0,redirect-gateway def1,dhcp-option DNS 10.8.0.1,ifconfig 10.8.0.7 255.255.255.0")

	// pull-filter: the first matching prefix wins.
	cfg := &Config{pullFilters: []pullFilter{{"accept", "route 10.1."}, {"ignore", "route "}, {"ignore", "redirect-gateway"}}}
	p, err := parsePush(cfg, reply)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.routes, prefixes("10.1.0.0/16")) || p.redirectGateway || len(p.dns) != 1 {
		t.Errorf("routes %v, redirect-gateway %v, DNS %v", p.routes, p.redirectGateway, p.dns)
	}

	cfg = &Config{pullFilters: []pullFilter{{"reject", "redirect-gateway"}}}
	if _, err := parsePush(cfg, reply); err == nil || !strings.Contains(err.Error(), "pull-filter rejects") {
		t.Errorf("pull-filter reject: %v", err)
	}

	// route-nopull keeps the address but drops the routes and DNS.
	cfg = &Config{routeNoPull: true}
	if p, err = parsePush(cfg, reply); err != nil {
		t.Fatal(err)
	}
	if len(p.routes) != 0 || p.redirectGateway || len(p.dns) != 0 || len(p.addresses) != 1 {
		t.Errorf("route-nopull kept routes %v, redirect-gateway %v, DNS %v", p.routes, p.redirectGateway, p.dns)
	}
}

func TestParsePushRejects(t *testing.T) {
	tests := map[string]string{
		"no ifconfig":   "PUSH_REPLY,route 10.1.0.0 255.255.0.0,ping 10",
		"IPv6 ifconfig": "PUSH_REPLY,ifconfig fd00::2 fd00::1",
		"bad netmask":   "PUSH_REPLY,topology subnet,ifconfig 10.8.0.2 10.8.0.1",
		"bad ping":      "PUSH_REPLY,ifconfig 10.8.0.2 10.8.0.1,ping soon",
		"compress lz4":  "PUSH_REPLY,ifconfig 10.8.0.2 10.8.0.1,compress lz4",
	}
	for name, reply := range tests {
		if _, err := parsePush(&Config{}, split(reply)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
