package realtime

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func recv(t *testing.T, s *Subscription) Event {
	t.Helper()
	select {
	case ev, ok := <-s.Events():
		if !ok {
			t.Fatal("subscription closed")
		}
		return ev
	case <-time.After(time.Second):
		t.Fatal("no event received")
	}
	return Event{}
}

func expectNone(t *testing.T, s *Subscription) {
	t.Helper()
	select {
	case ev, ok := <-s.Events():
		if ok {
			t.Fatalf("unexpected event %+v", ev)
		}
	default:
	}
}

func TestBrokerFanOutPerTeam(t *testing.T) {
	b := NewBroker()
	teamA, teamB := uuid.New(), uuid.New()
	a1, a2, bSub := b.Subscribe(teamA), b.Subscribe(teamA), b.Subscribe(teamB)
	if b.SubscriberCount(teamA) != 2 || b.SubscriberCount(teamB) != 1 {
		t.Fatal("unexpected subscriber counts")
	}

	ch := uuid.New()
	b.Publish(ChallengeUpdated(teamA, uuid.New(), ch, "status"))
	e1, e2 := recv(t, a1), recv(t, a2)
	expectNone(t, bSub)
	if e1.ID != "1" || e1.ID != e2.ID || e1.Type != TypeChallengeUpdated || *e1.ChallengeID != ch || e1.CreatedAt.IsZero() {
		t.Fatalf("unexpected event %+v", e1)
	}
	if data, ok := e1.Data.(ChallengeChange); !ok || len(data.Changed) != 1 || data.Changed[0] != "status" {
		t.Fatalf("unexpected data %#v", e1.Data)
	}

	b.Publish(ChallengeCreated(teamB, uuid.New(), uuid.New()))
	if ev := recv(t, bSub); ev.ID != "2" || ev.Type != TypeChallengeCreated {
		t.Fatalf("unexpected event %+v", ev)
	}
	expectNone(t, a1)

	a1.Close()
	a1.Close() // idempotent
	if _, ok := <-a1.Events(); ok {
		t.Fatal("closed subscription still open")
	}
	if b.SubscriberCount(teamA) != 1 {
		t.Fatal("closed subscriber still counted")
	}
}

func TestBrokerDropsSlowSubscribers(t *testing.T) {
	b := NewBrokerWithBuffer(2)
	team := uuid.New()
	slow, fast := b.Subscribe(team), b.Subscribe(team)
	done := make(chan int)
	go func() {
		n := 0
		for range fast.Events() {
			n++
		}
		done <- n
	}()
	for i := 0; i < 3; i++ {
		b.Publish(ChallengeCreated(team, uuid.New(), uuid.New())) // never blocks
		time.Sleep(10 * time.Millisecond)
	}
	if !slow.Dropped() || b.SubscriberCount(team) != 1 {
		t.Fatalf("slow subscriber not dropped (dropped=%v count=%d)", slow.Dropped(), b.SubscriberCount(team))
	}
	n := 0
	for range slow.Events() { // buffered events stay readable, then the channel is closed
		n++
	}
	if n != 2 {
		t.Fatalf("slow subscriber drained %d events, want 2", n)
	}
	b.Close()
	if got := <-done; got != 3 || fast.Dropped() {
		t.Fatalf("fast subscriber got %d events (dropped=%v)", got, fast.Dropped())
	}
}

func TestBrokerClose(t *testing.T) {
	b := NewBroker()
	team := uuid.New()
	s := b.Subscribe(team)
	b.Close()
	b.Close()
	if _, ok := <-s.Events(); ok {
		t.Fatal("subscription not closed by broker Close")
	}
	b.Publish(ChallengeCreated(team, uuid.New(), uuid.New())) // ignored, no panic
	late := b.Subscribe(team)
	if _, ok := <-late.Events(); ok {
		t.Fatal("subscription after Close must be closed")
	}
	if s.Dropped() {
		t.Fatal("Close is not a drop")
	}
}
