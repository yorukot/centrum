package openvpn

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// simPacket is what flies over the simulated link: a message with its ID, or
// only acknowledgements.
type simPacket struct {
	hasMsg bool
	id     uint32
	msg    message
	acks   []uint32
	at     int // the step it arrives
}

type simEnd struct {
	r   reliable
	got []string
}

// TestReliableLossyLink sends messages both ways over a link that loses,
// duplicates and reorders packets, and checks that each side receives all of
// the other's messages, in order.
func TestReliableLossyLink(t *testing.T) {
	for _, seed := range []uint64{1, 2, 3, 4, 5} {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rng := rand.New(rand.NewPCG(seed, seed))
			const n = 40
			ends := [2]*simEnd{{}, {}}
			for i := range n {
				ends[0].r.send(opControlV1, fmt.Appendf(nil, "a%d", i))
				ends[1].r.send(opControlV1, fmt.Appendf(nil, "b%d", i))
			}
			var links [2][]simPacket // links[i] carries packets to ends[i]
			transmit := func(to int, p simPacket, step int) {
				if rng.Float64() < 0.3 {
					return // lost
				}
				copies := 1
				if rng.Float64() < 0.1 {
					copies = 2 // duplicated
				}
				for range copies {
					p.at = step + 1 + rng.IntN(4) // delayed and so reordered
					links[to] = append(links[to], p)
				}
			}
			start := time.Unix(0, 0)
			step := 0
			for ; step < 5000; step++ {
				now := start.Add(time.Duration(step) * 100 * time.Millisecond)
				for i, e := range ends {
					// Deliver what arrives now.
					var later []simPacket
					for _, p := range links[i] {
						if p.at > step {
							later = append(later, p)
							continue
						}
						e.r.acked(p.acks)
						if p.hasMsg {
							for _, m := range e.r.receive(p.id, p.msg) {
								e.got = append(e.got, string(m.payload))
							}
						}
					}
					links[i] = later
					// Send what is due, with acknowledgements piggybacked, then
					// the rest of the acknowledgements on their own.
					peer := 1 - i
					for _, o := range e.r.due(now) {
						transmit(peer, simPacket{hasMsg: true, id: o.id, msg: o.message, acks: e.r.takeAcks(4)}, step)
					}
					for len(e.r.acks) > 0 {
						transmit(peer, simPacket{acks: e.r.takeAcks(ackLimit)}, step)
					}
				}
				if len(ends[0].got) == n && len(ends[1].got) == n && len(ends[0].r.inflight) == 0 && len(ends[1].r.inflight) == 0 {
					break
				}
			}
			for i, e := range ends {
				var want []string
				for j := range n {
					want = append(want, fmt.Sprintf("%c%d", 'b'-byte(i), j))
				}
				if !slices.Equal(e.got, want) {
					t.Errorf("end %d got %q, want %q", i, e.got, want)
				}
				if len(e.r.inflight) != 0 || len(e.r.queue) != 0 {
					t.Errorf("end %d still has %d messages unacknowledged", i, len(e.r.inflight)+len(e.r.queue))
				}
			}
			t.Logf("done after %d steps", step)
		})
	}
}

func TestReliableWindowAndBackoff(t *testing.T) {
	var r reliable
	for i := range 10 {
		r.send(opControlV1, []byte{byte(i)})
	}
	now := time.Unix(0, 0)
	out := r.due(now)
	if len(out) != sendWindow || out[0].id != 0 || out[sendWindow-1].id != sendWindow-1 {
		t.Fatalf("first send: %d messages", len(out))
	}
	if len(r.due(now.Add(500*time.Millisecond))) != 0 {
		t.Error("retransmitted before the timeout")
	}
	// The timeout doubles up to maxRTO.
	var gaps []time.Duration
	at := now
	for range 6 {
		next := r.inflight[0].due
		gaps = append(gaps, next.Sub(at))
		at = next
		if got := r.due(at); len(got) != sendWindow {
			t.Fatalf("retransmitted %d messages", len(got))
		}
	}
	if want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second, 8 * time.Second}; !slices.Equal(gaps, want) {
		t.Errorf("retransmission gaps %v, want %v", gaps, want)
	}
	// An acknowledgement opens the window for the next queued message.
	r.acked([]uint32{0, 2})
	if !r.delivered(0) || r.delivered(1) || r.delivered(8) {
		t.Error("delivered is wrong")
	}
	out = r.due(at)
	if ids := idsOf(out); !slices.Equal(ids, []uint32{6, 7}) {
		t.Errorf("after two acknowledgements sent %v, want the new 6 and 7", ids)
	}
}

func idsOf(out []*outgoing) []uint32 {
	var ids []uint32
	for _, o := range out {
		ids = append(ids, o.id)
	}
	return ids
}

func TestReliableReceive(t *testing.T) {
	var r reliable
	m := func(s string) message { return message{op: opControlV1, payload: []byte(s)} }
	if got := r.receive(1, m("one")); len(got) != 0 {
		t.Errorf("delivered %d messages out of order", len(got))
	}
	got := r.receive(0, m("zero"))
	if len(got) != 2 || string(got[0].payload) != "zero" || string(got[1].payload) != "one" {
		t.Errorf("got %v, want zero then one", got)
	}
	if acks := r.takeAcks(8); !slices.Equal(acks, []uint32{1, 0}) {
		t.Errorf("acks %v", acks)
	}
	// A duplicate is acknowledged again but not delivered again.
	if got := r.receive(0, m("zero")); len(got) != 0 {
		t.Error("delivered a duplicate")
	}
	if acks := r.takeAcks(8); !slices.Equal(acks, []uint32{0}) {
		t.Errorf("a duplicate was acknowledged with %v", acks)
	}
	// One too far ahead is dropped without an acknowledgement, so the peer
	// sends it again later.
	if got := r.receive(2+recvWindow, m("far")); len(got) != 0 || len(r.acks) != 0 {
		t.Error("a message beyond the window was kept")
	}
	// Acknowledgements leave in batches.
	for id := range uint32(10) {
		r.receive(2+id, m("x"))
	}
	if a, b := r.takeAcks(ackLimit), r.takeAcks(ackLimit); len(a) != ackLimit || len(b) != 10-ackLimit {
		t.Errorf("batches of %d and %d", len(a), len(b))
	}
}
