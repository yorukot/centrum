package compsync_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd/ctfdtest"
	"github.com/yorukot/centrum/backend/internal/domain"
)

func (h *harness) mergedInto(id uuid.UUID) (*uuid.UUID, int32) {
	h.t.Helper()
	var m *uuid.UUID
	var epoch int32
	if err := h.env.Pool.QueryRow(context.Background(),
		`SELECT merged_into_id, workspace_epoch FROM challenges WHERE id = $1`, id).Scan(&m, &epoch); err != nil {
		h.t.Fatal(err)
	}
	return m, epoch
}

// Sync never reads or writes merged_into_id: provider changes, a merged
// challenge going missing and coming back leave the workspace intact, and
// per-challenge provider facts keep being applied to the merged challenge.
func TestSyncKeepsMerges(t *testing.T) {
	h := newHarness(t)
	human := h.env.AsUser(h.owner)
	rows := h.challenges()
	heap, rev := rows[h.ext("heap-of-trouble")], rows[h.ext("rev-me")]
	human.Post("/challenges/"+rev.ID.String()+"/messages", map[string]any{"content": "rev note"}).Expect(201)
	human.Post("/challenges/"+rev.ID.String()+"/merge", map[string]any{"into_challenge_id": heap.ID}).Expect(200)
	_, epoch := h.mergedInto(rev.ID)

	h.fake.Update(h.ids["rev-me"], func(c *ctfdtest.Challenge) { c.Name = "rev-me-2"; c.Value = 350 })
	h.fake.Update(h.ids["heap-of-trouble"], func(c *ctfdtest.Challenge) { c.Value = 500 })
	h.sync()
	rows = h.challenges()
	if c := rows[h.ext("rev-me")]; c.Name != "rev-me-2" || c.Points != 350 || c.MessageSeq != 0 {
		t.Fatalf("merged challenge after sync: %+v", c)
	}
	if c := rows[h.ext("heap-of-trouble")]; c.Points != 500 || c.MessageSeq != 1 {
		t.Fatalf("primary after sync: %+v", c)
	}
	if m, e := h.mergedInto(rev.ID); m == nil || *m != heap.ID || e != epoch {
		t.Fatalf("sync changed the merge: %v epoch %d", m, e)
	}

	// Missing and restored: stays merged.
	h.fake.Update(h.ids["rev-me"], func(c *ctfdtest.Challenge) { c.State = "hidden" })
	h.sync()
	if c := h.challenges()[h.ext("rev-me")]; c.Presence != "missing" {
		t.Fatalf("rev-me = %+v", c)
	}
	if m, _ := h.mergedInto(rev.ID); m == nil || *m != heap.ID {
		t.Fatal("missing challenge was unmerged")
	}
	var detail api.Challenge
	human.Get("/challenges/" + rev.ID.String()).Expect(200).JSON(&detail)
	if detail.MergedInto == nil || detail.MergedInto.ID != heap.ID || detail.ProviderPresence != domain.PresenceMissing {
		t.Fatalf("missing merged detail: %+v", detail)
	}
	h.fake.Update(h.ids["rev-me"], func(c *ctfdtest.Challenge) { c.State = "visible" })
	h.sync()
	if m, e := h.mergedInto(rev.ID); m == nil || *m != heap.ID || e != epoch {
		t.Fatalf("restored challenge: merged into %v epoch %d", m, e)
	}
	var page api.MessagePage
	human.Get("/challenges/" + rev.ID.String() + "/messages").Expect(200).JSON(&page)
	if len(page.Items) != 1 || page.WorkspaceChallengeID != heap.ID {
		t.Fatalf("messages via merged challenge: %+v", page)
	}
}

// Syncs (which lock every provider challenge of the competition) run
// concurrently with merges, unmerges, assignments and publishing without
// deadlocks or failures.
func TestSyncConcurrentWithMerges(t *testing.T) {
	h := newHarness(t)
	rows := h.challenges()
	heap, rev, web := rows[h.ext("heap-of-trouble")], rows[h.ext("rev-me")], rows[h.ext("web-warmup")]
	assignee := h.env.CreateAgent(h.teamID, h.owner, "assignee")
	var failed atomic.Value
	fail := func(format string, args ...any) { failed.CompareAndSwap(nil, fmt.Sprintf(format, args...)) }
	var done atomic.Bool
	var wg, syncs sync.WaitGroup
	wg.Add(2)
	syncs.Add(1)
	go func() {
		defer syncs.Done()
		for i := 0; i < 8 && failed.Load() == nil; i++ {
			h.fake.Update(h.ids["web-warmup"], func(c *ctfdtest.Challenge) { c.Value = 100 + i })
			if _, err := h.engine.SyncNow(context.Background(), h.compID, domain.SyncTriggerManual, &h.owner.ID); err != nil {
				fail("sync: %v", err)
			}
		}
	}()
	go func() { // publishing through every challenge
		defer wg.Done()
		c := h.env.AsUser(h.owner)
		for i := 0; !done.Load(); i++ {
			ch := []uuid.UUID{heap.ID, rev.ID, web.ID}[i%3]
			if r := c.Post("/challenges/"+ch.String()+"/messages", map[string]any{"content": "m"}); r.Status != http.StatusCreated {
				fail("publish: %d %s", r.Status, r.Body)
				return
			}
			if r := c.Put("/agents/"+assignee.ID.String()+"/assignment", map[string]any{"challenge_id": ch}); r.Status != http.StatusOK {
				fail("assign: %d %s", r.Status, r.Body)
				return
			}
		}
	}()
	go func() { // merge and unmerge
		defer wg.Done()
		c := h.env.AsUser(h.owner)
		for i := 0; !done.Load(); i++ {
			src, dst := rev.ID, heap.ID
			if i%2 == 1 {
				src, dst = web.ID, rev.ID
			}
			if r := c.Post("/challenges/"+src.String()+"/merge", map[string]any{"into_challenge_id": dst}); r.Status != http.StatusOK {
				fail("merge: %d %s", r.Status, r.Body)
				return
			}
			if r := c.Delete("/challenges/" + src.String() + "/merge"); r.Status != http.StatusOK {
				fail("unmerge: %d %s", r.Status, r.Body)
				return
			}
		}
	}()
	syncs.Wait() // then stop the endless loops
	done.Store(true)
	wg.Wait()
	if v := failed.Load(); v != nil {
		t.Fatal(v)
	}
	// Seqs stay gap-free in every thread.
	for _, ch := range []uuid.UUID{heap.ID, rev.ID, web.ID} {
		var n, maxSeq, seq int64
		_ = h.env.Pool.QueryRow(context.Background(),
			`SELECT count(m.id), COALESCE(max(m.seq), 0), c.message_seq FROM challenges c LEFT JOIN messages m ON m.challenge_id = c.id
			 WHERE c.id = $1 GROUP BY c.message_seq`, ch).Scan(&n, &maxSeq, &seq)
		if n != maxSeq || seq != maxSeq {
			t.Fatalf("challenge %s: %d messages, max seq %d, message_seq %d", ch, n, maxSeq, seq)
		}
	}
}
