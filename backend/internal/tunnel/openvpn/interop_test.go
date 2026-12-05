package openvpn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/tun/netstack"
)

// TestInterop runs the client against the real OpenVPN servers that
// scripts/openvpn-interop/run.sh starts in Docker (mise run test:openvpn),
// and fetches HTTP through each tunnel with a gVisor network stack.
func TestInterop(t *testing.T) {
	if os.Getenv("CENTRUM_OPENVPN_INTEROP") != "1" {
		t.Skip("needs the servers of scripts/openvpn-interop/run.sh: mise run test:openvpn")
	}
	dir := os.Getenv("CENTRUM_OPENVPN_INTEROP_DIR")
	container := os.Getenv("CENTRUM_OPENVPN_INTEROP_CONTAINER")

	t.Run("htb", func(t *testing.T) {
		t.Parallel()
		s, tnet := dialProfile(t, dir, "htb.ovpn", "", "", func(cfg *Config) { cfg.legacyKeys = true })
		in := s.Info()
		if want := []netip.Prefix{netip.MustParsePrefix("10.8.1.6/32")}; !slices.Equal(in.Addresses, want) {
			t.Errorf("addresses %v, want %v (net30)", in.Addresses, want)
		}
		if !slices.Contains(in.Routes, netip.MustParsePrefix("10.8.1.1/32")) {
			t.Errorf("routes %v lack the server's 10.8.1.1/32", in.Routes)
		}
		checkConn(t, s, "AES-128-CBC", false, compLZO)
		fetchIndex(t, tnet, "10.8.1.1")
		fetchBig(t, tnet, "10.8.1.1")
	})

	t.Run("modern", func(t *testing.T) {
		t.Parallel()
		s, tnet := dialProfile(t, dir, "modern.ovpn", "", "", nil)
		in := s.Info()
		if want := []netip.Prefix{netip.MustParsePrefix("10.8.2.50/24")}; !slices.Equal(in.Addresses, want) {
			t.Errorf("addresses %v, want %v", in.Addresses, want)
		}
		if !slices.Contains(in.Routes, netip.MustParsePrefix("192.0.2.0/24")) {
			t.Errorf("routes %v lack the pushed 192.0.2.0/24", in.Routes)
		}
		if !slices.Equal(in.DNS, []netip.Addr{netip.MustParseAddr("10.8.2.1")}) {
			t.Errorf("DNS %v, want the pushed 10.8.2.1", in.DNS)
		}
		c := checkConn(t, s, "AES-256-GCM", true, compNone)
		if c.peerID < 0 {
			t.Error("the server pushed no peer-id")
		}
		fetchBig(t, tnet, "10.8.2.1")
		// keepalive 2 10: the server's pings arrive and are recognized.
		time.Sleep(5 * time.Second)
		if s.pings.Load() == 0 {
			t.Error("no keepalive ping from the server was recognized")
		}

		t.Run("chacha", func(t *testing.T) {
			s, tnet := dialProfile(t, dir, "modern-chacha.ovpn", "", "", nil)
			checkConn(t, s, "CHACHA20-POLY1305", true, compNone)
			fetchBig(t, tnet, "10.8.2.1")
			s.Close()
		})

		t.Run("reconnect", func(t *testing.T) {
			// The server restarts without telling the client, which notices
			// after ping-restart (10 seconds) and reconnects to the same
			// address.
			old := s.current()
			if out, err := exec.Command("docker", "exec", container, "pkill", "-f", "modern.conf").CombinedOutput(); err != nil {
				t.Fatalf("killing the server: %v: %s", err, out)
			}
			deadline := time.Now().Add(60 * time.Second)
			for c := s.current(); c == nil || c == old; c = s.current() {
				if time.Now().After(deadline) {
					t.Fatal("no reconnect within 60 seconds")
				}
				time.Sleep(200 * time.Millisecond)
			}
			if !slices.Equal(s.Info().Addresses, in.Addresses) {
				t.Errorf("Info changed to %v", s.Info().Addresses)
			}
			fetchIndex(t, tnet, "10.8.2.1")
		})
	})

	t.Run("tcp", func(t *testing.T) {
		t.Parallel()
		s, tnet := dialProfile(t, dir, "tcp.ovpn", "", "", nil)
		checkConn(t, s, "AES-256-GCM", true, compStub)
		fetchBig(t, tnet, "10.8.3.1")
	})

	t.Run("userpass", func(t *testing.T) {
		t.Parallel()
		s, tnet := dialProfile(t, dir, "userpass.ovpn", "centrum", "interop-pass", nil)
		checkConn(t, s, "AES-256-GCM", true, compNone)
		fetchIndex(t, tnet, "10.8.4.1")
		token := func() string {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.token
		}
		first := token()
		if first == "" {
			t.Error("the server's auth-token was not kept")
		}

		text, err := os.ReadFile(filepath.Join(dir, "userpass.ovpn"))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := Parse(string(text), "centrum", "wrong")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		var d net.Dialer
		_, err = Dial(ctx, cfg, d.DialContext, nil)
		if _, ok := errors.AsType[*authError](err); !ok {
			t.Errorf("Dial with a wrong password: %v, want AUTH_FAILED", err)
		}

		// reneg-sec 60: the renegotiation authenticates with the token, and
		// the server renews it.
		c := s.current()
		for deadline := time.Now().Add(100 * time.Second); s.renegotiations.Load() == 0; time.Sleep(time.Second) {
			if time.Now().After(deadline) {
				t.Fatal("no renegotiation within 100 seconds")
			}
		}
		fetchIndex(t, tnet, "10.8.4.1")
		if s.current() != c {
			t.Error("the session reconnected instead of renegotiating")
		}
		if token() == first {
			t.Error("the renegotiation did not renew the auth-token")
		}
	})

	t.Run("reneg", func(t *testing.T) {
		t.Parallel()
		s, tnet := dialProfile(t, dir, "reneg.ovpn", "", "", nil)
		checkConn(t, s, "AES-256-GCM", true, compNone)
		// reneg-sec 60: keep transferring for over three minutes, across at
		// least two renegotiations.
		end := time.Now().Add(190 * time.Second)
		n := 0
		for time.Now().Before(end) {
			fetchBig(t, tnet, "10.8.5.1")
			n++
		}
		if r := s.renegotiations.Load(); r < 2 {
			t.Errorf("%d renegotiations in 190 seconds, want at least 2", r)
		}
		t.Logf("%d transfers of 1 MiB across %d renegotiations", n, s.renegotiations.Load())
	})
}

