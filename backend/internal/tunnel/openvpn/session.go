package openvpn

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	firstReplyTimeout = 15 * time.Second // for the server's answer to the hard reset
	maxBackoff        = time.Minute      // between reconnect attempts
)

// ErrAddressChanged ends a session whose server assigned other addresses
// after a reconnect: the caller's network stack has the old ones, so it has
// to open a new session.
var ErrAddressChanged = errors.New("openvpn: the server assigned other addresses after reconnecting")

// Session is a connection to an OpenVPN server that carries IP packets. It
// reconnects by itself when the server goes quiet for ping-restart or asks
// to reconnect, and keeps the same Info.
type Session struct {
	cfg       *Config
	dial      func(ctx context.Context, network, addr string) (net.Conn, error)
	log       func(format string, args ...any)
	tlsConfig *tls.Config
	info      Info

	ctx   context.Context // canceled, with the cause, when the session ends
	close context.CancelCauseFunc
	in    chan []byte // inbound IP packets

	mu        sync.Mutex
	cur       *conn // nil while reconnecting
	token     string
	tokenUser string

	pings          atomic.Int64 // keepalive pings received, for tests
	renegotiations atomic.Int64
}

// Dial connects to the configuration's remotes in order, through dial, and
// returns once the server has pushed the tunnel's addresses. logf, which may
// be nil, gets progress and errors, never a secret.
func Dial(ctx context.Context, cfg *Config, dial func(ctx context.Context, network, addr string) (net.Conn, error), logf func(format string, args ...any)) (*Session, error) {
	s := &Session{cfg: cfg, dial: dial, log: logf, in: make(chan []byte, 1024)}
	s.tlsConfig = &tls.Config{
		// OpenVPN checks the server's certificate against <ca>, never against
		// a host name, so the verification is VerifyConnection's.
		InsecureSkipVerify: true,
		VerifyConnection:   func(cs tls.ConnectionState) error { return cfg.verifyPeer(cs.PeerCertificates) },
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			if cfg.cert == nil {
				return &tls.Certificate{}, nil
			}
			return cfg.cert, nil
		},
		MinVersion: tls.VersionTLS12,
	}
	s.ctx, s.close = context.WithCancelCause(context.Background())
	c, err := s.connect(ctx)
	if err != nil {
		s.close(err)
		return nil, err
	}
	s.info = c.info()
	s.cur = c
	go s.run(c)
	return s, nil
}

// Info is what the server assigned at the first connection.
func (s *Session) Info() Info {
	return s.info
}

// ReadPacket blocks until an IP packet arrives and copies it into buf. It
// returns an error only when the session ended.
func (s *Session) ReadPacket(buf []byte) (int, error) {
	select {
	case p := <-s.in:
		return copy(buf, p), nil
	case <-s.ctx.Done():
		return 0, context.Cause(s.ctx)
	}
}

// WritePacket sends one IP packet. While the session reconnects, packets are
// dropped, as a network drops them; it returns an error only when the session
// ended.
func (s *Session) WritePacket(pkt []byte) error {
	if s.ctx.Err() != nil {
		return context.Cause(s.ctx)
	}
	s.mu.Lock()
	c := s.cur
	s.mu.Unlock()
	if c != nil {
		c.writePacket(pkt)
	}
	return nil
}

// Close ends the session.
func (s *Session) Close() error {
	s.close(net.ErrClosed)
	return nil
}

func (s *Session) logf(format string, args ...any) {
	if s.log != nil {
		s.log(format, args...)
	}
}

func (s *Session) deliver(pkt []byte) {
	select {
	case s.in <- pkt:
	default: // the reader is behind: drop, as a full queue does
	}
}

// credentials are the username and password for auth-user-pass: an
// auth-token the server pushed replaces the password.
func (s *Session) credentials() (string, string) {
	if !s.cfg.authUserPass {
		return "", ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return cmp.Or(s.tokenUser, s.cfg.username), cmp.Or(s.token, s.cfg.password)
}

func (s *Session) saveToken(token, user string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token != "" {
		s.token, s.tokenUser = token, user
	}
}

// dropToken forgets the auth-token after the server refused it, and reports
// whether there was one.
func (s *Session) dropToken() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	had := s.token != ""
	s.token, s.tokenUser = "", ""
	return had
}

