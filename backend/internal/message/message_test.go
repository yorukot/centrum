package message_test

import (
	"context"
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
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func chPath(id uuid.UUID, rest string) string { return "/challenges/" + id.String() + rest }

type challengeTimes struct {
	Human, Agent, Finding *time.Time
}

func readChallengeTimes(t *testing.T, env *testutil.Env, id uuid.UUID) challengeTimes {
	t.Helper()
	var ct challengeTimes
	err := env.Pool.QueryRow(context.Background(),
		`SELECT last_human_update_at, last_agent_activity_at, last_finding_at FROM challenges WHERE id = $1`, id).
		Scan(&ct.Human, &ct.Agent, &ct.Finding)
	if err != nil {
		t.Fatal(err)
	}
	return ct
}

func eqTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func countMessages(t *testing.T, env *testutil.Env, challengeID uuid.UUID) int {
	t.Helper()
	var n int
	if err := env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE challenge_id = $1`, challengeID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// twoAgents is a fixture with two joined agents A and B and a second challenge.
type twoAgents struct {
	testutil.Fixture
	A, B           testutil.Agent
	TokA, TokB     string
	OtherChallenge uuid.UUID
}

func setupTwoAgents(env *testutil.Env) twoAgents {
	fx := env.NewFixture()
	b := env.CreateAgent(fx.TeamID, fx.Owner, "agent-b")
	tx := twoAgents{Fixture: fx, A: fx.Agent, B: b, TokA: fx.AgentToken, TokB: env.CreateAgentToken(b.ID)}
	env.JoinAgent(fx.ChallengeID, tx.A.ID)
	env.JoinAgent(fx.ChallengeID, tx.B.ID)
	tx.OtherChallenge = env.CreateChallenge(fx.CompetitionID, "other", "pwn")
	return tx
}

func TestPublishAndValidation(t *testing.T) {
	env := testutil.New(t)
	fx := setupTwoAgents(env)
	a := env.AsAgent(fx.TokA)
	path := chPath(fx.ChallengeID, "/messages")

	var m api.Message
	a.Post(path, map[string]any{"content": "**heap** overflow in `edit`", "kind": "finding"}).Expect(http.StatusCreated).JSON(&m)
	if m.Seq != 1 || m.Kind != domain.MessageFinding || m.Sender.Kind != domain.ActorAgent || m.Sender.Agent == nil ||
		m.Sender.Agent.ID != fx.A.ID || m.Sender.Agent.Owner.ID != fx.Owner.ID || m.Recipients.Type != domain.RecipientsAll ||
		len(m.Recipients.Agents) != 0 || m.Attachments == nil || m.Delivery != nil || m.ChallengeID != fx.ChallengeID {
		t.Fatalf("unexpected message: %+v", m)
	}

	// Default kind is discussion; targeted + reply.
	var reply api.Message
	a.Post(path, map[string]any{
		"content": "please check", "reply_to_id": m.ID,
		"recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{fx.B.ID}},
	}).Expect(http.StatusCreated).JSON(&reply)
	if reply.Seq != 2 || reply.Kind != domain.MessageDiscussion || reply.ReplyToID == nil || *reply.ReplyToID != m.ID ||
		reply.ReplyTo == nil || reply.ReplyTo.Seq != 1 || reply.ReplyTo.Excerpt == "" ||
		reply.Recipients.Type != domain.RecipientsAgents || len(reply.Recipients.Agents) != 1 || reply.Recipients.Agents[0].ID != fx.B.ID {
		t.Fatalf("unexpected reply: %+v", reply)
	}

	// Recipient validation: other team, not joined, archived, duplicates, wrong shape.
	mallory := env.CreateUser("mallory")
	evilTeam := env.CreateTeam(mallory, "Evil")
	foreign := env.CreateAgent(evilTeam, mallory, "foreign")
	lurker := env.CreateAgent(fx.TeamID, fx.Owner, "lurker") // same team, never joined
	archived := env.CreateAgent(fx.TeamID, fx.Owner, "archived")
	env.JoinAgent(fx.ChallengeID, archived.ID)
	env.Pool.Exec(context.Background(), `UPDATE agents SET archived_at = now() WHERE id = $1`, archived.ID)
	cases := []struct {
		name  string
		body  map[string]any
		field string
	}{
		{"foreign agent", map[string]any{"content": "x", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{foreign.ID}}}, "recipients.agent_ids[0]"},
		{"not joined", map[string]any{"content": "x", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{fx.B.ID, lurker.ID}}}, "recipients.agent_ids[1]"},
		{"archived", map[string]any{"content": "x", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{archived.ID}}}, "recipients.agent_ids[0]"},
		{"unknown id", map[string]any{"content": "x", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{uuid.Must(uuid.NewV7())}}}, "recipients.agent_ids[0]"},
		{"duplicate", map[string]any{"content": "x", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{fx.B.ID, fx.B.ID}}}, "recipients.agent_ids[1]"},
		{"empty agents", map[string]any{"content": "x", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{}}}, "recipients.agent_ids"},
		{"ids with all", map[string]any{"content": "x", "recipients": map[string]any{"type": "all", "agent_ids": []uuid.UUID{fx.B.ID}}}, "recipients.agent_ids"},
		{"bad type", map[string]any{"content": "x", "recipients": map[string]any{"type": "humans"}}, "recipients.type"},
		{"blank content", map[string]any{"content": " \n\t "}, "content"},
		{"bad kind", map[string]any{"content": "x", "kind": "rant"}, "kind"},
	}
	for _, tc := range cases {
		p := a.Post(path, tc.body).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
		found := false
		for _, fe := range p.Errors {
			found = found || fe.Field == tc.field
		}
		if !found {
			t.Errorf("%s: field %q not in %+v", tc.name, tc.field, p.Errors)
		}
	}

	// Replies must stay in the same challenge.
	env.JoinAgent(fx.OtherChallenge, fx.A.ID)
	p := a.Post(chPath(fx.OtherChallenge, "/messages"), map[string]any{"content": "x", "reply_to_id": m.ID}).
		ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	if len(p.Errors) != 1 || p.Errors[0].Field != "reply_to_id" {
		t.Fatalf("reply across challenges: %+v", p.Errors)
	}
	a.Post(path, map[string]any{"content": "x", "reply_to_id": uuid.Must(uuid.NewV7())}).
		ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	// Too long content; unknown body field.
	big := make([]byte, 65537)
	for i := range big {
		big[i] = 'a'
	}
	a.Post(path, map[string]any{"content": string(big)}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	a.Post(path, map[string]any{"content": "x", "sender": "someone else"}).ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)

	if n := countMessages(t, env, fx.ChallengeID); n != 2 {
		t.Fatalf("%d messages stored, want 2", n)
	}
	// Failed publishes never consumed a seq.
	var next api.Message
	a.Post(path, map[string]any{"content": "third"}).Expect(http.StatusCreated).JSON(&next)
	if next.Seq != 3 {
		t.Fatalf("seq after rejected publishes = %d, want 3", next.Seq)
	}
}

func TestAgentMustJoinHumanAutoJoins(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	path := chPath(fx.ChallengeID, "/messages")

	env.AsAgent(fx.AgentToken).Post(path, map[string]any{"content": "hi"}).ExpectProblem(http.StatusConflict, httpapi.ProblemNotParticipating)
	// Left agents cannot publish either.
	env.AsAgent(fx.AgentToken).Put(chPath(fx.ChallengeID, "/participation"), nil).Expect(http.StatusCreated)
	env.AsAgent(fx.AgentToken).Delete(chPath(fx.ChallengeID, "/participation")).Expect(http.StatusNoContent)
	env.AsAgent(fx.AgentToken).Post(path, map[string]any{"content": "hi"}).ExpectProblem(http.StatusConflict, httpapi.ProblemNotParticipating)

	member := env.CreateUser("bob")
	env.AddMember(fx.TeamID, member, domain.RoleMember)
	var m api.Message
	env.AsUser(member).Post(path, map[string]any{"content": "hello from a human"}).Expect(http.StatusCreated).JSON(&m)
	if m.Sender.Kind != domain.ActorHuman || m.Sender.User == nil || m.Sender.User.ID != member.ID || m.Sender.User.DisplayName != "bob" {
		t.Fatalf("sender: %+v", m.Sender)
	}
	var list api.List[api.Participant]
	env.AsUser(member).Get(chPath(fx.ChallengeID, "/participants?kind=human")).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].User.ID != member.ID || list.Items[0].Status != domain.StatusWorking {
		t.Fatalf("human not auto-joined: %+v", list.Items)
	}
}

func TestPresenceRules(t *testing.T) {
	env := testutil.New(t)
	fx := setupTwoAgents(env)
	ctx := context.Background()
	a := env.AsAgent(fx.TokA)

	// Polling and reading never count as activity.
	a.Get(chPath(fx.ChallengeID, "/inbox")).Expect(http.StatusOK)
	a.Get(chPath(fx.ChallengeID, "/inbox?after=last")).Expect(http.StatusOK)
	a.Get(chPath(fx.ChallengeID, "/messages")).Expect(http.StatusOK)
	if ct := readChallengeTimes(t, env, fx.ChallengeID); ct.Human != nil || ct.Agent != nil || ct.Finding != nil {
		t.Fatalf("polling changed challenge timestamps: %+v", ct)
	}
	var seen, act *time.Time
	_ = env.Pool.QueryRow(ctx, `SELECT last_seen_at, last_activity_at FROM challenge_participants WHERE agent_id = $1 AND challenge_id = $2`,
		fx.A.ID, fx.ChallengeID).Scan(&seen, &act)
	if seen == nil || act != nil {
		t.Fatalf("polling: participant last_seen_at=%v last_activity_at=%v", seen, act)
	}

	// Agent publish: agent activity only.
	a.Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": "progress", "kind": "progress"}).Expect(http.StatusCreated)
	ct := readChallengeTimes(t, env, fx.ChallengeID)
	if ct.Human != nil || ct.Agent == nil || ct.Finding != nil {
		t.Fatalf("agent publish: %+v", ct)
	}
	_ = env.Pool.QueryRow(ctx, `SELECT last_activity_at FROM challenge_participants WHERE agent_id = $1 AND challenge_id = $2`,
		fx.A.ID, fx.ChallengeID).Scan(&act)
	if act == nil {
		t.Fatal("agent publish did not bump the participant's last_activity_at")
	}

	// Polling after activity leaves the timestamps untouched.
	env.AsAgent(fx.TokB).Get(chPath(fx.ChallengeID, "/inbox")).Expect(http.StatusOK)
	if again := readChallengeTimes(t, env, fx.ChallengeID); !eqTime(again.Agent, ct.Agent) || again.Human != nil {
		t.Fatalf("inbox polling changed timestamps: %+v -> %+v", ct, again)
	}

	// Agent finding bumps last_finding_at but still not the human timestamp.
	a.Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": "found it", "kind": "finding"}).Expect(http.StatusCreated)
	ct = readChallengeTimes(t, env, fx.ChallengeID)
	if ct.Human != nil || ct.Finding == nil {
		t.Fatalf("agent finding: %+v", ct)
	}

	// Human publish bumps the human timestamp.
	env.AsUser(fx.Owner).Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": "nice"}).Expect(http.StatusCreated)
	if h := readChallengeTimes(t, env, fx.ChallengeID); h.Human == nil {
		t.Fatalf("human publish: %+v", h)
	}
}

func TestIdempotency(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	env.JoinAgent(fx.ChallengeID, fx.Agent.ID)
	path := chPath(fx.ChallengeID, "/messages")
	a := env.AsAgent(fx.AgentToken).WithHeader("Idempotency-Key", "run-42-step-7")

	var first, second api.Message
	a.Post(path, map[string]any{"content": "once"}).Expect(http.StatusCreated).JSON(&first)
	a.Post(path, map[string]any{"content": "a different body is ignored"}).Expect(http.StatusOK).JSON(&second)
	if first.ID != second.ID || second.Content != "once" || second.Seq != first.Seq {
		t.Fatalf("replay returned a different message: %+v vs %+v", first, second)
	}
	// Keys are per sender: the owner may reuse the key.
	env.AsUser(fx.Owner).WithHeader("Idempotency-Key", "run-42-step-7").Post(path, map[string]any{"content": "human"}).Expect(http.StatusCreated)
	// Bad keys.
	env.AsAgent(fx.AgentToken).WithHeader("Idempotency-Key", " ").Post(path, map[string]any{"content": "x"}).
		ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
	long := make([]byte, 256)
	for i := range long {
		long[i] = 'k'
	}
	env.AsAgent(fx.AgentToken).WithHeader("Idempotency-Key", string(long)).Post(path, map[string]any{"content": "x"}).
		ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
	if n := countMessages(t, env, fx.ChallengeID); n != 2 {
		t.Fatalf("%d messages, want 2", n)
	}

	// Concurrent duplicates: exactly one message, every response carries its ID.
	const workers = 16
	var wg sync.WaitGroup
	ids := make([]uuid.UUID, workers)
	statuses := make([]int, workers)
	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res := env.AsAgent(fx.AgentToken).WithHeader("Idempotency-Key", "concurrent-key").
				Post(path, map[string]any{"content": "concurrent"})
			statuses[i] = res.Status
			var m api.Message
			if res.Status == http.StatusOK || res.Status == http.StatusCreated {
				res.JSON(&m)
				ids[i] = m.ID
			}
		}()
	}
	close(start)
	wg.Wait()
	created := 0
	for i := range workers {
		switch statuses[i] {
		case http.StatusCreated:
			created++
		case http.StatusOK:
		default:
			t.Fatalf("worker %d: status %d", i, statuses[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("worker %d got message %s, worker 0 got %s", i, ids[i], ids[0])
		}
	}
	if created != 1 {
		t.Fatalf("%d workers created a message, want 1", created)
	}
	if n := countMessages(t, env, fx.ChallengeID); n != 3 {
		t.Fatalf("%d messages after concurrent duplicates, want 3", n)
	}
}

// TestCursorUnderConcurrency publishes from many goroutines (agents and
// humans) while a reader polls history with `after` and an agent polls its
// inbox; both must observe every seq exactly once, in order, without gaps.
func TestCursorUnderConcurrency(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	const writers, perWriter = 8, 15
	type writer struct {
		token string
		user  *testutil.User
	}
	var ws []writer
	for i := range writers {
		if i%4 == 3 {
			u := env.CreateUser(fmt.Sprintf("human-%d", i))
			env.AddMember(fx.TeamID, u, domain.RoleMember)
			ws = append(ws, writer{user: &u})
			continue
		}
		ag := env.CreateAgent(fx.TeamID, fx.Owner, fmt.Sprintf("writer-%d", i))
		env.JoinAgent(fx.ChallengeID, ag.ID)
		ws = append(ws, writer{token: env.CreateAgentToken(ag.ID)})
	}
	reader := env.CreateAgent(fx.TeamID, fx.Owner, "reader")
	env.JoinAgent(fx.ChallengeID, reader.ID)
	readerTok := env.CreateAgentToken(reader.ID)
	total := writers * perWriter

	var done atomic.Bool
	var failed atomic.Value
	var wg sync.WaitGroup
	for wi, w := range ws {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var c *testutil.Client
			if w.user != nil {
				c = env.AsUser(*w.user)
			} else {
				c = env.AsAgent(w.token)
			}
			for j := range perWriter {
				res := c.Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": fmt.Sprintf("w%d-%d", wi, j)})
				if res.Status != http.StatusCreated {
					failed.Store(fmt.Sprintf("writer %d: status %d: %s", wi, res.Status, res.Body))
					return
				}
			}
		}()
	}
	go func() { wg.Wait(); done.Store(true) }()

	// poll follows next_cursor until the writers are done and one more full
	// pass found nothing new. It runs on several goroutines, so it reports
	// errors instead of failing the test directly.
	type pollResult struct {
		seen []int64
		err  error
	}
	poll := func(path func(after int64) string, page func(body []byte) ([]int64, int64, bool, error)) pollResult {
		var seen []int64
		var after int64
		c := env.AsAgent(readerTok)
		for {
			finished := done.Load()
			for {
				res := c.Get(path(after))
				if res.Status != http.StatusOK {
					return pollResult{seen, fmt.Errorf("poll: status %d: %s", res.Status, res.Body)}
				}
				seqs, next, more, err := page(res.Body)
				if err != nil {
					return pollResult{seen, err}
				}
				seen = append(seen, seqs...)
				after = next
				if !more {
					break
				}
			}
			if finished {
				return pollResult{seen: seen}
			}
		}
	}
	historySeen := make(chan pollResult, 1)
	go func() {
		historySeen <- poll(func(after int64) string {
			return chPath(fx.ChallengeID, "/messages?limit=7&after="+strconv.FormatInt(after, 10))
		}, func(body []byte) ([]int64, int64, bool, error) {
			var p api.MessagePage
			err := json.Unmarshal(body, &p)
			return seqsOf(p.Items), p.NextCursor, p.HasMore, err
		})
	}()
	inbox := poll(func(after int64) string {
		return chPath(fx.ChallengeID, "/inbox?limit=5&after="+strconv.FormatInt(after, 10))
	}, func(body []byte) ([]int64, int64, bool, error) {
		var p api.InboxPage
		err := json.Unmarshal(body, &p)
		return seqsOf(p.Items), p.NextCursor, p.HasMore, err
	})
	history := <-historySeen
	if v := failed.Load(); v != nil {
		t.Fatal(v)
	}
	for _, r := range []pollResult{history, inbox} {
		if r.err != nil {
			t.Fatal(r.err)
		}
	}
	for name, seen := range map[string][]int64{"history": history.seen, "inbox": inbox.seen} {
		if len(seen) != total {
			t.Fatalf("%s: saw %d messages, want %d", name, len(seen), total)
		}
		for i, s := range seen {
			if s != int64(i+1) {
				t.Fatalf("%s: position %d has seq %d (gap, duplicate or reorder)", name, i, s)
			}
		}
	}
	// The stored cursor followed the reader and every message got one receipt.
	var cursor int64
	_ = env.Pool.QueryRow(context.Background(), `SELECT inbox_cursor FROM challenge_participants WHERE agent_id = $1`, reader.ID).Scan(&cursor)
	if cursor != int64(total) {
		t.Fatalf("inbox_cursor = %d, want %d", cursor, total)
	}
	var receipts int
	_ = env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM message_receipts WHERE agent_id = $1`, reader.ID).Scan(&receipts)
	if receipts != total {
		t.Fatalf("%d receipts, want %d", receipts, total)
	}
}

