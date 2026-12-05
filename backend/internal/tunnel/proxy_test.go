package tunnel_test

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/tunnel"
)

// splice copies both ways between a and b until either side closes.
func splice(a, b net.Conn) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(a, b); done <- struct{}{} }()
	go func() { _, _ = io.Copy(b, a); done <- struct{}{} }()
	<-done
	_ = a.Close()
	_ = b.Close()
}

// socksServer is a SOCKS5 server (RFC 1928, CONNECT only) on loopback;
// with a user it requires username/password authentication (RFC 1929).
func socksServer(t *testing.T, user, pass string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	serve := func(c net.Conn) error {
		defer c.Close()
		r := bufio.NewReader(c)
		head := make([]byte, 2)
		if _, err := io.ReadFull(r, head); err != nil {
			return err
		}
		methods := make([]byte, head[1])
		if _, err := io.ReadFull(r, methods); err != nil {
			return err
		}
		if user == "" {
			_, _ = c.Write([]byte{5, 0})
		} else {
			_, _ = c.Write([]byte{5, 2})
			ver := make([]byte, 2)
			if _, err := io.ReadFull(r, ver); err != nil {
				return err
			}
			u := make([]byte, ver[1])
			_, _ = io.ReadFull(r, u)
			n, _ := r.ReadByte()
			p := make([]byte, n)
			_, _ = io.ReadFull(r, p)
			if string(u) != user || string(p) != pass {
				_, _ = c.Write([]byte{1, 1})
				return errors.New("bad credentials")
			}
			_, _ = c.Write([]byte{1, 0})
		}
		req := make([]byte, 4)
		if _, err := io.ReadFull(r, req); err != nil {
			return err
		}
		var host string
		switch req[3] {
		case 1:
			ip := make([]byte, 4)
			_, _ = io.ReadFull(r, ip)
			host = net.IP(ip).String()
		case 3:
			n, _ := r.ReadByte()
			name := make([]byte, n)
			_, _ = io.ReadFull(r, name)
			host = string(name)
		default:
			return errors.New("unsupported address")
		}
		port := make([]byte, 2)
		_, _ = io.ReadFull(r, port)
		up, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(port)))))
		if err != nil {
			_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
			return err
		}
		_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
		splice(&readerConn{Conn: c, r: r}, up)
		return nil
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _ = serve(c) }()
		}
	}()
	return l.Addr().String()
}

type readerConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *readerConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// connectProxy is an HTTP proxy that serves CONNECT; with a user it
// requires Basic proxy authentication.
func connectProxy(t *testing.T, user, pass string) string {
	t.Helper()
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
			return
		}
		if user != "" && r.Header.Get("Proxy-Authorization") != want {
			w.Header().Set("Proxy-Authenticate", `Basic realm="ctf"`)
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		up, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		c, buf, err := http.NewResponseController(w).Hijack()
		if err != nil {
			_ = up.Close()
			return
		}
		_, _ = c.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
		splice(&readerConn{Conn: c, r: buf.Reader}, up)
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func TestProxies(t *testing.T) {
	target := httptest.NewServer(hello("behind the proxy"))
	defer target.Close()

	for name, tc := range map[string]struct {
		kind domain.TunnelKind
		url  string
	}{
		"socks5":           {domain.TunnelSOCKS5, "socks5://" + socksServer(t, "", "")},
		"socks5 with auth": {domain.TunnelSOCKS5, "socks5://alice:s3cret@" + socksServer(t, "alice", "s3cret")},
		"http":             {domain.TunnelHTTP, "http://" + connectProxy(t, "", "")},
		"http with auth":   {domain.TunnelHTTP, "http://alice:s3cret@" + connectProxy(t, "alice", "s3cret")},
	} {
		t.Run(name, func(t *testing.T) {
			tun := open(t, tc.kind, tunnel.Config{URL: tc.url}, loopbackOnly)
			if body, err := get(t, tun, target.URL); err != nil || body != "behind the proxy" {
				t.Fatalf("GET = %q, %v", body, err)
			}
		})
	}

	for name, tc := range map[string]struct {
		kind domain.TunnelKind
		url  string
	}{
		"socks5 with wrong credentials": {domain.TunnelSOCKS5, "socks5://alice:wrong@" + socksServer(t, "alice", "s3cret")},
		"http without credentials":      {domain.TunnelHTTP, "http://" + connectProxy(t, "alice", "s3cret")},
	} {
		t.Run(name, func(t *testing.T) {
			tun := open(t, tc.kind, tunnel.Config{URL: tc.url}, loopbackOnly)
			if _, err := get(t, tun, target.URL); err == nil {
				t.Fatal("GET through the proxy succeeded")
			}
		})
	}

	t.Run("the proxy is guarded", func(t *testing.T) {
		for kind, url := range map[domain.TunnelKind]string{
			domain.TunnelSOCKS5: "socks5://" + socksServer(t, "", ""),
			domain.TunnelHTTP:   "http://" + connectProxy(t, "", ""),
		} {
			tun := open(t, kind, tunnel.Config{URL: url}, provider.Network{})
			if _, err := get(t, tun, target.URL); !errors.Is(err, provider.ErrBlockedAddress) {
				t.Fatalf("%s: GET = %v, want ErrBlockedAddress", kind, err)
			}
		}
	})
}
