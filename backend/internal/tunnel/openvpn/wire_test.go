package openvpn

import (
	"bytes"
	"crypto/rand"
	"errors"
	"slices"
	"testing"
	"time"
)

// swapHalves returns a static key with its two halves swapped: what the
// server uses with tls-crypt, as it sends with the half the client receives
// with.
func swapHalves(key []byte) []byte {
	return append(slices.Clone(key[128:]), key[:128]...)
}

func TestWrapperRoundTrip(t *testing.T) {
	key := make([]byte, 256)
	rand.Read(key)
	tests := []struct {
		name           string
		client, server *Config
	}{
		{"plain", &Config{}, &Config{}},
		{"tls-auth SHA1, key-direction", &Config{tlsAuth: key, auth: "SHA1", keyDirection: 1}, &Config{tlsAuth: key, auth: "SHA1", keyDirection: 0}},
		{"tls-auth SHA256, no direction", &Config{tlsAuth: key, auth: "SHA256", keyDirection: -1}, &Config{tlsAuth: key, auth: "SHA256", keyDirection: -1}},
		{"tls-auth SHA512, key-direction", &Config{tlsAuth: key, auth: "SHA512", keyDirection: 1}, &Config{tlsAuth: key, auth: "SHA512", keyDirection: 0}},
		{"tls-crypt", &Config{tlsCrypt: key}, &Config{tlsCrypt: swapHalves(key)}},
	}
	packets := []*controlPacket{
		{op: opControlHardResetClient, sessionID: 0x1122334455667788},
		{op: opControlV1, keyID: 2, sessionID: 1, acks: []uint32{4, 5}, peerID: 0xaabbccdd, id: 9, payload: []byte("tls record")},
		{op: opAckV1, sessionID: 1, acks: []uint32{7}, peerID: 3},
	}
	for _, tt := range tests {
		client, server := newWrapper(tt.client), newWrapper(tt.server)
		for _, p := range packets {
			wire := client.wrap(p)
			got, err := server.unwrap(wire)
			if err != nil {
				t.Errorf("%s: unwrap op %d: %v", tt.name, p.op, err)
				continue
			}
			if got.op != p.op || got.keyID != p.keyID || got.sessionID != p.sessionID || !slices.Equal(got.acks, p.acks) ||
				got.peerID != p.peerID || got.id != p.id || !bytes.Equal(got.payload, p.payload) {
				t.Errorf("%s: got %+v, want %+v", tt.name, got, p)
			}
			if tt.name == "plain" {
				continue
			}
			// A replay fails, as does a change to any byte.
			if _, err := server.unwrap(wire); !errors.Is(err, errReplay) {
				t.Errorf("%s: a replay gave %v", tt.name, err)
			}
			for i := range wire {
				bad := slices.Clone(wire)
				bad[i] ^= 0x10
				if _, err := newWrapper(tt.server).unwrap(bad); err == nil {
					t.Errorf("%s: a change to byte %d was accepted", tt.name, i)
				}
			}
		}
		// The server's answers reach the client.
		if tt.name != "plain" {
			if _, err := client.unwrap(server.wrap(packets[1])); err != nil {
				t.Errorf("%s: server to client: %v", tt.name, err)
			}
			// With a direction, the client can't read its own packets.
			if tt.client.keyDirection == 1 || tt.client.tlsCrypt != nil {
				if _, err := newWrapper(tt.client).unwrap(client.wrap(packets[1])); !errors.Is(err, errBadAuth) {
					t.Errorf("%s: the client accepted its own packet: %v", tt.name, err)
				}
			}
		}
	}
}

func TestParseBodyShort(t *testing.T) {
	full := (&controlPacket{op: opControlV1, acks: []uint32{1, 2}, peerID: 5, id: 3}).body()
	for n := range len(full) {
		if err := parseBody(&controlPacket{op: opControlV1}, full[:n]); err == nil {
			t.Errorf("parsed %d of %d bytes", n, len(full))
		}
	}
}

func TestReplayWindow(t *testing.T) {
	var w replayWindow
	now := time.Unix(1000, 0)
	steps := []struct {
		id   uint64
		want bool
	}{
		{5, true},
		{5, false}, // duplicate
		{3, true},  // late, inside the window
		{3, false},
		{6, true},
		{100, true},  // a jump forward
		{37, true},   // 63 behind
		{36, false},  // 64 behind: outside the window
		{6, false},   // forgotten after the jump, so refused
		{100, false}, // duplicate of the highest
		{101, true},
	}
	for i, s := range steps {
		if got := w.accept(s.id, now); got != s.want {
			t.Errorf("step %d: accept(%d) = %v, want %v", i, s.id, got, s.want)
		}
	}
	// A late packet more than 15 seconds after the highest arrived is refused.
	if w.accept(99, now.Add(16*time.Second)) {
		t.Error("accepted a packet 16 seconds late")
	}
	if !w.accept(99, now.Add(14*time.Second)) {
		t.Error("refused a packet 14 seconds late")
	}
	// The timestamp is the more significant half of a replay ID.
	if replayID([]byte{0, 0, 0, 9, 0, 0, 0, 1}) <= replayID([]byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0}) {
		t.Error("a later timestamp does not make a higher replay ID")
	}
}