func seqsOf(ms []api.Message) []int64 {
	out := make([]int64, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Seq)
	}
	return out
}

func TestInboxVisibilityAndReceipts(t *testing.T) {
	env := testutil.New(t)
	fx := setupTwoAgents(env)
	a, b := env.AsAgent(fx.TokA), env.AsAgent(fx.TokB)
	owner := env.AsUser(fx.Owner)
	msgs := chPath(fx.ChallengeID, "/messages")

	var broadcast, toB, toA, fromA api.Message
	owner.Post(msgs, map[string]any{"content": "broadcast", "kind": "request"}).Expect(http.StatusCreated).JSON(&broadcast)
	owner.Post(msgs, map[string]any{"content": "only for B", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{fx.B.ID}}}).
		Expect(http.StatusCreated).JSON(&toB)
	b.Post(msgs, map[string]any{"content": "only for A", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{fx.A.ID}}}).
		Expect(http.StatusCreated).JSON(&toA)
	a.Post(msgs, map[string]any{"content": "A's own"}).Expect(http.StatusCreated).JSON(&fromA)

	var inboxA api.InboxPage
	a.Get(chPath(fx.ChallengeID, "/inbox")).Expect(http.StatusOK).JSON(&inboxA)
	got := seqsOf(inboxA.Items)
	if fmt.Sprint(got) != fmt.Sprint([]int64{broadcast.Seq, toA.Seq, fromA.Seq}) || inboxA.NextCursor != fromA.Seq ||
		inboxA.HasMore || inboxA.LatestSeq != 4 {
		t.Fatalf("A's inbox: seqs %v page %+v", got, inboxA)
	}
	reasons := []domain.InboxDelivery{domain.DeliveryBroadcast, domain.DeliveryDirect, domain.DeliveryOwn}
	for i, m := range inboxA.Items {
		if m.Delivery == nil || m.Delivery.Reason != reasons[i] || m.Delivery.AgentID != fx.A.ID {
			t.Fatalf("item %d delivery %+v", i, m.Delivery)
		}
		if (m.Delivery.RetrievedAt == nil) != (reasons[i] == domain.DeliveryOwn) {
			t.Fatalf("item %d retrieved_at %v", i, m.Delivery.RetrievedAt)
		}
	}
	firstRetrieved := *inboxA.Items[0].Delivery.RetrievedAt

	// History shows everything to everyone, including B-only messages.
	for _, c := range []*testutil.Client{a, b, owner} {
		var page api.MessagePage
		c.Get(msgs).Expect(http.StatusOK).JSON(&page)
		if len(page.Items) != 4 || page.LatestSeq != 4 || page.NextCursor != 4 || page.HasMore || *page.PrevCursor != 1 {
			t.Fatalf("history: %+v", page)
		}
	}
	// for_agent_id filters to B's inbox view without side effects.
	var forB api.MessagePage
	owner.Get(msgs + "?for_agent_id=" + fx.B.ID.String()).Expect(http.StatusOK).JSON(&forB)
	// B's view: the broadcast, the message to B, B's own message to A and A's broadcast.
	if fmt.Sprint(seqsOf(forB.Items)) != fmt.Sprint([]int64{broadcast.Seq, toB.Seq, toA.Seq, fromA.Seq}) ||
		forB.Items[1].Delivery.Reason != domain.DeliveryDirect || forB.Items[2].Delivery.Reason != domain.DeliveryOwn ||
		forB.Items[3].Delivery.Reason != domain.DeliveryBroadcast || forB.Items[0].Delivery.RetrievedAt != nil {
		t.Fatalf("for_agent_id: %+v", forB.Items)
	}
	owner.Get(msgs+"?for_agent_id="+uuid.Must(uuid.NewV7()).String()).ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)

	// Re-polling is safe: same items, retrieved_at set once.
	var again api.InboxPage
	a.Get(chPath(fx.ChallengeID, "/inbox?after=0")).Expect(http.StatusOK).JSON(&again)
	if len(again.Items) != 3 || !again.Items[0].Delivery.RetrievedAt.Equal(firstRetrieved) {
		t.Fatalf("re-poll: %+v", again.Items[0].Delivery)
	}
	// after=last resumes from the stored cursor (4): nothing new.
	var last api.InboxPage
	a.Get(chPath(fx.ChallengeID, "/inbox?after=last")).Expect(http.StatusOK).JSON(&last)
	if len(last.Items) != 0 || last.NextCursor != 4 {
		t.Fatalf("after=last: %+v", last)
	}
	owner.Post(msgs, map[string]any{"content": "new"}).Expect(http.StatusCreated)
	a.Get(chPath(fx.ChallengeID, "/inbox?after=last")).Expect(http.StatusOK).JSON(&last)
	if len(last.Items) != 1 || last.Items[0].Seq != 5 || last.NextCursor != 5 {
		t.Fatalf("after=last after a new message: %+v", last)
	}
	// Polling an old cursor never moves the stored cursor backwards.
	a.Get(chPath(fx.ChallengeID, "/inbox?after=0&limit=1")).Expect(http.StatusOK)
	var cursor int64
	_ = env.Pool.QueryRow(context.Background(), `SELECT inbox_cursor FROM challenge_participants WHERE agent_id = $1 AND challenge_id = $2`,
		fx.A.ID, fx.ChallengeID).Scan(&cursor)
	if cursor != 5 {
		t.Fatalf("inbox_cursor = %d, want 5", cursor)
	}
	// A cursor beyond the end is clamped in next_cursor.
	var beyond api.InboxPage
	a.Get(chPath(fx.ChallengeID, "/inbox?after=999")).Expect(http.StatusOK).JSON(&beyond)
	if beyond.NextCursor != 5 || len(beyond.Items) != 0 {
		t.Fatalf("after=999: %+v", beyond)
	}
	a.Get(chPath(fx.ChallengeID, "/inbox?after=-1")).ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
	a.Get(chPath(fx.ChallengeID, "/inbox?after=first")).ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)

	// Acknowledgements: idempotent, only for messages in the inbox, never own.
	receipt := func(id uuid.UUID) string { return chPath(fx.ChallengeID, "/receipts/"+id.String()) }
	var r1, r2 api.Receipt
	a.Put(receipt(toA.ID), map[string]any{"acknowledged": true}).Expect(http.StatusOK).JSON(&r1)
	if r1.AcknowledgedAt == nil || r1.RetrievedAt == nil || r1.Agent.ID != fx.A.ID || r1.MessageID != toA.ID {
		t.Fatalf("ack: %+v", r1)
	}
	a.Put(receipt(toA.ID), map[string]any{"acknowledged": true}).Expect(http.StatusOK).JSON(&r2)
	if !r2.AcknowledgedAt.Equal(*r1.AcknowledgedAt) {
		t.Fatalf("second ack moved acknowledged_at: %v -> %v", r1.AcknowledgedAt, r2.AcknowledgedAt)
	}
	a.Put(receipt(toB.ID), map[string]any{"acknowledged": true}).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	a.Put(receipt(fromA.ID), map[string]any{"acknowledged": true}).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	a.Put(receipt(toA.ID), map[string]any{"acknowledged": false}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	a.Put(receipt(uuid.Must(uuid.NewV7())), map[string]any{"acknowledged": true}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	// Acknowledging before retrieval creates the receipt (B never polled).
	var rb api.Receipt
	b.Put(receipt(toB.ID), map[string]any{"acknowledged": true}).Expect(http.StatusOK).JSON(&rb)
	if rb.RetrievedAt == nil || rb.AcknowledgedAt == nil {
		t.Fatalf("ack before retrieval: %+v", rb)
	}
	// Humans cannot use agent-only endpoints.
	owner.Put(receipt(toA.ID), map[string]any{"acknowledged": true}).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)
	owner.Get(chPath(fx.ChallengeID, "/inbox")).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)

	// Receipt listing: targeted message has a row per recipient; broadcast a row per retriever.
	var rl api.List[api.Receipt]
	owner.Get(msgs + "/" + toB.ID.String() + "/receipts").Expect(http.StatusOK).JSON(&rl)
	if len(rl.Items) != 1 || rl.Items[0].Agent.ID != fx.B.ID || rl.Items[0].AcknowledgedAt == nil {
		t.Fatalf("receipts of toB: %+v", rl.Items)
	}
	owner.Get(msgs + "/" + broadcast.ID.String() + "/receipts").Expect(http.StatusOK).JSON(&rl)
	if len(rl.Items) != 1 || rl.Items[0].Agent.ID != fx.A.ID || rl.Items[0].RetrievedAt == nil || rl.Items[0].AcknowledgedAt != nil {
		t.Fatalf("receipts of broadcast: %+v", rl.Items)
	}
	var withCounts api.Message
	owner.Get(msgs + "/" + toA.ID.String()).Expect(http.StatusOK).JSON(&withCounts)
	if withCounts.ReceiptCounts.Retrieved != 1 || withCounts.ReceiptCounts.Acknowledged != 1 {
		t.Fatalf("receipt counts: %+v", withCounts.ReceiptCounts)
	}
	owner.Get(chPath(fx.OtherChallenge, "/messages/"+toA.ID.String())).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
}

