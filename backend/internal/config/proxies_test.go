package config

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestParseTrustedProxies(t *testing.T) {
	got, err := ParseTrustedProxies(" 10.1.2.3/8 , 192.0.2.7,, 2001:db8::1, ::ffff:172.16.0.0/108 ")
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.0.2.7/32"),
		netip.MustParsePrefix("2001:db8::1/128"),
		netip.MustParsePrefix("172.16.0.0/12"),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	got, err = ParseTrustedProxies("PRIVATE")
	if err != nil || !slices.Equal(got, PrivateRanges) {
		t.Fatalf("private: %v, %v", got, err)
	}
	if got, err := ParseTrustedProxies("None"); err != nil || len(got) != 0 {
		t.Fatalf("none: %v, %v", got, err)
	}
	if got, err := ParseTrustedProxies(""); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v, %v", got, err)
	}
	for _, bad := range []string{"10.0.0.0/33", "example.com", "fe80::1%eth0", "10.0.0.1/abc", "private,nope"} {
		if _, err := ParseTrustedProxies(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestGravatarAndTrustedProxiesFromEnv(t *testing.T) {
	c, err := FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Gravatar || len(c.TrustedProxies) != 0 {
		t.Fatalf("defaults: gravatar=%v trusted=%v", c.Gravatar, c.TrustedProxies)
	}
	c, err = FromLookup(lookup(map[string]string{
		"DATABASE_URL": "postgres://x", "CENTRUM_GRAVATAR": "false", "CENTRUM_TRUSTED_PROXIES": "private",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Gravatar || !slices.Equal(c.TrustedProxies, PrivateRanges) {
		t.Fatalf("overrides: gravatar=%v trusted=%v", c.Gravatar, c.TrustedProxies)
	}
	_, err = FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x", "CENTRUM_TRUSTED_PROXIES": "10.0.0.0/99"}))
	if err == nil || !strings.Contains(err.Error(), "CENTRUM_TRUSTED_PROXIES") {
		t.Fatalf("invalid CIDR: %v", err)
	}
	_, err = FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x", "CENTRUM_GRAVATAR": "sometimes"}))
	if err == nil || !strings.Contains(err.Error(), "CENTRUM_GRAVATAR") {
		t.Fatalf("invalid bool: %v", err)
	}
}

func TestSecurityKnobsFromEnv(t *testing.T) {
	c, err := FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.ProviderAllowPrivate || len(c.ProviderAllowedNetworks) != 0 || c.AuthRateLimitIP != 10 || c.AuthRateLimitEmail != 5 || c.CookieSecure {
		t.Fatalf("defaults: %+v", c)
	}
	c, err = FromLookup(lookup(map[string]string{
		"DATABASE_URL": "postgres://x", "CENTRUM_PROVIDER_ALLOW_PRIVATE": "true",
		"CENTRUM_PROVIDER_ALLOWED_NETWORKS": "10.1.2.0/24, 192.168.1.7",
		"CENTRUM_AUTH_RATE_LIMIT_IP":        "0", "CENTRUM_AUTH_RATE_LIMIT_EMAIL": "3",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.ProviderAllowPrivate || len(c.ProviderAllowedNetworks) != 2 || c.AuthRateLimitIP != 0 || c.AuthRateLimitEmail != 3 {
		t.Fatalf("overrides: %+v", c)
	}
	_, err = FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x",
		"CENTRUM_PROVIDER_ALLOWED_NETWORKS": "nope", "CENTRUM_AUTH_RATE_LIMIT_IP": "-1", "CENTRUM_PROVIDER_ALLOW_PRIVATE": "yes please"}))
	for _, want := range []string{"CENTRUM_PROVIDER_ALLOWED_NETWORKS", "CENTRUM_AUTH_RATE_LIMIT_IP", "CENTRUM_PROVIDER_ALLOW_PRIVATE"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}

	// The Secure cookie flag follows the public URL unless set explicitly.
	for _, tc := range []struct {
		url, secure string
		want        bool
	}{
		{"https://centrum.example", "", true},
		{"HTTPS://centrum.example", "", true},
		{"http://100.64.0.11:5180", "", false},
		{"https://centrum.example", "false", false},
		{"http://localhost", "true", true},
	} {
		m := map[string]string{"DATABASE_URL": "postgres://x", "CENTRUM_PUBLIC_URL": tc.url}
		if tc.secure != "" {
			m["CENTRUM_COOKIE_SECURE"] = tc.secure
		}
		c, err := FromLookup(lookup(m))
		if err != nil || c.CookieSecure != tc.want {
			t.Errorf("%s secure=%q: CookieSecure %v, want %v (%v)", tc.url, tc.secure, c.CookieSecure, tc.want, err)
		}
	}
}
