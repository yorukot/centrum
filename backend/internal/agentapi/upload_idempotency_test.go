package agentapi_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/httpapi"
)

// TestUploadIdempotency: POST /me/files with an Idempotency-Key the agent
// already used returns the original file and note (200) and stores nothing.
func TestUploadIdempotency(t *testing.T) {
	tm := newTeam(t)
	ctx := context.Background()
	tm.assign(t, tm.fx.Agent.ID, tm.fx.ChallengeID)
	tm.assign(t, tm.bID, tm.fx.ChallengeID)
	upload := func(key, name, body string, want int) api.MyUpload {
		t.Helper()
		var out api.MyUpload
		raw(tm.a, "application/octet-stream").WithHeader("Idempotency-Key", key).
			Post("/me/files?name="+name+"&note="+url.QueryEscape("exploit for "+name), body).Expect(want).JSON(&out)
		return out
	}
	count := func(sql string) int {
		t.Helper()
		var n int
		if err := tm.env.Pool.QueryRow(ctx, sql, tm.fx.ChallengeID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	files := func() int { return count(`SELECT count(*) FROM attachments WHERE challenge_id = $1`) }
	notes := func() int {
		return count(`SELECT count(*) FROM messages WHERE challenge_id = $1 AND content LIKE 'exploit for %'`)
	}

	first := upload("run-1", "a.py", "first", http.StatusCreated)
	if first.Message == nil || first.File.Ref != "F1" {
		t.Fatalf("first upload %+v", first)
	}
	// A retry (even with another body and name) returns the original.
	again := upload("run-1", "b.py", "second", http.StatusOK)
	if again.File.ID != first.File.ID || again.File.Name != "a.py" || again.Message == nil || again.Message.Seq != first.Message.Seq {
		t.Fatalf("replay %+v / %+v", again.File, again.Message)
	}
	if files() != 1 || notes() != 1 {
		t.Fatalf("files %d, notes %d after a replay", files(), notes())
	}
	md := string(md(raw(tm.a, "application/octet-stream")).WithHeader("Idempotency-Key", "run-1").
		Post("/me/files?name=c.py", "third").Expect(http.StatusOK).Body)
	if !strings.HasPrefix(md, "uploaded F1 a.py") {
		t.Fatalf("markdown replay %q", md)
	}

	// The note is deduplicated too: the file was lost after the note was posted.
	lost := upload("run-2", "d.py", "x", http.StatusCreated)
	if _, err := tm.env.Pool.Exec(ctx, `DELETE FROM attachments WHERE id = $1`, lost.File.ID); err != nil {
		t.Fatal(err)
	}
	retried := upload("run-2", "d.py", "x", http.StatusCreated)
	if retried.Message == nil || retried.Message.Seq != lost.Message.Seq || notes() != 2 {
		t.Fatalf("retry after a lost file posted the note again: %+v, notes %d", retried.Message, notes())
	}

	// Keys are per agent; a new key is a new upload; concurrent retries store one file.
	var other api.MyUpload
	raw(tm.b, "application/octet-stream").WithHeader("Idempotency-Key", "run-1").Post("/me/files?name=e.py", "b").
		Expect(http.StatusCreated).JSON(&other)
	if other.File.ID == first.File.ID {
		t.Fatal("another agent's key replayed agent A's upload")
	}
	before := files()
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = raw(tm.a, "application/octet-stream").WithHeader("Idempotency-Key", "run-3").
				Post("/me/files?name=f.py&note=concurrent", "c").Status
		}()
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusOK:
		default:
			t.Fatalf("status %d", c)
		}
	}
	if created != 1 || files() != before+1 {
		t.Fatalf("concurrent retries: %v, files %d -> %d", codes, before, files())
	}

	// Malformed keys are rejected as for messages.
	raw(tm.a, "application/octet-stream").WithHeader("Idempotency-Key", strings.Repeat("k", 256)).Post("/me/files?name=g.py", "g").
		ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
}
