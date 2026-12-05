package openvpn

import (
	"slices"
	"time"
)

// The reliability layer gives each key state's control messages ordered,
// reliable delivery over UDP. Every message has a packet ID; the receiver
// acknowledges each one, the sender retransmits with a doubling timeout until
// it is acknowledged, and the receiver delivers the messages in order.
const (
	sendWindow = 6  // messages in flight
	recvWindow = 16 // messages buffered ahead of the next one expected
	initialRTO = time.Second
	maxRTO     = 8 * time.Second
	ackLimit   = 8 // acknowledgements in one ACK_V1; other packets carry 4
)

type message struct {
	op      byte
	payload []byte
}

type outgoing struct {
	message
	id  uint32
	due time.Time // zero until first sent
	rto time.Duration
}

type reliable struct {
	nextID   uint32
	inflight []*outgoing
	queue    []message

	expect uint32
	early  map[uint32]message
	acks   []uint32 // received IDs not acknowledged yet
}

func (r *reliable) send(op byte, payload []byte) {
	r.queue = append(r.queue, message{op: op, payload: payload})
}

// due returns the messages to send now: queued ones as the window allows,
// and those whose acknowledgement is overdue.
func (r *reliable) due(now time.Time) []*outgoing {
	for len(r.queue) > 0 && len(r.inflight) < sendWindow {
		r.inflight = append(r.inflight, &outgoing{message: r.queue[0], id: r.nextID})
		r.queue = r.queue[1:]
		r.nextID++
	}
	var out []*outgoing
	for _, o := range r.inflight {
		switch {
		case o.due.IsZero():
			o.rto = initialRTO
		case now.Before(o.due):
			continue
		default:
			o.rto = min(2*o.rto, maxRTO)
		}
		o.due = now.Add(o.rto)
		out = append(out, o)
	}
	return out
}

// acked removes acknowledged messages from the window.
func (r *reliable) acked(ids []uint32) {
	r.inflight = slices.DeleteFunc(r.inflight, func(o *outgoing) bool { return slices.Contains(ids, o.id) })
}

// delivered reports whether the message with this ID was sent and
// acknowledged.
func (r *reliable) delivered(id uint32) bool {
	return id < r.nextID && !slices.ContainsFunc(r.inflight, func(o *outgoing) bool { return o.id == id })
}

// receive takes a message from the peer and returns the messages that are
// now in order. A duplicate is acknowledged again, since the first
// acknowledgement may have been lost; one too far ahead is dropped unacknowledged.
func (r *reliable) receive(id uint32, m message) []message {
	if id >= r.expect+recvWindow {
		return nil
	}
	if !slices.Contains(r.acks, id) {
		r.acks = append(r.acks, id)
	}
	if id < r.expect {
		return nil
	}
	if r.early == nil {
		r.early = map[uint32]message{}
	}
	r.early[id] = m
	var in []message
	for {
		m, ok := r.early[r.expect]
		if !ok {
			return in
		}
		delete(r.early, r.expect)
		in = append(in, m)
		r.expect++
	}
}

// takeAcks removes and returns up to n pending acknowledgements.
func (r *reliable) takeAcks(n int) []uint32 {
	n = min(n, len(r.acks))
	acks := slices.Clone(r.acks[:n])
	r.acks = r.acks[n:]
	return acks
}
