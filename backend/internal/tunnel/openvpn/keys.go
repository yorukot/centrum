package openvpn

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"runtime"
	"slices"
	"strings"
)

// keySource is this side's randoms of the key method 2 exchange. Only the
// legacy key derivation uses them; with tls-ekm they are sent but unused.
type keySource struct {
	preMaster [48]byte
	random1   [32]byte
	random2   [32]byte
}

func newKeySource() keySource {
	var k keySource
	rand.Read(k.preMaster[:])
	rand.Read(k.random1[:])
	rand.Read(k.random2[:])
	return k
}

// message encodes the client's key method 2 message: four zero bytes, the
// method, the randoms, then the options string, the username, the password
// and the peer info, each with a 16-bit length that counts its NUL.
func (k *keySource) message(options, username, password, peerInfo string) []byte {
	b := []byte{0, 0, 0, 0, 2}
	b = append(b, k.preMaster[:]...)
	b = append(b, k.random1[:]...)
	b = append(b, k.random2[:]...)
	for _, s := range []string{options, username, password, peerInfo} {
		if s == "" {
			b = binary.BigEndian.AppendUint16(b, 0)
			continue
		}
		b = binary.BigEndian.AppendUint16(b, uint16(len(s)+1))
		b = append(b, s...)
		b = append(b, 0)
	}
	return b
}

// serverRandoms reads random1 and random2 from the server's key method 2
// message, which has no pre-master secret.
func serverRandoms(b []byte) (random1, random2 [32]byte, err error) {
	if len(b) < 5+64 || b[0]|b[1]|b[2]|b[3] != 0 || b[4] != 2 {
		return random1, random2, errors.New("the server's key exchange message is not key method 2")
	}
	copy(random1[:], b[5:37])
	copy(random2[:], b[37:69])
	return random1, random2, nil
}

// legacyKeys derives the 256 bytes of data channel key material with the TLS
// 1.0 PRF, for servers that don't do tls-ekm.
func legacyKeys(client *keySource, serverRandom1, serverRandom2 [32]byte, clientSID, serverSID uint64) []byte {
	seed := append(client.random1[:], serverRandom1[:]...)
	master := prf10(client.preMaster[:], "OpenVPN master secret", seed, 48)
	seed = append(client.random2[:], serverRandom2[:]...)
	seed = binary.BigEndian.AppendUint64(seed, clientSID)
	seed = binary.BigEndian.AppendUint64(seed, serverSID)
	return prf10(master, "OpenVPN key expansion", seed, 256)
}

// prf10 is the TLS 1.0 PRF of RFC 2246: P_MD5 over the first half of the
// secret XOR P_SHA1 over the second half.
func prf10(secret []byte, label string, seed []byte, n int) []byte {
	labelSeed := append([]byte(label), seed...)
	half := (len(secret) + 1) / 2
	out := pHash(md5.New, secret[:half], labelSeed, n)
	sha := pHash(sha1.New, secret[len(secret)-half:], labelSeed, n)
	for i := range out {
		out[i] ^= sha[i]
	}
	return out
}

// pHash is P_hash of RFC 2246: HMAC(secret, A(i) + seed) for A(i) =
// HMAC(secret, A(i-1)) and A(0) = seed.
func pHash(newHash func() hash.Hash, secret, seed []byte, n int) []byte {
	out := make([]byte, 0, n)
	a := seed
	for len(out) < n {
		h := hmac.New(newHash, secret)
		h.Write(a)
		a = h.Sum(nil)
		h.Reset()
		h.Write(a)
		h.Write(seed)
		out = h.Sum(out)
	}
	return out[:n]
}

// The IV_PROTO bits this client sets: peer-id (bit 1), a push reply without a
// push request (bit 2), and key derivation with tls-ekm (bit 3).
const (
	ivProto    = 1<<1 | 1<<2 | ivProtoEKM
	ivProtoEKM = 1 << 3
)

// peerInfo is the IV_ variables the client announces.
func peerInfo(cfg *Config) string {
	plat := runtime.GOOS
	switch plat {
	case "darwin":
		plat = "mac"
	case "windows":
		plat = "win"
	}
	proto := ivProto
	if cfg.legacyKeys {
		proto &^= ivProtoEKM
	}
	lines := []string{
		"IV_VER=2.6.0",
		"IV_PLAT=" + plat,
		fmt.Sprintf("IV_PROTO=%d", proto),
		"IV_CIPHERS=" + strings.Join(cfg.dataCiphers, ":"),
		"IV_LZO_STUB=1",
		"IV_COMP_STUB=1",
		"IV_COMP_STUBv2=1",
	}
	if slices.Contains(cfg.dataCiphers, "AES-128-GCM") && slices.Contains(cfg.dataCiphers, "AES-256-GCM") {
		lines = append(lines, "IV_NCP=2")
	}
	return strings.Join(lines, "\n") + "\n"
}

// optionsString is the occ string servers compare with their own and only
// warn about.
func optionsString(cfg *Config, network string) string {
	proto := "UDPv4"
	if strings.HasPrefix(network, "tcp") {
		proto = "TCPv4_CLIENT"
	}
	cipher := cfg.fallback
	if cipher == "" {
		cipher = cfg.dataCiphers[0]
	}
	parts := []string{"V4", "dev-type tun", fmt.Sprintf("link-mtu %d", cfg.mtu+59), fmt.Sprintf("tun-mtu %d", cfg.mtu), "proto " + proto}
	if cfg.comp != compNone {
		parts = append(parts, "comp-lzo")
	}
	parts = append(parts, "cipher "+cipher, "auth "+cfg.auth, fmt.Sprintf("keysize %d", 8*dataCipherSpecs[cipher].keyLen))
	if cfg.tlsAuth != nil {
		parts = append(parts, "tls-auth")
	}
	return strings.Join(append(parts, "key-method 2", "tls-client"), ",")
}
