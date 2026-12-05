package openvpn

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"net"
	"strings"
	"testing"
)

// recordingConn keeps everything read from the connection.
type recordingConn struct {
	net.Conn
	read []byte
}

func (c *recordingConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.read = append(c.read, b[:n]...)
	return n, err
}

// TestPRF10MatchesTLS10 checks prf10 against Go's TLS 1.0 exporter, which
// is PRF(master secret, label, client random + server random).
func TestPRF10MatchesTLS10(t *testing.T) {
	p := newTestPKI(t)
	cert, err := tls.X509KeyPair([]byte(p.serverCert), []byte(p.serverKey))
	if err != nil {
		t.Fatal(err)
	}
	cc, sc := net.Pipe()
	defer cc.Close()
	defer sc.Close()
	var keyLog bytes.Buffer
	rec := &recordingConn{Conn: cc}
	server := tls.Server(sc, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS10})
	client := tls.Client(rec, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS10, KeyLogWriter: &keyLog})
	go server.Handshake()
	if err := client.Handshake(); err != nil {
		t.Fatal(err)
	}
	state := client.ConnectionState()
	if state.Version != tls.VersionTLS10 {
		t.Fatalf("negotiated TLS version %#x", state.Version)
	}
	want, err := state.ExportKeyingMaterial("EXPORTER-Centrum-test", nil, 100)
	if err != nil {
		t.Fatal(err)
	}

	// CLIENT_RANDOM <client random> <master secret>
	fields := strings.Fields(keyLog.String())
	if len(fields) != 3 || fields[0] != "CLIENT_RANDOM" {
		t.Fatalf("key log %q", keyLog.String())
	}
	clientRandom, _ := hex.DecodeString(fields[1])
	master, _ := hex.DecodeString(fields[2])
	// The server's first record is its ServerHello: a 5-byte record header,
	// a 4-byte handshake header and the version, then the random.
	serverRandom := rec.read[11:43]
	got := prf10(master, "EXPORTER-Centrum-test", append(clientRandom, serverRandom...), 100)
	if !bytes.Equal(got, want) {
		t.Errorf("prf10 = %x\nwant      %x", got, want)
	}
}

// TestLegacyKeys checks the key expansion against a value from an
// independent implementation of the TLS 1.0 PRF (Python's hmac). The real
// OpenVPN server of the interop test agrees with it too.
func TestLegacyKeys(t *testing.T) {
	var client keySource
	var serverRandom1, serverRandom2 [32]byte
	for i := range 48 {
		client.preMaster[i] = byte(i)
	}
	for i := range 32 {
		client.random1[i] = byte(0x40 + i)
		client.random2[i] = byte(0x60 + i)
		serverRandom1[i] = byte(0x80 + i)
		serverRandom2[i] = byte(0xa0 + i)
	}
	keys := legacyKeys(&client, serverRandom1, serverRandom2, 0x0102030405060708, 0x1112131415161718)
	if len(keys) != 256 {
		t.Fatalf("%d bytes of key material", len(keys))
	}
	if got, want := hex.EncodeToString(keys[:32]), "5f55fce5fcbf1345f7287765e26b01f71d17712425900e1adf7f5752a3f26131"; got != want {
		t.Errorf("first 32 bytes %s, want %s", got, want)
	}
	sum := sha256.Sum256(keys)
	if got, want := hex.EncodeToString(sum[:]), "fbd45cfc0461d850dc2afd655ccc4b936eea6607485c99fbab5a46c8ec83a99f"; got != want {
		t.Errorf("SHA-256 %s, want %s", got, want)
	}
}

func TestKeyMethod2Message(t *testing.T) {
	k := newKeySource()
	b := k.message("V4,dev-type tun", "", "pw", "IV_VER=2.6.0\n")
	if !bytes.Equal(b[:5], []byte{0, 0, 0, 0, 2}) || !bytes.Equal(b[5:53], k.preMaster[:]) {
		t.Fatal("bad header or pre-master secret")
	}
	if !bytes.Equal(b[53:85], k.random1[:]) || !bytes.Equal(b[85:117], k.random2[:]) {
		t.Fatal("bad randoms")
	}
	// Each string has a length that counts its NUL; an empty one is just a
	// zero length.
	rest := b[117:]
	var got []string
	for len(rest) > 0 {
		n := int(binary.BigEndian.Uint16(rest))
		rest = rest[2:]
		if n == 0 {
			got = append(got, "")
			continue
		}
		if rest[n-1] != 0 {
			t.Fatalf("string %d has no NUL", len(got))
		}
		got = append(got, string(rest[:n-1]))
		rest = rest[n:]
	}
	if want := []string{"V4,dev-type tun", "", "pw", "IV_VER=2.6.0\n"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("strings %q, want %q", got, want)
	}

	// The server's message has no pre-master secret.
	server := append([]byte{0, 0, 0, 0, 2}, bytes.Repeat([]byte{1}, 32)...)
	server = append(server, bytes.Repeat([]byte{2}, 32)...)
	server = append(server, 0, 0)
	r1, r2, err := serverRandoms(server)
	if err != nil || r1[0] != 1 || r2[31] != 2 {
		t.Errorf("serverRandoms: %v", err)
	}
	if _, _, err := serverRandoms(server[:60]); err == nil {
		t.Error("serverRandoms accepted a short message")
	}
	server[4] = 1
	if _, _, err := serverRandoms(server); err == nil {
		t.Error("serverRandoms accepted key method 1")
	}
}

func TestPeerInfo(t *testing.T) {
	cfg := &Config{dataCiphers: []string{"AES-256-GCM", "AES-128-GCM", "CHACHA20-POLY1305"}}
	info := peerInfo(cfg)
	for _, want := range []string{"IV_PROTO=14\n", "IV_CIPHERS=AES-256-GCM:AES-128-GCM:CHACHA20-POLY1305\n", "IV_NCP=2\n", "IV_LZO_STUB=1\n", "IV_COMP_STUB=1\n"} {
		if !strings.Contains(info, want) {
			t.Errorf("peer info lacks %q:\n%s", want, info)
		}
	}
	cfg = &Config{dataCiphers: []string{"AES-128-CBC"}, legacyKeys: true}
	info = peerInfo(cfg)
	if !strings.Contains(info, "IV_PROTO=6\n") || strings.Contains(info, "IV_NCP") {
		t.Errorf("peer info without tls-ekm or both GCM ciphers:\n%s", info)
	}
}
