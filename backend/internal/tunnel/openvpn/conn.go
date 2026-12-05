package openvpn

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	handWindow        = 60 * time.Second // to finish a key negotiation, as OpenVPN's hand-window
	transitionWindow  = 60 * time.Second // an old key still decrypts after a renegotiation
	pushInterval      = 2 * time.Second  // between PUSH_REQUESTs until the reply
	tickInterval      = 200 * time.Millisecond
	maxControlPayload = 1100 // TLS bytes in one control packet, so it stays under 1250 bytes
)

// conn is one connection to a server: the link, the session IDs, and the key
// states of the initial negotiation and of each renegotiation. A reconnect
// makes a new conn.
type conn struct {
	s       *Session
	cfg     *Config
	network string
	link    *link
	ctx     context.Context // canceled, with the cause, when the connection ends
	fail    context.CancelCauseFunc

	replied chan struct{} // closed when the server answers the hard reset
	ready   chan struct{} // closed when the data channel is up

	lastSend atomic.Int64 // unix nanoseconds
	lastRecv atomic.Int64

	// dataMu keeps data packets in the order of their packet IDs: a server
	// on TCP refuses an ID lower than one it has seen.
	dataMu sync.Mutex

	mu        sync.Mutex
	wrap      *wrapper
	localSID  uint64
	remoteSID uint64
	keys      [8]*keyState
	primary   *keyState // the newest key with data keys: encrypts and decrypts
	lame      *keyState // the previous key, which still decrypts until lameUntil
	lameUntil time.Time

	// Set from the push reply, before the first data key is installed.
	push        *pushed
	cipher      string
	peerID      int
	ekm         bool
	comp        compression
	ping        time.Duration
	pingRestart time.Duration
}

// keyState is one TLS session over the control channel, with its own
// reliability layer, and the data channel keys it negotiated.
type keyState struct {
	id        byte
	rel       reliable
	pipe      *pipe
	began     time.Time
	peerReset bool // the server's hard or soft reset arrived
	started   bool // the TLS handshake began
	retired   bool
	data      *dataKey
}

func newConn(s *Session, nc net.Conn, network string) *conn {
	c := &conn{
		s:        s,
		cfg:      s.cfg,
		network:  network,
		link:     newLink(nc, network),
		replied:  make(chan struct{}),
		ready:    make(chan struct{}),
		wrap:     newWrapper(s.cfg),
		localSID: randomSID(),
		peerID:   -1,
	}
	c.ctx, c.fail = context.WithCancelCause(s.ctx)
	context.AfterFunc(c.ctx, func() { nc.Close() })
	now := time.Now().UnixNano()
	c.lastSend.Store(now)
	c.lastRecv.Store(now)
	return c
}

func randomSID() uint64 {
	var b [8]byte
	for {
		rand.Read(b[:])
		if id := binary.BigEndian.Uint64(b[:]); id != 0 {
			return id
		}
	}
}

// start sends the hard reset and runs the connection's goroutines.
func (c *conn) start() {
	c.mu.Lock()
	ks := c.newKeyState(0)
	ks.rel.send(opControlHardResetClient, nil)
	c.flush(ks, time.Now())
	c.mu.Unlock()
	go c.readLoop()
	go c.timerLoop()
}

// newKeyState adds a key state; the caller holds mu.
func (c *conn) newKeyState(id byte) *keyState {
	ks := &keyState{id: id, began: time.Now()}
	ks.pipe = &pipe{c: c, ks: ks, wake: make(chan struct{}, 1)}
	c.keys[id] = ks
	return ks
}

// retire drops a key state; the caller holds mu.
func (c *conn) retire(ks *keyState) {
	ks.retired = true
	ks.pipe.close()
	if c.keys[ks.id] == ks {
		c.keys[ks.id] = nil
	}
}

func (c *conn) writeLink(b []byte) {
	if err := c.link.write(b); err != nil {
		c.fail(fmt.Errorf("writing to the server: %w", err))
		return
	}
	c.lastSend.Store(time.Now().UnixNano())
}

// flush sends a key state's due control messages, with acknowledgements,
// and the acknowledgements left over in ACK_V1 packets. The caller holds mu.
func (c *conn) flush(ks *keyState, now time.Time) {
	for _, o := range ks.rel.due(now) {
		p := &controlPacket{op: o.op, keyID: ks.id, sessionID: c.localSID, id: o.id, payload: o.payload}
		if p.acks = ks.rel.takeAcks(4); len(p.acks) > 0 {
			p.peerID = c.remoteSID
		}
		c.writeLink(c.wrap.wrap(p))
	}
	for len(ks.rel.acks) > 0 {
		p := &controlPacket{op: opAckV1, keyID: ks.id, sessionID: c.localSID, acks: ks.rel.takeAcks(ackLimit), peerID: c.remoteSID}
		c.writeLink(c.wrap.wrap(p))
	}
}

