package openvpn

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"hash"
	"time"
)

// The opcodes, in the high 5 bits of a packet's first byte.
const (
	opControlSoftResetV1     = 3
	opControlV1              = 4
	opAckV1                  = 5
	opDataV1                 = 6
	opControlHardResetClient = 7
	opControlHardResetServer = 8
	opDataV2                 = 9
)

var digests = map[string]func() hash.Hash{
	"SHA1":   sha1.New,
	"SHA256": sha256.New,
	"SHA512": sha512.New,
}

// controlPacket is a control channel packet, after any tls-auth or
// tls-crypt layer is taken off.
type controlPacket struct {
	op        byte
	keyID     byte
	sessionID uint64 // the sender's
	acks      []uint32
	peerID    uint64 // the receiver's session, present when acks is not empty
	id        uint32 // the message packet ID, absent in ACK_V1
	payload   []byte
}

// body encodes what follows the opcode and the session ID.
func (p *controlPacket) body() []byte {
	b := make([]byte, 0, 1+4*len(p.acks)+8+4+len(p.payload))
	b = append(b, byte(len(p.acks)))
	for _, a := range p.acks {
		b = binary.BigEndian.AppendUint32(b, a)
	}
	if len(p.acks) > 0 {
		b = binary.BigEndian.AppendUint64(b, p.peerID)
	}
	if p.op != opAckV1 {
		b = binary.BigEndian.AppendUint32(b, p.id)
	}
	return append(b, p.payload...)
}

func parseBody(p *controlPacket, b []byte) error {
	if len(b) < 1 {
		return errors.New("short control packet")
	}
	n := int(b[0])
	b = b[1:]
	if n > 0 {
		if len(b) < 4*n+8 {
			return errors.New("short control packet")
		}
		p.acks = make([]uint32, n)
		for i := range n {
			p.acks[i] = binary.BigEndian.Uint32(b[4*i:])
		}
		p.peerID = binary.BigEndian.Uint64(b[4*n:])
		b = b[4*n+8:]
	}
	if p.op != opAckV1 {
		if len(b) < 4 {
			return errors.New("short control packet")
		}
		p.id = binary.BigEndian.Uint32(b)
		b = b[4:]
	}
	p.payload = b
	return nil
}

// wrapper protects control packets with tls-auth, tls-crypt, or nothing.
type wrapper struct {
	newHash func() hash.Hash // tls-auth
	sendKey []byte           // tls-auth HMAC keys
	recvKey []byte

	sendCipher cipher.Block // tls-crypt
	sendMAC    []byte
	recvCipher cipher.Block
	recvMAC    []byte

	sendID uint32 // the replay packet ID, counted on every send
	epoch  uint32 // the time the connection started, sent with the ID
	replay replayWindow
}

// newWrapper sets up the control channel protection. A static key is two
// key halves of 128 bytes, each a cipher key and an HMAC key of 64 bytes.
// The client sends with the second half and receives with the first when
// key-direction is 1, as in tls-crypt, and uses the first for both when no
// direction is set.
func newWrapper(cfg *Config) *wrapper {
	w := &wrapper{epoch: uint32(time.Now().Unix())}
	switch {
	case cfg.tlsAuth != nil:
		w.newHash = digests[cfg.auth]
		n := w.newHash().Size()
		send, recv := 0, 0
		switch cfg.keyDirection {
		case 0:
			recv = 1
		case 1:
			send = 1
		}
		w.sendKey = slicesOf(cfg.tlsAuth, send, 64, n)
		w.recvKey = slicesOf(cfg.tlsAuth, recv, 64, n)
	case cfg.tlsCrypt != nil:
		w.sendCipher, _ = aes.NewCipher(slicesOf(cfg.tlsCrypt, 1, 0, 32))
		w.sendMAC = slicesOf(cfg.tlsCrypt, 1, 64, 32)
		w.recvCipher, _ = aes.NewCipher(slicesOf(cfg.tlsCrypt, 0, 0, 32))
		w.recvMAC = slicesOf(cfg.tlsCrypt, 0, 64, 32)
	}
	return w
}

// slicesOf returns n bytes at offset off of half h (0 or 1) of a static key.
func slicesOf(key []byte, h, off, n int) []byte {
	start := 128*h + off
	return key[start : start+n]
}

