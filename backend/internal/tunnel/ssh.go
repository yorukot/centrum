package tunnel

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/httpapi"
)

// SSH takes ssh://user@host:port, a private key or a password, and the
// host's key. Every connection is a direct-tcpip channel, so the jump host
// resolves names. A lost connection is made again on the next dial.

// sshURL parses url: user, host:port (port 22 by default).
func sshURL(raw string) (user, addr string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "ssh" || u.User == nil || u.User.Username() == "" || u.Hostname() == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", "", false
	}
	if _, has := u.User.Password(); has {
		return "", "", false
	}
	port := u.Port()
	if port == "" {
		port = "22"
	}
	addr = net.JoinHostPort(u.Hostname(), port)
	if _, _, ok := hostPort(addr); !ok {
		return "", "", false
	}
	return u.User.Username(), addr, true
}

// parseHostKey reads an authorized_keys line ("ssh-ed25519 AAAA…") or a
// known_hosts line ("host ssh-ed25519 AAAA…").
func parseHostKey(s string) (ssh.PublicKey, error) {
	if k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(s)); err == nil {
		return k, nil
	}
	_, _, k, _, _, err := ssh.ParseKnownHosts([]byte(s))
	return k, err
}

func validateSSH(v *httpapi.Validator, prefix string, cfg Config) api.TunnelSummary {
	s := emptySummary()
	user, addr, ok := sshURL(cfg.URL)
	switch {
	case strings.TrimSpace(cfg.URL) == "":
		v.Add(prefix+"url", "is required")
	case !ok:
		v.Add(prefix+"url", "must be ssh://user@host:port, with the password in password")
	default:
		s.Endpoint, s.Username = addr, &user
	}
	if cfg.PrivateKey == "" && cfg.Password == "" {
		v.Add(prefix+"private_key", "is required, or a password")
	}
	if cfg.PrivateKey != "" {
		_, err := ssh.ParsePrivateKey([]byte(cfg.PrivateKey))
		var missing *ssh.PassphraseMissingError
		switch {
		case errors.As(err, &missing):
			v.Add(prefix+"private_key", "must not be protected by a passphrase")
		case err != nil:
			v.Add(prefix+"private_key", "is not an OpenSSH or PEM private key")
		}
	}
	if cfg.HostKey != "" { // empty: the handler reads and pins it (ReadHostKey)
		k, err := parseHostKey(cfg.HostKey)
		if err != nil {
			v.Add(prefix+"host_key", "must be an authorized_keys or known_hosts line")
		} else {
			fp := ssh.FingerprintSHA256(k)
			s.HostKeyFingerprint = &fp
		}
	}
	return s
}

// errGotKey stops ReadHostKey's handshake once the host showed its key.
var errGotKey = errors.New("got the host key")

// ReadHostKey connects to an SSH host through the guard, without logging
// in, and returns the key it shows as an authorized_keys line, to pin.
func ReadHostKey(ctx context.Context, rawURL string, guard provider.Network) (string, error) {
	_, addr, _ := sshURL(rawURL)
	ctx, cancel := context.WithTimeout(ctx, OpenTimeout)
	defer cancel()
	c, err := dialSSHHost(ctx, guard, addr)
	if err != nil {
		return "", err
	}
	defer c.Close()
	var key ssh.PublicKey
	_, _, _, err = ssh.NewClientConn(c, addr, &ssh.ClientConfig{
		User: "centrum",
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			key = k
			return errGotKey
		},
	})
	if key == nil {
		return "", unreachable(err, "the SSH host %s showed no host key", addr)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), nil
}

// dialSSHHost connects to an SSH host through the guard, with a deadline for
// the handshake: OpenTimeout, or ctx's when sooner.
func dialSSHHost(ctx context.Context, guard provider.Network, addr string) (net.Conn, error) {
	c, err := guard.Dialer().DialContext(ctx, "tcp", addr)
	if err != nil {
		if errors.Is(err, provider.ErrBlockedAddress) {
			return nil, unreachable(err, "the SSH host %s: %v", addr, provider.ErrBlockedAddress)
		}
		return nil, unreachable(err, "cannot reach the SSH host %s", addr)
	}
	deadline := time.Now().Add(OpenTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = c.SetDeadline(deadline)
	return c, nil
}

// sshKeepalive is how often the tunnel asks the jump host if it is there.
const sshKeepalive = 30 * time.Second

type sshTunnel struct {
	addr   string
	config *ssh.ClientConfig
	guard  provider.Network

	mu     sync.Mutex
	client *ssh.Client // nil when lost or closed
	closed bool
}

func openSSH(ctx context.Context, cfg Config, guard provider.Network) (Tunnel, error) {
	user, addr, _ := sshURL(cfg.URL)
	hostKey, err := parseHostKey(cfg.HostKey)
	if err != nil {
		return nil, err
	}
	var auth []ssh.AuthMethod
	if cfg.PrivateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(cfg.PrivateKey))
		if err != nil {
			return nil, err
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if cfg.Password != "" {
		auth = append(auth, ssh.Password(cfg.Password))
	}
	t := &sshTunnel{addr: addr, guard: guard, config: &ssh.ClientConfig{
		User: user, Auth: auth, HostKeyCallback: ssh.FixedHostKey(hostKey), Timeout: OpenTimeout,
	}}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, err := t.connect(ctx); err != nil {
		return nil, err
	}
	return t, nil
}

// connect logs in to the jump host; t.mu is held.
func (t *sshTunnel) connect(ctx context.Context) (*ssh.Client, error) {
	c, err := dialSSHHost(ctx, t.guard, t.addr)
	if err != nil {
		return nil, err
	}
	conn, chans, reqs, err := ssh.NewClientConn(c, t.addr, t.config)
	if err != nil {
		c.Close()
		switch msg := err.Error(); {
		case strings.Contains(msg, "host key mismatch"):
			return nil, unreachable(err, "the SSH host's key is not the pinned one")
		case strings.Contains(msg, "unable to authenticate"):
			return nil, unreachable(err, "the SSH host refused the key or password")
		}
		return nil, unreachable(err, "the SSH handshake with %s failed", t.addr)
	}
	_ = c.SetDeadline(time.Time{})
	client := ssh.NewClient(conn, chans, reqs)
	t.client = client
	go t.watch(client)
	return client, nil
}

// watch sends keepalives until client's connection ends, then forgets it.
func (t *sshTunnel) watch(client *ssh.Client) {
	done := make(chan struct{})
	go func() {
		_ = client.Wait()
		close(done)
	}()
	tick := time.NewTicker(sshKeepalive)
	defer tick.Stop()
	for {
		select {
		case <-done:
			t.mu.Lock()
			if t.client == client {
				t.client = nil
			}
			t.mu.Unlock()
			return
		case <-tick.C:
			if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
				client.Close()
			}
		}
	}
}

func (t *sshTunnel) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	t.mu.Lock()
	client := t.client
	var err error
	switch {
	case t.closed:
		err = net.ErrClosed
	case client == nil:
		client, err = t.connect(ctx)
	}
	t.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return client.DialContext(ctx, network, address)
}

func (t *sshTunnel) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	if t.client != nil {
		t.client.Close()
		t.client = nil
	}
	return nil
}