// connect tries each remote in order.
func (s *Session) connect(ctx context.Context) (*conn, error) {
	var errs []error
	for _, r := range s.cfg.Remotes {
		c, err := s.attempt(ctx, r)
		if err == nil {
			return c, nil
		}
		errs = append(errs, fmt.Errorf("%s port %s (%s): %w", r.Host, r.Port, r.Network, err))
		if _, ok := errors.AsType[*authError](err); ok || ctx.Err() != nil {
			break
		}
	}
	return nil, fmt.Errorf("openvpn: %w", errors.Join(errs...))
}

func (s *Session) attempt(ctx context.Context, r Remote) (*conn, error) {
	s.logf("openvpn: connecting to %s port %s (%s)", r.Host, r.Port, r.Network)
	nc, err := s.dial(ctx, r.Network, net.JoinHostPort(r.Host, r.Port))
	if err != nil {
		return nil, err
	}
	c := newConn(s, nc, r.Network)
	c.start()
	timer := time.NewTimer(firstReplyTimeout)
	defer timer.Stop()
	for _, wait := range []<-chan struct{}{c.replied, c.ready} {
		select {
		case <-wait:
		case <-timer.C:
			c.fail(fmt.Errorf("no answer within %v", firstReplyTimeout))
		case <-c.ctx.Done():
		case <-ctx.Done():
			c.fail(ctx.Err())
		}
		if c.ctx.Err() != nil {
			return nil, context.Cause(c.ctx)
		}
		timer.Stop()
	}
	c.mu.Lock()
	keys := "the legacy PRF"
	if c.ekm {
		keys = "tls-ekm"
	}
	s.logf("openvpn: connected, data cipher %s, keys from %s", c.cipher, keys)
	c.mu.Unlock()
	return c, nil
}

// run reconnects whenever the connection ends, until the session ends.
func (s *Session) run(c *conn) {
	for {
		<-c.ctx.Done()
		err := context.Cause(c.ctx)
		if s.ctx.Err() != nil {
			return
		}
		if s.fatal(err) {
			s.close(err)
			return
		}
		s.logf("openvpn: connection lost: %v; reconnecting", err)
		s.mu.Lock()
		s.cur = nil
		s.mu.Unlock()
		if c = s.reconnect(); c == nil {
			return
		}
	}
}

// reconnect connects again, with a doubling delay between failures, and
// returns nil when the session ended.
func (s *Session) reconnect() *conn {
	backoff := time.Second
	for {
		c, err := s.connect(s.ctx)
		if err == nil {
			if in := c.info(); !slices.Equal(in.Addresses, s.info.Addresses) {
				s.logf("openvpn: the server assigned %v instead of %v", in.Addresses, s.info.Addresses)
				s.close(ErrAddressChanged)
				return nil
			}
			s.mu.Lock()
			s.cur = c
			s.mu.Unlock()
			s.logf("openvpn: reconnected")
			return c
		}
		if s.ctx.Err() != nil {
			return nil
		}
		if s.fatal(err) {
			s.close(err)
			return nil
		}
		if _, ok := errors.AsType[*authError](err); ok {
			continue // the auth-token expired: try the password at once
		}
		s.logf("%v; retrying in %v", err, backoff)
		select {
		case <-time.After(backoff):
		case <-s.ctx.Done():
			return nil
		}
		backoff = min(2*backoff, maxBackoff)
	}
}

// fatal reports whether an error ends the session rather than asking for a
// reconnect: HALT, or AUTH_FAILED unless an auth-token was refused, after
// which the password gets another try.
func (s *Session) fatal(err error) bool {
	if _, ok := errors.AsType[*haltError](err); ok {
		return true
	}
	_, ok := errors.AsType[*authError](err)
	return ok && !s.dropToken()
}