// wrap encodes a control packet for the wire.
func (w *wrapper) wrap(p *controlPacket) []byte {
	head := make([]byte, 9, 128)
	head[0] = p.op<<3 | p.keyID
	binary.BigEndian.PutUint64(head[1:], p.sessionID)
	body := p.body()
	if w.newHash == nil && w.sendCipher == nil {
		return append(head, body...)
	}
	w.sendID++
	var rid [8]byte
	binary.BigEndian.PutUint32(rid[:], w.sendID)
	binary.BigEndian.PutUint32(rid[4:], w.epoch)

	if w.newHash != nil {
		// HMAC over the replay ID, the header and the body; on the wire it
		// sits between the session ID and the replay ID.
		mac := hmac.New(w.newHash, w.sendKey)
		mac.Write(rid[:])
		mac.Write(head)
		mac.Write(body)
		out := append(head, mac.Sum(nil)...)
		out = append(out, rid[:]...)
		return append(out, body...)
	}

	// tls-crypt: the tag is the HMAC-SHA256 of the header, the replay ID and
	// the plain body, and its first 16 bytes are the AES-256-CTR IV.
	mac := hmac.New(sha256.New, w.sendMAC)
	mac.Write(head)
	mac.Write(rid[:])
	mac.Write(body)
	tag := mac.Sum(nil)
	out := append(head, rid[:]...)
	out = append(out, tag...)
	enc := make([]byte, len(body))
	cipher.NewCTR(w.sendCipher, tag[:aes.BlockSize]).XORKeyStream(enc, body)
	return append(out, enc...)
}

var errBadAuth = errors.New("control packet failed authentication")

// unwrap checks and decodes a control packet from the wire.
func (w *wrapper) unwrap(b []byte) (*controlPacket, error) {
	if len(b) < 9 {
		return nil, errors.New("short control packet")
	}
	p := &controlPacket{op: b[0] >> 3, keyID: b[0] & 7, sessionID: binary.BigEndian.Uint64(b[1:9])}
	head, rest := b[:9], b[9:]
	var body []byte
	switch {
	case w.newHash != nil:
		n := w.newHash().Size()
		if len(rest) < n+8 {
			return nil, errors.New("short control packet")
		}
		got, rid := rest[:n], rest[n:n+8]
		body = rest[n+8:]
		mac := hmac.New(w.newHash, w.recvKey)
		mac.Write(rid)
		mac.Write(head)
		mac.Write(body)
		if !hmac.Equal(got, mac.Sum(nil)) {
			return nil, errBadAuth
		}
		if !w.replay.accept(replayID(rid), time.Now()) {
			return nil, errReplay
		}
	case w.recvCipher != nil:
		if len(rest) < 8+32 {
			return nil, errors.New("short control packet")
		}
		rid, tag := rest[:8], rest[8:40]
		body = make([]byte, len(rest)-40)
		cipher.NewCTR(w.recvCipher, tag[:aes.BlockSize]).XORKeyStream(body, rest[40:])
		mac := hmac.New(sha256.New, w.recvMAC)
		mac.Write(head)
		mac.Write(rid)
		mac.Write(body)
		if !hmac.Equal(tag, mac.Sum(nil)) {
			return nil, errBadAuth
		}
		if !w.replay.accept(replayID(rid), time.Now()) {
			return nil, errReplay
		}
	default:
		body = rest
	}
	if err := parseBody(p, body); err != nil {
		return nil, err
	}
	return p, nil
}

// replayID turns a packet ID and timestamp into one counter, the timestamp
// being the more significant half.
func replayID(rid []byte) uint64 {
	return uint64(binary.BigEndian.Uint32(rid[4:]))<<32 | uint64(binary.BigEndian.Uint32(rid))
}

var errReplay = errors.New("replayed packet")

// replayWindow is a sliding window over packet IDs: a new highest ID is
// accepted, an older one only once, within 64 of the highest, and within 15
// seconds of when the highest arrived.
type replayWindow struct {
	highest uint64
	seen    uint64 // bit i is set when highest-i arrived
	at      time.Time
}

const replayAge = 15 * time.Second

func (w *replayWindow) accept(id uint64, now time.Time) bool {
	if id > w.highest || w.seen == 0 {
		shift := id - w.highest
		switch {
		case w.seen == 0:
			w.seen = 1
		case shift >= 64:
			w.seen = 1
		default:
			w.seen = w.seen<<shift | 1
		}
		w.highest, w.at = id, now
		return true
	}
	diff := w.highest - id
	if diff >= 64 || now.Sub(w.at) > replayAge || w.seen&(1<<diff) != 0 {
		return false
	}
	w.seen |= 1 << diff
	return true
}