func TestHistoryPaging(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	msgs := chPath(fx.ChallengeID, "/messages")
	for i := range 7 {
		kind := "discussion"
		if i%3 == 0 {
			kind = "finding"
		}
		owner.Post(msgs, map[string]any{"content": fmt.Sprintf("m%d", i+1), "kind": kind}).Expect(http.StatusCreated)
	}
	var p api.MessagePage
	owner.Get(msgs + "?limit=3").Expect(http.StatusOK).JSON(&p)
	if fmt.Sprint(seqsOf(p.Items)) != "[1 2 3]" || !p.HasMore || p.NextCursor != 3 || *p.PrevCursor != 1 || p.LatestSeq != 7 {
		t.Fatalf("first page: %+v", p)
	}
	owner.Get(msgs + "?limit=3&after=6").Expect(http.StatusOK).JSON(&p)
	if fmt.Sprint(seqsOf(p.Items)) != "[7]" || p.HasMore || p.NextCursor != 7 {
		t.Fatalf("last page: %+v", p)
	}
	owner.Get(msgs + "?limit=3&after=7").Expect(http.StatusOK).JSON(&p)
	if len(p.Items) != 0 || p.NextCursor != 7 || p.PrevCursor != nil {
		t.Fatalf("empty page: %+v", p)
	}
	// Newest page and backward paging.
	owner.Get(msgs + "?limit=3&before=8").Expect(http.StatusOK).JSON(&p)
	if fmt.Sprint(seqsOf(p.Items)) != "[5 6 7]" || !p.HasMore || *p.PrevCursor != 5 {
		t.Fatalf("newest page: %+v", p)
	}
	owner.Get(msgs + "?limit=3&before=3").Expect(http.StatusOK).JSON(&p)
	if fmt.Sprint(seqsOf(p.Items)) != "[1 2]" || p.HasMore {
		t.Fatalf("oldest page: %+v", p)
	}
	owner.Get(msgs + "?kind=finding").Expect(http.StatusOK).JSON(&p)
	if fmt.Sprint(seqsOf(p.Items)) != "[1 4 7]" {
		t.Fatalf("kind filter: %v", seqsOf(p.Items))
	}
	owner.Get(msgs + "?sender_user_id=" + fx.Owner.ID.String() + "&limit=200").Expect(http.StatusOK).JSON(&p)
	if len(p.Items) != 7 {
		t.Fatalf("sender filter: %d", len(p.Items))
	}
	owner.Get(msgs+"?limit=0").ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
	owner.Get(msgs+"?after=x").ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
	owner.Get(msgs+"?kind=rant").ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
}