// sendTLS queues TLS bytes on a key state's control channel.
func (c *conn) sendTLS(ks *keyState, b []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil || ks.retired {
		return net.ErrClosed
	}
	for len(b) > 0 {
		n := min(len(b), maxControlPayload)
		ks.rel.send(opControlV1, bytes.Clone(b[:n]))
		b = b[n:]
	}
	c.flush(ks, time.Now())
	return nil
}

func (c *conn) readLoop() {
	for {
		b, err := c.link.read()
		if err != nil {
			c.fail(fmt.Errorf("reading from the server: %w", err))
			return
		}
		if len(b) == 0 {
			continue
		}
		switch b[0] >> 3 {
		case opDataV1, opDataV2:
			c.handleData(b)
		default:
			c.handleControl(b)
		}
	}
}

func (c *conn) handleData(b []byte) {
	c.mu.Lock()
	var dk *dataKey
	if ks := c.keys[b[0]&7]; ks != nil {
		dk = ks.data
	}
	comp := c.comp
	c.mu.Unlock()
	if dk == nil {
		return
	}
	now := time.Now()
	plain, err := dk.open(b, now)
	if err != nil {
		return
	}
	c.lastRecv.Store(now.UnixNano())
	if plain, err = comp.unframe(plain); err != nil {
		c.s.logf("openvpn: dropping a data packet: %v", err)
		return
	}
	if bytes.Equal(plain, pingMagic) {
		c.s.pings.Add(1)
		return
	}
	c.s.deliver(plain)
}

func (c *conn) handleControl(b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := c.wrap.unwrap(b)
	if err != nil {
		return
	}
	switch {
	case c.remoteSID == 0 && p.op == opControlHardResetServer:
		c.remoteSID = p.sessionID
		close(c.replied)
	case p.sessionID != c.remoteSID:
		return
	}
	if len(p.acks) > 0 && p.peerID != c.localSID {
		return
	}
	now := time.Now()
	c.lastRecv.Store(now.UnixNano())

	ks := c.keys[p.keyID]
	if p.op == opControlSoftResetV1 && (ks == nil || ks == c.lame) {
		// The server starts a renegotiation with the next key ID.
		if ks != nil {
			c.retire(ks)
			c.lame = nil
		}
		ks = c.newKeyState(p.keyID)
	}
	if ks == nil {
		return
	}
	ks.rel.acked(p.acks)
	if p.op != opAckV1 {
		for _, m := range ks.rel.receive(p.id, message{op: p.op, payload: bytes.Clone(p.payload)}) {
			switch m.op {
			case opControlHardResetServer:
				ks.peerReset = true
			case opControlSoftResetV1:
				if !ks.peerReset {
					ks.peerReset = true
					ks.rel.send(opControlSoftResetV1, nil)
				}
			case opControlV1:
				ks.pipe.push(m.payload)
			}
		}
	}
	// The TLS handshake starts once both resets went through.
	if !ks.started && ks.peerReset && ks.rel.delivered(0) {
		ks.started = true
		go c.negotiate(ks)
	}
	c.flush(ks, now)
}

func (c *conn) timerLoop() {
	t := time.NewTicker(tickInterval)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case now := <-t.C:
			c.tick(now)
		}
	}
}

func (c *conn) tick(now time.Time) {
	c.mu.Lock()
	var late *keyState
	for _, ks := range c.keys {
		if ks == nil {
			continue
		}
		c.flush(ks, now)
		if ks.data == nil && now.Sub(ks.began) > handWindow {
			late = ks
		}
	}
	if c.lame != nil && now.After(c.lameUntil) {
		c.retire(c.lame)
		c.lame = nil
	}
	primary, comp, ping, pingRestart := c.primary, c.comp, c.ping, c.pingRestart
	c.mu.Unlock()

	if late != nil {
		c.fail(fmt.Errorf("key negotiation %d did not finish within %v", late.id, handWindow))
		return
	}
	if primary == nil {
		return
	}
	if pingRestart > 0 && now.Sub(time.Unix(0, c.lastRecv.Load())) > pingRestart {
		c.fail(fmt.Errorf("nothing from the server for %v (ping-restart)", pingRestart))
		return
	}
	if ping > 0 && now.Sub(time.Unix(0, c.lastSend.Load())) >= ping {
		c.sendData(primary.data, comp.frame(pingMagic))
	}
}

