package tunnel_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/tunnel"
)

// TestOpenVPNInterop opens the server's OpenVPN tunnel against the real
// servers that scripts/openvpn-interop/run.sh starts in Docker (mise run
// test:openvpn): the driver bridges the session into the userspace stack
// and routes per destination. The client itself is tested in
// internal/tunnel/openvpn.
func TestOpenVPNInterop(t *testing.T) {
	if os.Getenv("CENTRUM_OPENVPN_INTEROP") != "1" {
		t.Skip("needs the servers of scripts/openvpn-interop/run.sh: mise run test:openvpn")
	}
	conf := func(name string) string {
		text, err := os.ReadFile(filepath.Join(os.Getenv("CENTRUM_OPENVPN_INTEROP_DIR"), name))
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	for _, tc := range []struct{ profile, host, username, password string }{
		{"modern.ovpn", "10.8.2.1", "", ""},
		{"tcp.ovpn", "10.8.3.1", "", ""},
		{"userpass.ovpn", "10.8.4.1", "centrum", "interop-pass"},
	} {
		t.Run(strings.TrimSuffix(tc.profile, ".ovpn"), func(t *testing.T) {
			cfg := tunnel.Config{Conf: conf(tc.profile), Username: tc.username, Password: tc.password}
			tun := open(t, domain.TunnelOpenVPN, cfg, loopbackOnly)
			body, err := get(t, tun, "http://"+tc.host+"/index.html")
			if err != nil || body != "centrum interop\n" {
				t.Fatalf("index.html through the tunnel: %q, %v", body, err)
			}
			// Outside the pushed routes, the guard still applies.
			if _, err := get(t, tun, "http://10.99.0.1/"); err == nil || !strings.Contains(err.Error(), "not public") {
				t.Fatalf("a private address outside the tunnel: %v", err)
			}
			if tunnel.Down(tun) {
				t.Fatal("the tunnel is down")
			}
		})
	}

	t.Run("a refused directive", func(t *testing.T) {
		_, err := tunnel.Open(t.Context(), domain.TunnelOpenVPN, tunnel.Config{Conf: conf("modern.ovpn") + "fragment 1300\n"}, loopbackOnly)
		if err == nil || !strings.Contains(err.Error(), "the server's OpenVPN client can't use this config") {
			t.Fatalf("err = %v", err)
		}
	})
}
