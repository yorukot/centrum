package tunnel

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/proxy"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/httpapi"
)

// The proxies take a URL with optional credentials: socks5://user:pass@host:port
// and http(s)://user:pass@host:port (CONNECT). Everything goes through them,
// and the proxy resolves names. They hold no connection of their own, so
// opening one connects nothing.

// proxyURL parses a proxy URL of one of schemes, filling the default port.
func proxyURL(raw string, schemes map[string]string) (*url.URL, string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || schemes[u.Scheme] == "" || u.Hostname() == "" || (u.Path != "" && u.Path != "/") ||
		u.RawQuery != "" || u.Fragment != "" {
		return nil, "", false
	}
	port := u.Port()
	if port == "" {
		port = schemes[u.Scheme]
	}
	addr := net.JoinHostPort(u.Hostname(), port)
	if _, _, ok := hostPort(addr); !ok {
		return nil, "", false
	}
	return u, addr, true
}

var (
	socksSchemes = map[string]string{"socks5": "1080", "socks5h": "1080"}
	httpSchemes  = map[string]string{"http": "80", "https": "443"}
)

func validateProxy(v *httpapi.Validator, prefix string, cfg Config, schemes map[string]string, form string) api.TunnelSummary {
	s := emptySummary()
	u, addr, ok := proxyURL(cfg.URL, schemes)
	switch {
	case strings.TrimSpace(cfg.URL) == "":
		v.Add(prefix+"url", "is required")
	case !ok:
		v.Add(prefix+"url", "must be "+form)
	default:
		s.Endpoint = addr
		if u.User != nil && u.User.Username() != "" {
			name := u.User.Username()
			s.Username = &name
		}
	}
	return s
}

func validateSOCKS5(v *httpapi.Validator, prefix string, cfg Config) api.TunnelSummary {
	return validateProxy(v, prefix, cfg, socksSchemes, "socks5://[user:password@]host:port")
}

func validateHTTP(v *httpapi.Validator, prefix string, cfg Config) api.TunnelSummary {
	return validateProxy(v, prefix, cfg, httpSchemes, "http(s)://[user:password@]host:port")
}

// dialerTunnel is a Tunnel over a stateless dialer.
type dialerTunnel struct {
	dial func(ctx context.Context, network, address string) (net.Conn, error)
}

func (t dialerTunnel) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return t.dial(ctx, network, address)
}

func (dialerTunnel) Close() error { return nil }

func openSOCKS5(_ context.Context, cfg Config, guard provider.Network) (Tunnel, error) {
	u, addr, _ := proxyURL(cfg.URL, socksSchemes)
	var auth *proxy.Auth
	if u.User != nil {
		pass, _ := u.User.Password()
		auth = &proxy.Auth{User: u.User.Username(), Password: pass}
	}
	d, err := proxy.SOCKS5("tcp", addr, auth, guard.Dialer())
	if err != nil {
		return nil, err
	}
	return dialerTunnel{dial: d.(proxy.ContextDialer).DialContext}, nil
}

func openHTTP(_ context.Context, cfg Config, guard provider.Network) (Tunnel, error) {
	u, addr, _ := proxyURL(cfg.URL, httpSchemes)
	p := &httpProxy{addr: addr, tls: u.Scheme == "https", host: u.Hostname(), outer: guard.Dialer()}
	if u.User != nil {
		pass, _ := u.User.Password()
		p.auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(u.User.Username()+":"+pass))
	}
	return dialerTunnel{dial: p.dial}, nil
}

// httpProxy dials through an HTTP proxy with CONNECT.
type httpProxy struct {
	addr, host string
	tls        bool
	auth       string // the Proxy-Authorization header, or ""
	outer      *net.Dialer
}

func (p *httpProxy) dial(ctx context.Context, network, address string) (net.Conn, error) {
	if !strings.HasPrefix(network, "tcp") {
		return nil, fmt.Errorf("tunnel: an HTTP proxy carries TCP only, not %s", network)
	}
	c, err := p.outer.DialContext(ctx, "tcp", p.addr)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(OpenTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = c.SetDeadline(deadline)
	if p.tls {
		tc := tls.Client(c, &tls.Config{ServerName: p.host, MinVersion: tls.VersionTLS12})
		if err := tc.HandshakeContext(ctx); err != nil {
			c.Close()
			return nil, err
		}
		c = tc
	}
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: address}, Host: address, Header: http.Header{}}
	if p.auth != "" {
		req.Header.Set("Proxy-Authorization", p.auth)
	}
	if err := req.Write(c); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	res, err := http.ReadResponse(br, req)
	if err != nil {
		c.Close()
		return nil, err
	}
	// The reply's body is the tunnelled stream: never read or close it.
	if res.StatusCode != http.StatusOK {
		c.Close()
		return nil, unreachable(nil, "the HTTP proxy answered CONNECT with HTTP %d", res.StatusCode)
	}
	_ = c.SetDeadline(time.Time{})
	if br.Buffered() > 0 { // bytes the far end sent right after the reply
		return &bufferedConn{Conn: c, r: br}, nil
	}
	return c, nil
}

// bufferedConn reads what the CONNECT reply's reader buffered first.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(b []byte) (int, error) { return c.r.Read(b) }