// writePacket sends one IP packet with the current key. Before the data
// channel is up, or after the connection ends, the packet is dropped, as a
// network drops packets.
func (c *conn) writePacket(pkt []byte) {
	c.mu.Lock()
	primary, comp := c.primary, c.comp
	c.mu.Unlock()
	if primary == nil || c.ctx.Err() != nil {
		return
	}
	c.sendData(primary.data, comp.frame(pkt))
}

// sendData seals and sends one data packet.
func (c *conn) sendData(dk *dataKey, payload []byte) {
	c.dataMu.Lock()
	defer c.dataMu.Unlock()
	if dk.sendID == math.MaxUint32 {
		// A packet ID must not repeat under one key, and this client doesn't
		// start renegotiations, so it reconnects for new keys.
		c.fail(errors.New("the data channel used up its packet IDs"))
		return
	}
	c.writeLink(dk.seal(payload))
}

// authError is AUTH_FAILED from the server.
type authError struct{ msg string }

func (e *authError) Error() string { return "the server refused the credentials: " + e.msg }

// haltError is HALT from the server, which asks the client not to reconnect.
type haltError struct{ msg string }

func (e *haltError) Error() string { return "the server halted the connection: " + e.msg }

// negotiate runs a key state's TLS session: the handshake, the key method 2
// exchange, for key 0 the push request, and then the control messages until
// the key state retires.
func (c *conn) negotiate(ks *keyState) {
	if err := c.handshake(ks); err != nil {
		c.mu.Lock()
		retired := ks.retired
		c.mu.Unlock()
		if !retired {
			c.fail(fmt.Errorf("key negotiation %d: %w", ks.id, err))
		}
	}
}

func (c *conn) handshake(ks *keyState) error {
	tc := tls.Client(ks.pipe, c.s.tlsConfig)
	hctx, cancel := context.WithTimeout(c.ctx, handWindow)
	defer cancel()
	if err := tc.HandshakeContext(hctx); err != nil {
		return fmt.Errorf("TLS handshake: %w", err)
	}

	src := newKeySource()
	username, password := c.s.credentials()
	if _, err := tc.Write(src.message(optionsString(c.cfg, c.network), username, password, peerInfo(c.cfg))); err != nil {
		return err
	}
	r := &msgReader{tc: tc, buf: make([]byte, 32*1024)}
	keyMsg, err := r.record()
	if err != nil {
		return fmt.Errorf("reading the server's keys: %w", err)
	}
	random1, random2, err := serverRandoms(keyMsg)
	if err != nil {
		return err
	}

	if ks.id == 0 {
		if err := c.pull(tc, r); err != nil {
			return err
		}
	}
	c.mu.Lock()
	cipherName, peerID, ekm := c.cipher, c.peerID, c.ekm
	c.mu.Unlock()
	var material []byte
	if ekm {
		cs := tc.ConnectionState()
		if material, err = cs.ExportKeyingMaterial("EXPORTER-OpenVPN-datakeys", nil, 256); err != nil {
			return fmt.Errorf("tls-ekm: %w", err)
		}
	} else {
		material = legacyKeys(&src, random1, random2, c.localSID, c.remoteSID)
	}
	dk, err := newDataKey(material, cipherName, c.cfg.auth, ks.id, peerID)
	if err != nil {
		return err
	}
	c.install(ks, dk)

	for {
		msg, err := r.next()
		if err != nil {
			return err
		}
		if err := c.control(msg); err != nil {
			return err
		}
	}
}

