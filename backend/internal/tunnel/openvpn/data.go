package openvpn

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
)

type cipherSpec struct {
	keyLen int
	aead   bool
}

// dataCipherSpecs are the data channel ciphers this client supports.
var dataCipherSpecs = map[string]cipherSpec{
	"AES-128-GCM":       {keyLen: 16, aead: true},
	"AES-192-GCM":       {keyLen: 24, aead: true},
	"AES-256-GCM":       {keyLen: 32, aead: true},
	"CHACHA20-POLY1305": {keyLen: 32, aead: true},
	"AES-128-CBC":       {keyLen: 16},
	"AES-192-CBC":       {keyLen: 24},
	"AES-256-CBC":       {keyLen: 32},
}

// pingMagic is the payload of an OpenVPN keepalive ping, sent as a data
// packet; it is never an IP packet.
var pingMagic = []byte{0x2a, 0x18, 0x7b, 0xf3, 0x64, 0x1e, 0xb4, 0xcb, 0x07, 0xed, 0x2d, 0x0a, 0x98, 0x1f, 0xc7, 0x48}

// dataKey encrypts and decrypts data packets with the keys of one key ID.
// seal and open may run at the same time, but each on one goroutine at a
// time.
type dataKey struct {
	keyID  byte
	peerID int // -1 sends P_DATA_V1

	encAEAD, decAEAD   cipher.AEAD
	encIV, decIV       []byte // the implicit 8 bytes of the AEAD nonce
	encBlock, decBlock cipher.Block
	newHash            func() hash.Hash
	encMAC, decMAC     []byte

	sendID uint32 // the last packet ID sent
	replay replayWindow
}

// newDataKey slices the 256 bytes of key material: a cipher key and an HMAC
// key of 64 bytes for each direction, client to server first. Ciphers take
// the first bytes they need, and an AEAD cipher's implicit IV is the start of
// the HMAC key.
func newDataKey(material []byte, name, auth string, keyID byte, peerID int) (*dataKey, error) {
	spec, ok := dataCipherSpecs[name]
	if !ok {
		return nil, fmt.Errorf("the server chose the data cipher %s, which is not supported", name)
	}
	encKey, encMAC := material[0:spec.keyLen], material[64:128]
	decKey, decMAC := material[128:128+spec.keyLen], material[192:256]
	k := &dataKey{keyID: keyID, peerID: peerID}
	switch {
	case name == "CHACHA20-POLY1305":
		k.encAEAD, _ = chacha20poly1305.New(encKey)
		k.decAEAD, _ = chacha20poly1305.New(decKey)
		k.encIV, k.decIV = encMAC[:8], decMAC[:8]
	case spec.aead:
		k.encAEAD = newGCM(encKey)
		k.decAEAD = newGCM(decKey)
		k.encIV, k.decIV = encMAC[:8], decMAC[:8]
	default:
		k.encBlock, _ = aes.NewCipher(encKey)
		k.decBlock, _ = aes.NewCipher(decKey)
		k.newHash = digests[auth]
		n := k.newHash().Size()
		k.encMAC, k.decMAC = encMAC[:n], decMAC[:n]
	}
	return k, nil
}

func newGCM(key []byte) cipher.AEAD {
	b, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(b)
	return g
}

// header is the opcode, key ID and, with P_DATA_V2, the peer ID.
func (k *dataKey) header() []byte {
	if k.peerID < 0 {
		return []byte{opDataV1<<3 | k.keyID}
	}
	return []byte{opDataV2<<3 | k.keyID, byte(k.peerID >> 16), byte(k.peerID >> 8), byte(k.peerID)}
}

// seal encrypts one payload into a data packet.
func (k *dataKey) seal(payload []byte) []byte {
	head := k.header()
	k.sendID++
	id := binary.BigEndian.AppendUint32(make([]byte, 0, 4), k.sendID)
	if k.encAEAD != nil {
		// The packet ID and the implicit IV form the nonce, and the tag goes
		// before the ciphertext. P_DATA_V2 authenticates its header too.
		nonce := append(id, k.encIV...)
		ad := id
		if k.peerID >= 0 {
			ad = append(head, id...)
		}
		sealed := k.encAEAD.Seal(nil, nonce, payload, ad)
		tag := len(sealed) - k.encAEAD.Overhead()
		out := append(head, id...)
		out = append(out, sealed[tag:]...)
		return append(out, sealed[:tag]...)
	}
	// CBC: the HMAC, a random IV, then the packet ID and the payload,
	// encrypted with PKCS#7 padding. The HMAC covers the IV and the
	// ciphertext.
	plain := append(id, payload...)
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
	ct := make([]byte, aes.BlockSize+len(plain))
	rand.Read(ct[:aes.BlockSize])
	cipher.NewCBCEncrypter(k.encBlock, ct[:aes.BlockSize]).CryptBlocks(ct[aes.BlockSize:], plain)
	mac := hmac.New(k.newHash, k.encMAC)
	mac.Write(ct)
	out := append(head, mac.Sum(nil)...)
	return append(out, ct...)
}

