package auth

import (
	"testing"
	"time"
)

// Argon2 runs in at most cap(hashSlots) goroutines at once.
func TestHashSlotsBoundConcurrency(t *testing.T) {
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
	}
	done := make(chan struct{})
	go func() {
		_, _ = HashPassword("blocked-until-a-slot-frees")
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("hashing ran without a free slot")
	case <-time.After(100 * time.Millisecond):
	}
	<-hashSlots
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("hashing did not run after a slot was freed")
	}
	for range cap(hashSlots) - 1 {
		<-hashSlots
	}
}
