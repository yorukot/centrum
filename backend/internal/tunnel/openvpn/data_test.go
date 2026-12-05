package openvpn

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// peerKeys returns a client's data key and the server's for the same
// material: the server encrypts with the client's decryption keys.
func peerKeys(t *testing.T, name, auth string, peerID int) (client, server *dataKey) {
	t.Helper()
	material := make([]byte, 256)
	rand.Read(material)
	client, err := newDataKey(material, name, auth, 1, peerID)
	if err != nil {
		t.Fatal(err)
	}
	server, err = newDataKey(swapHalves(material), name, auth, 1, peerID)
	if err != nil {
		t.Fatal(err)
	}
	return client, server
}

func TestDataRoundTrip(t *testing.T) {
	tests := []struct{ name, auth string }{
		{"AES-128-GCM", ""},
		{"AES-192-GCM", ""},
		{"AES-256-GCM", ""},
		{"CHACHA20-POLY1305", ""},
		{"AES-128-CBC", "SHA1"},
		{"AES-128-CBC", "SHA256"},
		{"AES-192-CBC", "SHA512"},
		{"AES-256-CBC", "SHA512"},
	}
	now := time.Now()
	for _, tt := range tests {
		for _, peerID := range []int{-1, 0x123456} {
			t.Run(fmt.Sprintf("%s-%s-%d", tt.name, tt.auth, peerID), func(t *testing.T) {
				client, server := peerKeys(t, tt.name, tt.auth, peerID)
				for _, size := range []int{0, 1, 15, 16, 17, 1400} {
					payload := make([]byte, size)
					rand.Read(payload)
					pkt := client.seal(payload)
					wantOp := byte(opDataV1)
					if peerID >= 0 {
						wantOp = opDataV2
						if !bytes.Equal(pkt[1:4], []byte{0x12, 0x34, 0x56}) {
							t.Errorf("peer ID bytes %x", pkt[1:4])
						}
					}
					if pkt[0] != wantOp<<3|1 {
						t.Errorf("first byte %#x", pkt[0])
					}
					got, err := server.open(pkt, now)
					if err != nil || !bytes.Equal(got, payload) {
						t.Fatalf("size %d: %v", size, err)
					}
					if _, err := server.open(pkt, now); !errors.Is(err, errReplay) {
						t.Errorf("size %d: a replay gave %v", size, err)
					}
					back, err := client.open(server.seal(payload), now)
					if err != nil || !bytes.Equal(back, payload) {
						t.Errorf("size %d, server to client: %v", size, err)
					}
				}
				// A change to any byte after the header fails. The opcode's
				// byte selects the key before open is called; the peer ID is
				// authenticated only by the AEAD ciphers, as CBC's HMAC
				// covers only the IV and the ciphertext.
				pkt := client.seal([]byte("an IP packet"))
				start := 1
				if client.encAEAD == nil {
					start = len(client.header())
				}
				for i := start; i < len(pkt); i++ {
					bad := slices.Clone(pkt)
					bad[i] ^= 0x01
					if _, err := server.open(bad, now); err == nil {
						t.Errorf("a change to byte %d was accepted", i)
					}
				}
				// The client can't open its own packets: the directions have
				// their own keys.
				if _, err := client.open(client.seal([]byte("x")), now); err == nil {
					t.Error("a packet opened with the sender's own key")
				}
			})
		}
	}
}

func TestDataReplayOutOfOrder(t *testing.T) {
	client, server := peerKeys(t, "AES-256-GCM", "", 0)
	var pkts [][]byte
	for range 5 {
		pkts = append(pkts, client.seal([]byte("p")))
	}
	now := time.Now()
	for _, i := range []int{1, 0, 4, 2, 3} {
		if _, err := server.open(pkts[i], now); err != nil {
			t.Errorf("packet %d out of order: %v", i, err)
		}
	}
	if _, err := server.open(pkts[2], now); !errors.Is(err, errReplay) {
		t.Errorf("replayed packet 2: %v", err)
	}
}

func TestCompressionFraming(t *testing.T) {
	payloads := [][]byte{{}, {0x45}, {0x45, 0, 0, 1, 2}, {stubV2Escape, 1, 2}, {noCompress}, {lzoCompressed, 9}}
	for _, c := range []compression{compNone, compLZO, compStub, compStubV2} {
		for _, p := range payloads {
			framed := c.frame(slices.Clone(p))
			got, err := c.unframe(framed)
			if err != nil || !bytes.Equal(got, p) {
				t.Errorf("compression %d, payload %x: framed %x, unframed %x, %v", c, p, framed, got, err)
			}
		}
	}
	if got := compLZO.frame([]byte{0x45, 1}); !bytes.Equal(got, []byte{noCompress, 0x45, 1}) {
		t.Errorf("comp-lzo framed %x", got)
	}
	if got := compStub.frame([]byte{0x45, 1, 2}); !bytes.Equal(got, []byte{noCompressSwap, 1, 2, 0x45}) {
		t.Errorf("compress stub framed %x", got)
	}
	if got := compStubV2.frame([]byte{0x45, 1}); !bytes.Equal(got, []byte{0x45, 1}) {
		t.Errorf("compress stub-v2 framed %x", got)
	}

	// The server may still compress with LZO.
	compressed, _ := hex.DecodeString("1a" + hex.EncodeToString([]byte("abcdefghi")) + "110000")
	for _, c := range []compression{compLZO, compStub} {
		got, err := c.unframe(append([]byte{lzoCompressed}, compressed...))
		if err != nil || string(got) != "abcdefghi" {
			t.Errorf("compression %d, LZO packet: %q, %v", c, got, err)
		}
	}
	for _, bad := range [][]byte{{}, {0x42, 1}} {
		if _, err := compLZO.unframe(bad); err == nil {
			t.Errorf("comp-lzo accepted %x", bad)
		}
	}
	if _, err := compStubV2.unframe([]byte{stubV2Escape, 3, 1}); err == nil {
		t.Error("stub-v2 accepted LZ4")
	}
}