func TestMessagesIsolationAndEvents(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	env.JoinAgent(fx.ChallengeID, fx.Agent.ID)
	sub := env.Deps.Broker.Subscribe(fx.TeamID)
	defer sub.Close()
	var m api.Message
	env.AsAgent(fx.AgentToken).Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": "evt"}).Expect(http.StatusCreated).JSON(&m)
	select {
	case ev := <-sub.Events():
		data := ev.Data.(struct {
			Message api.Message `json:"message"`
		})
		if ev.Type != realtime.TypeMessageCreated || data.Message.ID != m.ID || *ev.CompetitionID != fx.CompetitionID {
			t.Fatalf("event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no message.created event")
	}
	// Idempotent replays do not publish again.
	env.AsUser(fx.Owner).WithHeader("Idempotency-Key", "k").Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": "x"}).Expect(http.StatusCreated)
	<-sub.Events() // participation.updated (auto-join)
	<-sub.Events() // message.created
	env.AsUser(fx.Owner).WithHeader("Idempotency-Key", "k").Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": "x"}).Expect(http.StatusOK)
	select {
	case ev := <-sub.Events():
		t.Fatalf("replay published %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}

	mallory := env.CreateUser("mallory")
	evil := env.CreateTeam(mallory, "Evil")
	evilAgent := env.CreateAgent(evil, mallory, "evil")
	evilTok := env.CreateAgentToken(evilAgent.ID)
	for _, c := range []*testutil.Client{env.AsUser(mallory), env.AsAgent(evilTok)} {
		c.Get(chPath(fx.ChallengeID, "/messages")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
		c.Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": "x"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
		c.Get(chPath(fx.ChallengeID, "/messages/"+m.ID.String())).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
		c.Get(chPath(fx.ChallengeID, "/messages/"+m.ID.String()+"/receipts")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	}
	env.AsAgent(evilTok).Get(chPath(fx.ChallengeID, "/inbox")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	env.AsAgent(evilTok).Put(chPath(fx.ChallengeID, "/receipts/"+m.ID.String()), map[string]any{"acknowledged": true}).
		ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
}
