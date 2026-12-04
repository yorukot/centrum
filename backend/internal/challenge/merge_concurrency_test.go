package challenge_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func decode(body []byte, v any) error { return json.Unmarshal(body, v) }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

type pollError struct {
	status int
	body   string
}

func (e *pollError) Error() string { return fmt.Sprintf("poll: status %d: %s", e.status, e.body) }

// TestMergeUnderConcurrentPublishing merges, unmerges and re-merges two
// challenges while writers publish to both (agents re-join when an unmerge
// left their participation with the primary), participations change and
// readers follow the inbox cursor rule. Every message must end up in the
// primary exactly once with gap-free seqs, every reader must see every
// message (deduplicated by id) and no request may fail (a deadlock would
// surface as a 500 or hang the test).
func TestMergeUnderConcurrentPublishing(t *testing.T) {
	for round := range 3 {
		t.Run("round"+itoa(int64(round)), func(t *testing.T) { runMergeRace(t) })
	}
}

func runMergeRace(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	a := fx.ChallengeID
	b := env.CreateChallenge(fx.CompetitionID, "b", "pwn")
	const writersPerChallenge, perWriter = 3, 20

	type writer struct {
		ch    uuid.UUID
		token string
		user  *testutil.User
	}
	var writers []writer
	for _, ch := range []uuid.UUID{a, b} {
		for i := range writersPerChallenge {
			if i == 0 {
				u := env.CreateUser("human")
				env.AddMember(fx.TeamID, u, domain.RoleMember)
				writers = append(writers, writer{ch: ch, user: &u})
				continue
			}
			ag := env.CreateAgent(fx.TeamID, fx.Owner, "w-"+uuid.NewString()[:8])
			env.JoinAgent(ch, ag.ID)
			writers = append(writers, writer{ch: ch, token: env.CreateAgentToken(ag.ID)})
		}
	}
	readerA := env.CreateAgent(fx.TeamID, fx.Owner, "reader-a")
	readerB := env.CreateAgent(fx.TeamID, fx.Owner, "reader-b")
	env.JoinAgent(a, readerA.ID)
	env.JoinAgent(b, readerB.ID)
	followers := []*inboxFollower{
		newFollower(env.AsAgent(env.CreateAgentToken(readerA.ID)), a),
		newFollower(env.AsAgent(env.CreateAgentToken(readerB.ID)), b),
	}

	var failed atomic.Value
	fail := func(format string, args ...any) { failed.CompareAndSwap(nil, fmt.Sprintf(format, args...)) }
	var posted sync.Map // message id -> true
	var published atomic.Int64
	var wg sync.WaitGroup
	for wi, w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var c *testutil.Client
			if w.user != nil {
				c = env.AsUser(*w.user)
			} else {
				c = env.AsAgent(w.token)
			}
			for j := 0; j < perWriter; {
				res := c.Post(cp(w.ch, "/messages"), map[string]any{"content": fmt.Sprintf("w%d-%d", wi, j)})
				switch res.Status {
				case http.StatusCreated:
					var m api.Message
					if err := decode(res.Body, &m); err != nil {
						fail("writer %d: %v", wi, err)
						return
					}
					posted.Store(m.ID, true)
					published.Add(1)
					j++
				case http.StatusConflict: // not participating after an unmerge: re-join
					if r := c.Put(cp(w.ch, "/participation"), nil); r.Status != http.StatusCreated && r.Status != http.StatusOK {
						fail("writer %d: rejoin status %d: %s", wi, r.Status, r.Body)
						return
					}
				default:
					fail("writer %d: status %d: %s", wi, res.Status, res.Body)
					return
				}
			}
		}()
	}
	// Participation churn on both challenge IDs.
	var done atomic.Bool
	var churn sync.WaitGroup
	churn.Add(1)
	go func() {
		defer churn.Done()
		c := env.AsAgent(fx.AgentToken)
		statuses := []string{"working", "idle", "blocked"}
		for i := 0; !done.Load(); i++ {
			ch := []uuid.UUID{a, b}[i%2]
			if r := c.Put(cp(ch, "/participation"), map[string]any{"status": statuses[i%3]}); r.Status != 200 && r.Status != 201 {
				fail("churn: join status %d: %s", r.Status, r.Body)
				return
			}
			if r := c.Post(cp(ch, "/heartbeat"), nil); r.Status != 204 {
				fail("churn: heartbeat status %d", r.Status)
				return
			}
			if i%5 == 4 {
				if r := c.Delete(cp(ch, "/participation")); r.Status != 204 {
					fail("churn: leave status %d: %s", r.Status, r.Body)
					return
				}
			}
		}
	}()
	// Readers poll until the writers are done.
	var readers sync.WaitGroup
	for _, f := range followers {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for !done.Load() {
				if err := f.poll(); err != nil {
					fail("reader: %v", err)
					return
				}
			}
		}()
	}

	// Merge, unmerge and re-merge while all of the above runs.
	human := env.AsUser(fx.Owner)
	waitFor := func(n int64) {
		for published.Load() < n && failed.Load() == nil {
			time.Sleep(time.Millisecond)
		}
	}
	total := int64(len(writers) * perWriter)
	waitFor(total / 4)
	if r := mergeReq(human, b, a); r.Status != 200 {
		fail("merge: %d %s", r.Status, r.Body)
	}
	waitFor(total / 2)
	if r := human.Delete(cp(b, "/merge")); r.Status != 200 {
		fail("unmerge: %d %s", r.Status, r.Body)
	}
	waitFor(3 * total / 4)
	if r := mergeReq(human, b, a); r.Status != 200 {
		fail("re-merge: %d %s", r.Status, r.Body)
	}
	wg.Wait()
	done.Store(true)
	churn.Wait()
	readers.Wait()
	if v := failed.Load(); v != nil {
		t.Fatal(v)
	}

	// Every message is in the primary exactly once, seqs gap-free.
	rows := msgRows(t, env, a)
	if int64(len(rows)) != total {
		t.Fatalf("primary has %d messages, want %d", len(rows), total)
	}
	for i, m := range rows {
		if m.Seq != int64(i+1) {
			t.Fatalf("position %d has seq %d", i, m.Seq)
		}
		if _, ok := posted.Load(m.ID); !ok {
			t.Fatalf("unexpected message %s", m.ID)
		}
	}
	if n := count(t, env, `SELECT count(*) FROM messages WHERE challenge_id = $1`, b); n != 0 {
		t.Fatalf("b kept %d messages", n)
	}
	if s := wsState(t, env, a); s.Seq != total || s.Epoch != 3 {
		t.Fatalf("primary: %+v", s)
	}
	// Readers: a final pass, then every message seen (deduplicated by id).
	for i, f := range followers {
		if err := f.poll(); err != nil {
			t.Fatal(err)
		}
		posted.Range(func(k, _ any) bool {
			if !f.seen[k.(uuid.UUID)] {
				t.Fatalf("reader %d never saw %s (saw %d of %d)", i, k, len(f.seen), total)
			}
			return true
		})
	}
	// History readers restarting on a workspace change see a gap-free timeline.
	var page api.MessagePage
	human.Get(cp(b, "/messages?limit=200")).Expect(200).JSON(&page)
	if page.WorkspaceChallengeID != a || int64(len(page.Items)) != total {
		t.Fatalf("history via b: ws %s, %d items", page.WorkspaceChallengeID, len(page.Items))
	}
}