// pull sends PUSH_REQUEST until the PUSH_REPLY arrives, and applies it.
func (c *conn) pull(tc *tls.Conn, r *msgReader) error {
	replied := make(chan struct{})
	defer close(replied)
	go func() {
		t := time.NewTicker(pushInterval)
		defer t.Stop()
		for {
			if _, err := tc.Write([]byte("PUSH_REQUEST\x00")); err != nil {
				return
			}
			select {
			case <-replied:
				return
			case <-c.ctx.Done():
				return
			case <-t.C:
			}
		}
	}()

	var options []string
	for {
		msg, err := r.next()
		if err != nil {
			return err
		}
		rest, ok := strings.CutPrefix(msg, "PUSH_REPLY")
		if !ok {
			if err := c.control(msg); err != nil {
				return err
			}
			continue
		}
		opts := strings.Split(strings.TrimPrefix(rest, ","), ",")
		options = append(options, opts...)
		if !slices.Contains(opts, "push-continuation 2") {
			break
		}
	}

	p, err := parsePush(c.cfg, options)
	if err != nil {
		return err
	}
	cipherName := p.cipher
	if cipherName == "" {
		if cipherName = c.cfg.fallback; cipherName == "" {
			return errors.New("the server pushed no cipher and the configuration has no data-ciphers-fallback")
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.push, c.cipher, c.peerID, c.ekm = p, cipherName, p.peerID, p.ekm
	c.comp = c.cfg.comp
	if p.compPushed {
		c.comp = p.comp
	}
	c.ping, c.pingRestart = c.cfg.ping, c.cfg.pingRestart
	if p.ping > 0 {
		c.ping = p.ping
	}
	if p.pingRestart > 0 {
		c.pingRestart = p.pingRestart
	}
	c.s.saveToken(p.authToken, p.authTokenUser)
	return nil
}

// control handles a control message other than PUSH_REPLY.
func (c *conn) control(msg string) error {
	cmd, arg, _ := strings.Cut(msg, ",")
	switch cmd {
	case "AUTH_FAILED":
		return &authError{msg: arg}
	case "HALT":
		return &haltError{msg: arg}
	case "RESTART":
		return fmt.Errorf("the server asked to reconnect: %s", arg)
	case "EXIT":
		return errors.New("the server closed the connection")
	case "PUSH_REPLY":
		// After the first, a push reply renews the auth-token.
		var p pushed
		for opt := range strings.SplitSeq(arg, ",") {
			if args, err := tokenize(opt); err == nil && len(args) > 0 {
				p.apply(args[0], args[1:]) // what it can't read, it skips
			}
		}
		c.s.saveToken(p.authToken, p.authTokenUser)
	default:
		c.s.logf("openvpn: control message %q", cmd)
	}
	return nil
}

// install makes a negotiated key the one that encrypts. The previous one
// keeps decrypting for the transition window, since the server may still
// send with it.
func (c *conn) install(ks *keyState, dk *dataKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ks.data = dk
	if old := c.primary; old != nil {
		if c.lame != nil {
			c.retire(c.lame)
		}
		c.lame, c.lameUntil = old, time.Now().Add(transitionWindow)
		c.s.renegotiations.Add(1)
		c.s.logf("openvpn: renegotiated key %d", ks.id)
	}
	c.primary = ks
	if ks.id == 0 {
		close(c.ready)
	}
}

func (c *conn) info() Info {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.push.info(c.cfg)
}

// msgReader reads the TLS session: the key method 2 record, then control
// messages, which end with a NUL or at the end of their TLS record.
type msgReader struct {
	tc      *tls.Conn
	buf     []byte
	pending []string
}

// record returns the next TLS record's data.
func (r *msgReader) record() ([]byte, error) {
	n, err := r.tc.Read(r.buf)
	if err != nil {
		return nil, err
	}
	return r.buf[:n], nil
}

func (r *msgReader) next() (string, error) {
	for len(r.pending) == 0 {
		b, err := r.record()
		if err != nil {
			return "", err
		}
		for m := range strings.SplitSeq(string(b), "\x00") {
			if m != "" {
				r.pending = append(r.pending, m)
			}
		}
	}
	m := r.pending[0]
	r.pending = r.pending[1:]
	return m, nil
}

// pipe is the net.Conn that crypto/tls runs over: it writes into a key
// state's reliable control channel and reads what arrived on it, in order.
type pipe struct {
	c      *conn
	ks     *keyState
	mu     sync.Mutex
	buf    []byte
	closed bool
	wake   chan struct{}
}

func (p *pipe) push(b []byte) {
	p.mu.Lock()
	p.buf = append(p.buf, b...)
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *pipe) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *pipe) Read(b []byte) (int, error) {
	for {
		p.mu.Lock()
		if len(p.buf) > 0 {
			n := copy(b, p.buf)
			p.buf = p.buf[n:]
			p.mu.Unlock()
			return n, nil
		}
		closed := p.closed
		p.mu.Unlock()
		if closed {
			return 0, net.ErrClosed
		}
		select {
		case <-p.wake:
		case <-p.c.ctx.Done():
			return 0, net.ErrClosed
		}
	}
}

func (p *pipe) Write(b []byte) (int, error) {
	if err := p.c.sendTLS(p.ks, b); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (p *pipe) Close() error {
	p.close()
	return nil
}

func (p *pipe) LocalAddr() net.Addr                { return p.c.link.conn.LocalAddr() }
func (p *pipe) RemoteAddr() net.Addr               { return p.c.link.conn.RemoteAddr() }
func (p *pipe) SetDeadline(t time.Time) error      { return nil }
func (p *pipe) SetReadDeadline(t time.Time) error  { return nil }
func (p *pipe) SetWriteDeadline(t time.Time) error { return nil }
