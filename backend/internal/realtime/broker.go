// Package realtime is the in-process, per-team publish/subscribe broker behind
// GET /api/v1/events (Server-Sent Events for web sessions).
//
// Domains publish small events AFTER their transaction commits:
//
//	if err := d.InTx(ctx, func(q *store.Queries) error { ... }); err != nil { ... }
//	d.Broker.Publish(realtime.MessageCreated(teamID, competitionID, challengeID, msg))
//
// Publish never blocks. A subscriber that falls behind is disconnected (its
// channel is closed); the browser reconnects and refetches. There is no replay.
package realtime

import (
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
)

// EventType names an event (the SSE "event:" field).
type EventType string

const (
	TypeMessageCreated       EventType = "message.created"
	TypeParticipationUpdated EventType = "participation.updated"
	TypeChallengeUpdated     EventType = "challenge.updated"
	TypeChallengeCreated     EventType = "challenge.created"
	TypeSyncCompleted        EventType = "sync.completed"
	TypeAttachmentCreated    EventType = "attachment.created"
	TypeChallengeMerged      EventType = "challenge.merged"
	TypeChallengeUnmerged    EventType = "challenge.unmerged"
	TypePromptUpdated        EventType = "prompt.updated"
	TypeAgentAssigned        EventType = "agent.assigned"
	TypeFlagCreated          EventType = "flag.created"
	TypeFlagUpdated          EventType = "flag.updated"
	TypeAgentUpdated         EventType = "agent.updated"
	TypeSupervisorMessage    EventType = "supervisor.message.created"
)

// Event is one realtime event; it serialises as the RealtimeEvent schema.
// Build events with the constructors in events.go.
type Event struct {
	ID            string     `json:"id"`
	Type          EventType  `json:"type"`
	TeamID        uuid.UUID  `json:"team_id"`
	CompetitionID *uuid.UUID `json:"competition_id"`
	ChallengeID   *uuid.UUID `json:"challenge_id"`
	CreatedAt     time.Time  `json:"created_at"`
	Data          any        `json:"data"`
}

// DefaultBufferSize is the per-subscriber channel capacity.
const DefaultBufferSize = 256

// Broker fans events out to the subscribers of a team. Safe for concurrent use.
type Broker struct {
	mu         sync.Mutex
	subs       map[uuid.UUID]map[*Subscription]struct{}
	seq        uint64
	bufferSize int
	closed     bool
	now        func() time.Time
	prepare    func(data any) any
}

// SetPrepare installs fn to rewrite every event's Data once, before it is
// delivered (app.New uses it to fill avatar URLs). fn must not modify its
// argument. Call it before the first Publish.
func (b *Broker) SetPrepare(fn func(data any) any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prepare = fn
}

// NewBroker returns a broker with DefaultBufferSize.
func NewBroker() *Broker {
	return NewBrokerWithBuffer(DefaultBufferSize)
}

// NewBrokerWithBuffer returns a broker whose subscribers buffer size events.
func NewBrokerWithBuffer(size int) *Broker {
	if size < 1 {
		size = 1
	}
	return &Broker{subs: map[uuid.UUID]map[*Subscription]struct{}{}, bufferSize: size, now: time.Now}
}

// Subscription receives the events of one team.
type Subscription struct {
	teamID  uuid.UUID
	ch      chan Event
	broker  *Broker
	closed  bool // guarded by broker.mu
	dropped bool // guarded by broker.mu
}

// Events is closed when the subscription ends (Close, overflow, broker Close).
func (s *Subscription) Events() <-chan Event { return s.ch }

// Close unsubscribes. Safe to call more than once.
func (s *Subscription) Close() {
	s.broker.mu.Lock()
	defer s.broker.mu.Unlock()
	s.broker.removeLocked(s)
}

// Dropped reports whether the subscription was closed because it fell behind.
func (s *Subscription) Dropped() bool {
	s.broker.mu.Lock()
	defer s.broker.mu.Unlock()
	return s.dropped
}

// Subscribe registers a subscriber for teamID. After the broker is closed the
// returned subscription's channel is already closed.
func (b *Broker) Subscribe(teamID uuid.UUID) *Subscription {
	s := &Subscription{teamID: teamID, ch: make(chan Event, b.bufferSize), broker: b}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		s.closed = true
		close(s.ch)
		return s
	}
	set := b.subs[teamID]
	if set == nil {
		set = map[*Subscription]struct{}{}
		b.subs[teamID] = set
	}
	set[s] = struct{}{}
	return s
}

// Publish delivers ev to the subscribers of ev.TeamID without blocking on
// them (the SetPrepare hook may run a short, cached database lookup first). It
// assigns ev.ID and, when zero, ev.CreatedAt. Call it after commit.
func (b *Broker) Publish(ev Event) {
	b.mu.Lock()
	prepare := b.prepare
	b.mu.Unlock()
	if prepare != nil && ev.Data != nil {
		ev.Data = prepare(ev.Data)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.seq++
	ev.ID = strconv.FormatUint(b.seq, 10)
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = b.now().UTC()
	}
	for s := range b.subs[ev.TeamID] {
		select {
		case s.ch <- ev:
		default:
			s.dropped = true
			b.removeLocked(s)
		}
	}
}

// SubscriberCount returns the number of subscribers of teamID (for tests and metrics).
func (b *Broker) SubscriberCount(teamID uuid.UUID) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs[teamID])
}

// Close ends every subscription; later publishes are ignored.
func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for _, set := range b.subs {
		for s := range set {
			b.removeLocked(s)
		}
	}
}

func (b *Broker) removeLocked(s *Subscription) {
	if s.closed {
		return
	}
	s.closed = true
	close(s.ch)
	if set := b.subs[s.teamID]; set != nil {
		delete(set, s)
		if len(set) == 0 {
			delete(b.subs, s.teamID)
		}
	}
}