// current returns the connection in use, nil while reconnecting.
func (s *Session) current() *conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

// dialProfile connects with a client configuration of run.sh, changed by
// configure when it is not nil, and bridges the session into a gVisor network
// stack with two copy goroutines.
func dialProfile(t *testing.T, dir, file, username, password string, configure func(*Config)) (*Session, *netstack.Net) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(string(text), username, password)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if configure != nil {
		configure(cfg)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	var d net.Dialer
	s, err := Dial(ctx, cfg, d.DialContext, testLogger(t))
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	in := s.Info()
	var addrs []netip.Addr
	for _, p := range in.Addresses {
		addrs = append(addrs, p.Addr())
	}
	dev, tnet, err := netstack.CreateNetTUN(addrs, in.DNS, in.MTU)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dev.Close() })
	go func() {
		buf := make([]byte, 65536)
		for {
			n, err := s.ReadPacket(buf)
			if err != nil {
				return
			}
			dev.Write([][]byte{buf[:n]}, 0) // a packet the stack refuses is dropped
		}
	}()
	go func() {
		bufs, sizes := [][]byte{make([]byte, 65536)}, []int{0}
		for {
			n, err := dev.Read(bufs, sizes, 0)
			if err != nil {
				return
			}
			for i := range n {
				if s.WritePacket(bufs[i][:sizes[i]]) != nil {
					return
				}
			}
		}
	}()
	return s, tnet
}

// testLogger logs to the test until it ends: the session's goroutines may
// outlive it briefly.
func testLogger(t *testing.T) func(string, ...any) {
	var mu sync.Mutex
	done := false
	t.Cleanup(func() {
		mu.Lock()
		done = true
		mu.Unlock()
	})
	return func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		if !done {
			t.Logf(format, args...)
		}
	}
}

func checkConn(t *testing.T, s *Session, cipher string, ekm bool, comp compression) *conn {
	t.Helper()
	c := s.current()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cipher != cipher || c.ekm != ekm || c.comp != comp {
		t.Errorf("cipher %s, tls-ekm %v, compression %d; want %s, %v, %d", c.cipher, c.ekm, c.comp, cipher, ekm, comp)
	}
	return c
}

func get(t *testing.T, tnet *netstack.Net, url string) []byte {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DialContext: tnet.DialContext}, Timeout: 30 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d, %v", url, resp.StatusCode, err)
	}
	return body
}

func fetchIndex(t *testing.T, tnet *netstack.Net, host string) {
	t.Helper()
	if body := string(get(t, tnet, "http://"+host+"/index.html")); body != "centrum interop\n" {
		t.Fatalf("index.html is %q", body)
	}
}

func fetchBig(t *testing.T, tnet *netstack.Net, host string) {
	t.Helper()
	want := strings.TrimSpace(string(get(t, tnet, "http://"+host+"/big.sha256")))
	sum := sha256.Sum256(get(t, tnet, "http://"+host+"/big.bin"))
	if got := hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("big.bin has SHA-256 %s, want %s", got, want)
	}
}