var errBadData = errors.New("data packet failed authentication")

// open checks and decrypts a data packet.
func (k *dataKey) open(pkt []byte, now time.Time) ([]byte, error) {
	headLen := 1
	if pkt[0]>>3 == opDataV2 {
		headLen = 4
	}
	if len(pkt) < headLen {
		return nil, errors.New("short data packet")
	}
	head, body := pkt[:headLen], pkt[headLen:]
	var id uint32
	var plain []byte
	if k.decAEAD != nil {
		over := k.decAEAD.Overhead()
		if len(body) < 4+over {
			return nil, errors.New("short data packet")
		}
		nonce := append(body[:4:4], k.decIV...)
		ad := body[:4]
		if headLen == 4 {
			ad = append(head[:4:4], body[:4]...)
		}
		sealed := append(bytes.Clone(body[4+over:]), body[4:4+over]...)
		var err error
		if plain, err = k.decAEAD.Open(sealed[:0], nonce, sealed, ad); err != nil {
			return nil, errBadData
		}
		id = binary.BigEndian.Uint32(body)
	} else {
		n := len(k.decMAC)
		if len(body) < n+2*aes.BlockSize || (len(body)-n)%aes.BlockSize != 0 {
			return nil, errors.New("bad data packet length")
		}
		mac := hmac.New(k.newHash, k.decMAC)
		mac.Write(body[n:])
		if !hmac.Equal(body[:n], mac.Sum(nil)) {
			return nil, errBadData
		}
		iv, ct := body[n:n+aes.BlockSize], body[n+aes.BlockSize:]
		plain = make([]byte, len(ct))
		cipher.NewCBCDecrypter(k.decBlock, iv).CryptBlocks(plain, ct)
		pad := int(plain[len(plain)-1])
		if pad == 0 || pad > aes.BlockSize || len(plain) < 4+pad {
			return nil, errors.New("bad data packet padding")
		}
		plain = plain[:len(plain)-pad]
		id = binary.BigEndian.Uint32(plain)
		plain = plain[4:]
	}
	if !k.replay.accept(uint64(id), now) {
		return nil, errReplay
	}
	return plain, nil
}

// compression is the compression framing a data packet carries. This client
// never compresses; it frames packets as uncompressed and decompresses LZO.
type compression int

const (
	compNone   compression = iota
	compLZO                // comp-lzo or compress lzo: one byte before every packet
	compStub               // compress or compress stub: like LZO, with the first byte swapped to the end
	compStubV2             // compress stub-v2: no byte, unless a packet starts with 0x50
)

const (
	lzoCompressed  = 0x66
	noCompress     = 0xfa
	noCompressSwap = 0xfb
	stubV2Escape   = 0x50
)

// frame adds the compression framing to an outgoing payload.
func (c compression) frame(p []byte) []byte {
	switch c {
	case compLZO:
		return append([]byte{noCompress}, p...)
	case compStub:
		if len(p) == 0 {
			return []byte{noCompressSwap}
		}
		out := append([]byte{noCompressSwap}, p[1:]...)
		return append(out, p[0])
	case compStubV2:
		if len(p) > 0 && p[0] == stubV2Escape {
			return append([]byte{stubV2Escape, 0}, p...)
		}
	}
	return p
}

// unframe removes the compression framing from an incoming payload.
func (c compression) unframe(p []byte) ([]byte, error) {
	switch c {
	case compLZO, compStub:
		if len(p) == 0 {
			return nil, errors.New("empty data packet")
		}
		switch p[0] {
		case noCompress:
			return p[1:], nil
		case noCompressSwap:
			if len(p) == 1 {
				return p[1:], nil
			}
			out := append([]byte{p[len(p)-1]}, p[1:len(p)-1]...)
			return out, nil
		case lzoCompressed:
			return lzoDecompress(p[1:], 65536)
		}
		return nil, fmt.Errorf("unknown compression byte %#x", p[0])
	case compStubV2:
		if len(p) >= 2 && p[0] == stubV2Escape {
			if p[1] != 0 {
				return nil, fmt.Errorf("unsupported compression %#x", p[1])
			}
			return p[2:], nil
		}
	}
	return p, nil
}
