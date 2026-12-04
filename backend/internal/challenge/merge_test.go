package challenge_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// Tests of challenge merging (docs/src/content/docs/database/overview.md,
// "Merged challenges").

func cp(id uuid.UUID, rest string) string { return "/challenges/" + id.String() + rest }

func mergeReq(c *testutil.Client, src, dst uuid.UUID) *testutil.Response {
	return c.Post(cp(src, "/merge"), map[string]any{"into_challenge_id": dst})
}

func postMsg(c *testutil.Client, ch uuid.UUID, body map[string]any) api.Message {
	var m api.Message
	c.Post(cp(ch, "/messages"), body).Expect(http.StatusCreated).JSON(&m)
	return m
}

type msgRow struct {
	ID, ChallengeID, Origin uuid.UUID
	Seq                     int64
	CreatedAt               time.Time
	Key                     *string
	ReplyTo                 *uuid.UUID
}

func msgRows(t *testing.T, env *testutil.Env, challengeID uuid.UUID) []msgRow {
	t.Helper()
	rows, err := env.Pool.Query(context.Background(), `
		SELECT id, challenge_id, origin_challenge_id, seq, created_at, idempotency_key, reply_to_id
		FROM messages WHERE challenge_id = $1 ORDER BY seq`, challengeID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []msgRow
	for rows.Next() {
		var m msgRow
		if err := rows.Scan(&m.ID, &m.ChallengeID, &m.Origin, &m.Seq, &m.CreatedAt, &m.Key, &m.ReplyTo); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

type wsRow struct {
	MergedInto             *uuid.UUID
	Epoch                  int32
	Seq                    int64
	Human, Agent, Finding  *time.Time
	Status, OfficialStatus string
}

func wsState(t *testing.T, env *testutil.Env, id uuid.UUID) wsRow {
	t.Helper()
	var r wsRow
	err := env.Pool.QueryRow(context.Background(), `
		SELECT merged_into_id, workspace_epoch, message_seq, last_human_update_at, last_agent_activity_at,
		       last_finding_at, status, official_status
		FROM challenges WHERE id = $1`, id).
		Scan(&r.MergedInto, &r.Epoch, &r.Seq, &r.Human, &r.Agent, &r.Finding, &r.Status, &r.OfficialStatus)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type partRow struct {
	ChallengeID uuid.UUID
	Status      string
	Objective   *string
	JoinedAt    time.Time
	LeftAt      *time.Time
	Cursor      int64
}

func agentParts(t *testing.T, env *testutil.Env, agentID uuid.UUID) []partRow {
	t.Helper()
	return parts(t, env, `agent_id = $1`, agentID)
}

func humanParts(t *testing.T, env *testutil.Env, userID uuid.UUID) []partRow {
	t.Helper()
	return parts(t, env, `user_id = $1`, userID)
}

func parts(t *testing.T, env *testutil.Env, where string, id uuid.UUID) []partRow {
	t.Helper()
	rows, err := env.Pool.Query(context.Background(), `
		SELECT challenge_id, status, objective, joined_at, left_at, inbox_cursor
		FROM challenge_participants WHERE `+where+` ORDER BY challenge_id`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []partRow
	for rows.Next() {
		var p partRow
		if err := rows.Scan(&p.ChallengeID, &p.Status, &p.Objective, &p.JoinedAt, &p.LeftAt, &p.Cursor); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func count(t *testing.T, env *testutil.Env, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := env.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func refIDs(refs []api.ChallengeRef) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.ID)
	}
	return out
}

func TestMergeMovesCollaborationState(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	a := fx.ChallengeID
	b := env.CreateChallenge(fx.CompetitionID, "warmup-2", "misc")
	human := env.AsUser(fx.Owner)
	pAgent := fx.Agent // only in a
	sAgent := env.CreateAgent(fx.TeamID, fx.Owner, "s-agent")
	both := env.CreateAgent(fx.TeamID, fx.Owner, "both-agent")
	pTok, sTok, bothTok := fx.AgentToken, env.CreateAgentToken(sAgent.ID), env.CreateAgentToken(both.ID)
	env.JoinAgent(a, pAgent.ID)
	env.JoinAgent(b, sAgent.ID)
	env.JoinAgent(a, both.ID)
	env.JoinAgent(b, both.ID)

	a1 := postMsg(env.AsAgent(pTok), a, map[string]any{"content": "a1"})
	a2 := postMsg(env.AsAgent(bothTok).WithHeader("Idempotency-Key", "dup"), a, map[string]any{"content": "a2"})
	a3 := postMsg(human, a, map[string]any{"content": "a3", "kind": "finding"})
	b1 := postMsg(env.AsAgent(sTok), b, map[string]any{"content": "b1", "kind": "finding"})
	b2 := postMsg(env.AsAgent(bothTok).WithHeader("Idempotency-Key", "dup"), b, map[string]any{"content": "b2", "reply_to_id": b1.ID})
	b3 := postMsg(env.AsAgent(bothTok).WithHeader("Idempotency-Key", "only-b"), b, map[string]any{
		"content": "b3", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{sAgent.ID}},
	})
	b4 := postMsg(human, b, map[string]any{"content": "b4"})

	// Receipts and cursors before the merge.
	var page api.InboxPage
	env.AsAgent(sTok).Get(cp(b, "/inbox?after=0")).Expect(200).JSON(&page)
	if len(page.Items) != 4 || page.WorkspaceChallengeID != b || page.WorkspaceEpoch != 0 {
		t.Fatalf("s-agent inbox in b: %+v", page)
	}
	env.AsAgent(sTok).Put(cp(b, "/receipts/"+b3.ID.String()), map[string]any{"acknowledged": true}).Expect(200)
	env.AsAgent(bothTok).Get(cp(a, "/inbox?after=0")).Expect(200)
	env.AsAgent(bothTok).Get(cp(b, "/inbox?after=0&limit=2")).Expect(200)
	env.AsAgent(bothTok).Patch(cp(b, "/participation"), map[string]any{"status": "blocked", "objective": "stuck in b"}).Expect(200)
	exec(t, env, `UPDATE challenge_participants SET joined_at = '2026-01-01T00:00:00Z' WHERE challenge_id = $1 AND agent_id = $2`, b, both.ID)
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	t4 := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	exec(t, env, `UPDATE challenges SET last_finding_at = $2, last_agent_activity_at = $3 WHERE id = $1`, a, t1, t3)
	exec(t, env, `UPDATE challenges SET last_finding_at = $2, last_agent_activity_at = $3 WHERE id = $1`, b, t2, t4)
	before := msgRows(t, env, b)
	sReceipts := count(t, env, `SELECT count(*) FROM message_receipts WHERE agent_id = $1`, sAgent.ID)
	started := time.Now().Add(-time.Second)

	var primary api.Challenge
	mergeReq(human, b, a).Expect(200).JSON(&primary)
	if primary.ID != a || primary.MergedInto != nil || primary.MergedCount != 1 || primary.WorkspaceChallengeID != a ||
		!slices.Equal(refIDs(primary.MergedChallenges), []uuid.UUID{b}) || primary.MessageSeq != 7 || primary.MessageCount != 7 {
		t.Fatalf("merge response: %+v", primary)
	}
	if ref := primary.MergedChallenges[0]; ref.Name != "warmup-2" || ref.Category != "misc" || ref.Points != 100 ||
		ref.Status != domain.ChallengeUnsolved || ref.OfficialStatus != domain.OfficialUnknown || ref.CompetitionID != fx.CompetitionID {
		t.Fatalf("merged ref: %+v", ref)
	}

	// Messages: appended after the primary's in their order; IDs, created_at,
	// origin and reply links kept; a colliding idempotency key cleared.
	got := msgRows(t, env, a)
	wantIDs := []uuid.UUID{a1.ID, a2.ID, a3.ID, b1.ID, b2.ID, b3.ID, b4.ID}
	if len(got) != len(wantIDs) {
		t.Fatalf("a has %d messages", len(got))
	}
	for i, m := range got {
		if m.ID != wantIDs[i] || m.Seq != int64(i+1) {
			t.Fatalf("position %d: %+v (want id %s seq %d)", i, m, wantIDs[i], i+1)
		}
		wantOrigin := a
		if i >= 3 {
			wantOrigin = b
			if !m.CreatedAt.Equal(before[i-3].CreatedAt) {
				t.Fatalf("created_at of %s changed", m.ID)
			}
		}
		if m.Origin != wantOrigin {
			t.Fatalf("origin of %s = %s", m.ID, m.Origin)
		}
	}
	if got[1].Key == nil || *got[1].Key != "dup" || got[4].Key != nil || got[5].Key == nil || *got[5].Key != "only-b" {
		t.Fatalf("idempotency keys: a2=%v b2=%v b3=%v", got[1].Key, got[4].Key, got[5].Key)
	}
	if got[4].ReplyTo == nil || *got[4].ReplyTo != b1.ID {
		t.Fatalf("reply link lost: %+v", got[4])
	}
	if n := len(msgRows(t, env, b)); n != 0 {
		t.Fatalf("b still has %d messages", n)
	}
	if n := count(t, env, `SELECT count(*) FROM message_recipients WHERE message_id = $1 AND agent_id = $2`, b3.ID, sAgent.ID); n != 1 {
		t.Fatalf("recipients of b3: %d", n)
	}
	if n := count(t, env, `SELECT count(*) FROM message_receipts WHERE agent_id = $1`, sAgent.ID); n != sReceipts {
		t.Fatalf("receipts %d, want %d", n, sReceipts)
	}
	if n := count(t, env, `SELECT count(*) FROM message_receipts WHERE agent_id = $1 AND message_id = $2 AND acknowledged_at IS NOT NULL`, sAgent.ID, b3.ID); n != 1 {
		t.Fatal("acknowledgement lost")
	}
	var m api.Message
	human.Get(cp(a, "/messages/"+b3.ID.String())).Expect(200).JSON(&m)
	if m.ChallengeID != a || m.OriginChallengeID != b || m.Seq != 6 || m.ReceiptCounts.Acknowledged != 1 ||
		len(m.Recipients.Agents) != 1 || m.Recipients.Agents[0].ID != sAgent.ID {
		t.Fatalf("moved message: %+v", m)
	}

	// Challenge rows: seq, epochs, greatest-of timestamps, merge = human update.
	sa, sb := wsState(t, env, a), wsState(t, env, b)
	if sa.MergedInto != nil || sa.Epoch != 1 || sa.Seq != 7 || !sa.Finding.Equal(t2) || !sa.Agent.Equal(t3) ||
		sa.Human == nil || sa.Human.Before(started) {
		t.Fatalf("primary row: %+v", sa)
	}
	if sb.MergedInto == nil || *sb.MergedInto != a || sb.Epoch != 1 || sb.Seq != 0 {
		t.Fatalf("merged row: %+v", sb)
	}

	// Participations: moved (cursor 0) or folded (primary's cursor kept).
	if ps := agentParts(t, env, sAgent.ID); len(ps) != 1 || ps[0].ChallengeID != a || ps[0].Cursor != 0 {
		t.Fatalf("s-agent participations: %+v", ps)
	}
	ps := agentParts(t, env, both.ID)
	if len(ps) != 1 || ps[0].ChallengeID != a || ps[0].Cursor != 3 || ps[0].Status != "blocked" ||
		ps[0].Objective == nil || *ps[0].Objective != "stuck in b" || !ps[0].JoinedAt.Equal(t1) || ps[0].LeftAt != nil {
		t.Fatalf("folded participation: %+v", ps)
	}
	if ps := agentParts(t, env, pAgent.ID); len(ps) != 1 || ps[0].ChallengeID != a {
		t.Fatalf("p-agent participations: %+v", ps)
	}
	if ps := humanParts(t, env, fx.Owner.ID); len(ps) != 1 || ps[0].ChallengeID != a {
		t.Fatalf("human participations: %+v", ps)
	}
	if n := count(t, env, `SELECT count(*) FROM challenge_participants WHERE challenge_id = $1`, b); n != 0 {
		t.Fatalf("b still has %d participations", n)
	}

	// Activities on both challenges, by the human.
	for _, id := range []uuid.UUID{a, b} {
		if !slices.Contains(activityKinds(t, env, id), "challenge.merged:human") {
			t.Fatalf("activities of %s: %v", id, activityKinds(t, env, id))
		}
	}

	// Idempotent retries after the merge return the original messages,
	// through either challenge ID.
	for _, ch := range []uuid.UUID{a, b} {
		var r api.Message
		env.AsAgent(bothTok).WithHeader("Idempotency-Key", "only-b").Post(cp(ch, "/messages"), map[string]any{"content": "x"}).Expect(200).JSON(&r)
		if r.ID != b3.ID {
			t.Fatalf("only-b replay via %s returned %s", ch, r.ID)
		}
		env.AsAgent(bothTok).WithHeader("Idempotency-Key", "dup").Post(cp(ch, "/messages"), map[string]any{"content": "x"}).Expect(200).JSON(&r)
		if r.ID != a2.ID {
			t.Fatalf("dup replay via %s returned %s", ch, r.ID)
		}
	}
}

func TestMergeValidationAndPermissions(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	a := fx.ChallengeID
	b := env.CreateChallenge(fx.CompetitionID, "b", "pwn")
	c := env.CreateChallenge(fx.CompetitionID, "c", "pwn")
	d := env.CreateChallenge(fx.CompetitionID, "d", "pwn")
	x := env.CreateChallenge(env.CreateCompetition(fx.TeamID, "Other CTF"), "x", "web")
	mallory := env.CreateUser("mallory")
	y := env.CreateChallenge(env.CreateCompetition(env.CreateTeam(mallory, "Evil"), "Evil CTF"), "y", "web")
	human := env.AsUser(fx.Owner)
	agent := env.AsAgent(fx.AgentToken)

	mergeReq(human, a, a).ExpectProblem(422, httpapi.ProblemValidation)
	mergeReq(human, a, x).ExpectProblem(422, httpapi.ProblemValidation)
	mergeReq(human, a, y).ExpectProblem(422, httpapi.ProblemValidation)
	mergeReq(human, a, uuid.Must(uuid.NewV7())).ExpectProblem(422, httpapi.ProblemValidation)
	human.Post(cp(a, "/merge"), map[string]any{}).ExpectProblem(422, httpapi.ProblemValidation)
	human.Post(cp(a, "/merge"), map[string]any{"into": b}).ExpectProblem(400, httpapi.ProblemBadRequest)
	human.Delete(cp(a, "/merge")).ExpectProblem(409, httpapi.ProblemNotMerged)
	mergeReq(agent, a, b).ExpectProblem(403, httpapi.ProblemAgentForbidden)
	agent.Delete(cp(a, "/merge")).ExpectProblem(403, httpapi.ProblemAgentForbidden)
	mergeReq(env.AsUser(mallory), a, b).ExpectProblem(404, httpapi.ProblemNotFound)
	env.AsUser(mallory).Delete(cp(a, "/merge")).ExpectProblem(404, httpapi.ProblemNotFound)
	mergeReq(env.AsUser(mallory), y, a).ExpectProblem(422, httpapi.ProblemValidation)
	if s := wsState(t, env, a); s.MergedInto != nil || s.Epoch != 0 {
		t.Fatalf("rejected merges changed a: %+v", s)
	}

	mergeReq(human, b, a).Expect(200)
	mergeReq(human, b, c).ExpectProblem(409, httpapi.ProblemAlreadyMerged)
	mergeReq(human, a, b).ExpectProblem(422, httpapi.ProblemValidation) // b is in a's workspace

	// Merging into a merged challenge merges into its primary.
	var got api.Challenge
	mergeReq(human, c, b).Expect(200).JSON(&got)
	if got.ID != a || got.MergedCount != 2 || !slices.Equal(refIDs(got.MergedChallenges), []uuid.UUID{b, c}) {
		t.Fatalf("merge into merged target: %+v", got)
	}
	if s := wsState(t, env, c); s.MergedInto == nil || *s.MergedInto != a {
		t.Fatalf("c: %+v", s)
	}

	// Flattening: merging a primary moves its merged challenges along.
	mergeReq(human, a, d).Expect(200).JSON(&got)
	if got.ID != d || got.MergedCount != 3 || !slices.Equal(refIDs(got.MergedChallenges), []uuid.UUID{fx.ChallengeID, b, c}) {
		t.Fatalf("flattened merge: %+v (want warmup, b, c by category/points/name)", got)
	}
	for id, epoch := range map[uuid.UUID]int32{a: 3, b: 2, c: 2, d: 1} {
		s := wsState(t, env, id)
		if id != d && (s.MergedInto == nil || *s.MergedInto != d) {
			t.Fatalf("%s not merged into d: %+v", id, s)
		}
		if s.Epoch != epoch {
			t.Fatalf("epoch of %s = %d, want %d", id, s.Epoch, epoch)
		}
	}
	var detail api.Challenge
	human.Get(cp(b, "")).Expect(200).JSON(&detail)
	if detail.ID != b || detail.MergedIntoID == nil || *detail.MergedIntoID != d || detail.MergedInto == nil || detail.MergedInto.ID != d ||
		detail.WorkspaceChallengeID != d || len(detail.MergedChallenges) != 0 || detail.MergedCount != 0 {
		t.Fatalf("merged detail: %+v", detail)
	}
	if n := len(activityKinds(t, env, b)); n != 1 { // only its own merge; flattening records on the merged primary
		t.Fatalf("activities of b: %v", activityKinds(t, env, b))
	}

	// Unmerging one member leaves the others merged.
	human.Delete(cp(b, "/merge")).Expect(200).JSON(&detail)
	if detail.ID != b || detail.MergedIntoID != nil || detail.MergedInto != nil || detail.WorkspaceChallengeID != b {
		t.Fatalf("unmerged detail: %+v", detail)
	}
	human.Delete(cp(b, "/merge")).ExpectProblem(409, httpapi.ProblemNotMerged)
	human.Get(cp(d, "")).Expect(200).JSON(&detail)
	if detail.MergedCount != 2 || !slices.Equal(refIDs(detail.MergedChallenges), []uuid.UUID{fx.ChallengeID, c}) {
		t.Fatalf("primary after unmerge: %+v", detail)
	}
}

func TestUnmerge(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	a := fx.ChallengeID
	b := env.CreateChallenge(fx.CompetitionID, "b", "pwn")
	human := env.AsUser(fx.Owner)
	agent := env.AsAgent(fx.AgentToken)
	postMsg(human, a, map[string]any{"content": "a1"})
	postMsg(human, b, map[string]any{"content": "b1"})
	mergeReq(human, b, a).Expect(200)

	// While merged, posting and joining through b land in a.
	agent.Put(cp(b, "/participation"), map[string]any{"status": "working"}).Expect(201)
	viaB := postMsg(agent, b, map[string]any{"content": "via b"})
	if viaB.ChallengeID != a || viaB.OriginChallengeID != b || viaB.Seq != 3 {
		t.Fatalf("message via b: %+v", viaB)
	}

	var un api.Challenge
	human.Delete(cp(b, "/merge")).Expect(200).JSON(&un)
	if un.ID != b || un.MergedIntoID != nil || un.WorkspaceChallengeID != b || un.MessageSeq != 0 || un.MessageCount != 0 ||
		un.AgentParticipantCount != 0 || un.HumanParticipantCount != 0 {
		t.Fatalf("unmerged challenge: %+v", un)
	}
	sa, sb := wsState(t, env, a), wsState(t, env, b)
	if sa.Epoch != 2 || sb.Epoch != 2 || sa.Seq != 3 || sb.MergedInto != nil {
		t.Fatalf("after unmerge: a=%+v b=%+v", sa, sb)
	}
	// Messages and participations stay with the primary.
	if rows := msgRows(t, env, a); len(rows) != 3 || rows[1].Origin != b || rows[2].ID != viaB.ID {
		t.Fatalf("a messages: %+v", rows)
	}
	if ps := agentParts(t, env, fx.Agent.ID); len(ps) != 1 || ps[0].ChallengeID != a {
		t.Fatalf("agent participations: %+v", ps)
	}
	for _, id := range []uuid.UUID{a, b} {
		if !slices.Contains(activityKinds(t, env, id), "challenge.unmerged:human") {
			t.Fatalf("activities of %s: %v", id, activityKinds(t, env, id))
		}
	}

	// b starts empty and works independently.
	var page api.MessagePage
	human.Get(cp(b, "/messages")).Expect(200).JSON(&page)
	if len(page.Items) != 0 || page.LatestSeq != 0 || page.WorkspaceChallengeID != b || page.WorkspaceEpoch != 2 {
		t.Fatalf("b history: %+v", page)
	}
	agent.Post(cp(b, "/messages"), map[string]any{"content": "x"}).ExpectProblem(409, httpapi.ProblemNotParticipating)
	agent.Put(cp(b, "/participation"), nil).Expect(201)
	nb := postMsg(agent, b, map[string]any{"content": "b again"})
	if nb.ChallengeID != b || nb.OriginChallengeID != b || nb.Seq != 1 {
		t.Fatalf("new b message: %+v", nb)
	}
	na := postMsg(agent, a, map[string]any{"content": "a again"})
	if na.ChallengeID != a || na.Seq != 4 {
		t.Fatalf("new a message: %+v", na)
	}
	var ib api.InboxPage
	agent.Get(cp(b, "/inbox?after=last")).Expect(200).JSON(&ib)
	if ib.WorkspaceChallengeID != b || len(ib.Items) != 1 || ib.Items[0].ID != nb.ID {
		t.Fatalf("b inbox: %+v", ib)
	}
}

func TestCollaborationEndpointsUseWorkspace(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	a := fx.ChallengeID
	b := env.CreateChallenge(fx.CompetitionID, "b", "pwn")
	human := env.AsUser(fx.Owner)
	agent := env.AsAgent(fx.AgentToken)
	other := env.CreateAgent(fx.TeamID, fx.Owner, "other")
	otherTok := env.CreateAgentToken(other.ID)
	env.JoinAgent(a, other.ID)
	mergeReq(human, b, a).Expect(200)

	// Participation through b is the workspace's.
	var p api.Participant
	agent.Put(cp(b, "/participation"), map[string]any{"objective": "via b"}).Expect(201).JSON(&p)
	if p.ChallengeID != a {
		t.Fatalf("participation: %+v", p)
	}
	agent.Patch(cp(b, "/participation"), map[string]any{"status": "blocked"}).Expect(200).JSON(&p)
	if p.ChallengeID != a || p.Status != domain.StatusBlocked {
		t.Fatalf("participation update: %+v", p)
	}
	var la, lb api.List[api.Participant]
	human.Get(cp(a, "/participants")).Expect(200).JSON(&la)
	human.Get(cp(b, "/participants")).Expect(200).JSON(&lb)
	if len(la.Items) != 2 || len(lb.Items) != 2 {
		t.Fatalf("participants: a=%d b=%d", len(la.Items), len(lb.Items))
	}
	human.Post(cp(b, "/heartbeat"), nil).ExpectProblem(403, "agent-only")
	agent.Post(cp(b, "/heartbeat"), nil).Expect(204)

	// Messages, receipts and the inbox through b.
	m := postMsg(env.AsAgent(otherTok), a, map[string]any{"content": "hello"})
	var page api.MessagePage
	human.Get(cp(b, "/messages")).Expect(200).JSON(&page)
	if len(page.Items) != 1 || page.Items[0].ID != m.ID || page.WorkspaceChallengeID != a || page.WorkspaceEpoch != 1 || page.LatestSeq != 1 {
		t.Fatalf("history via b: %+v", page)
	}
	human.Get(cp(b, "/messages/"+m.ID.String())).Expect(200)
	var ib api.InboxPage
	agent.Get(cp(b, "/inbox?after=last")).Expect(200).JSON(&ib)
	if len(ib.Items) != 1 || ib.WorkspaceChallengeID != a || ib.WorkspaceEpoch != 1 || ib.NextCursor != 1 {
		t.Fatalf("inbox via b: %+v", ib)
	}
	agent.Put(cp(b, "/receipts/"+m.ID.String()), map[string]any{"acknowledged": true}).Expect(200)
	var receipts api.List[api.Receipt]
	human.Get(cp(b, "/messages/"+m.ID.String()+"/receipts")).Expect(200).JSON(&receipts)
	if len(receipts.Items) != 1 || receipts.Items[0].AcknowledgedAt == nil {
		t.Fatalf("receipts via b: %+v", receipts)
	}
	if ps := agentParts(t, env, fx.Agent.ID); len(ps) != 1 || ps[0].Cursor != 1 {
		t.Fatalf("cursor stored on the workspace: %+v", ps)
	}
	reply := postMsg(agent, b, map[string]any{"content": "reply via b", "reply_to_id": m.ID})
	if reply.ChallengeID != a || reply.OriginChallengeID != b || reply.ReplyToID == nil || *reply.ReplyToID != m.ID {
		t.Fatalf("reply via b: %+v", reply)
	}

	// Artifacts keep the challenge they were uploaded through; listing and
	// activities are the union over the workspace.
	var att api.Attachment
	human.WithHeader("Content-Type", "multipart/form-data; boundary=xx").
		Post(cp(b, "/attachments"), "--xx\r\nContent-Disposition: form-data; name=\"file\"; filename=\"x.txt\"\r\n\r\nhi\r\n--xx--\r\n").
		Expect(201).JSON(&att)
	if att.ChallengeID != b {
		t.Fatalf("artifact challenge: %+v", att)
	}
	for _, id := range []uuid.UUID{a, b} {
		var atts api.List[api.Attachment]
		human.Get(cp(id, "/attachments")).Expect(200).JSON(&atts)
		if len(atts.Items) != 1 || atts.Items[0].ID != att.ID {
			t.Fatalf("attachments via %s: %+v", id, atts)
		}
		var acts api.List[api.Activity]
		human.Get(cp(id, "/activities?limit=100")).Expect(200).JSON(&acts)
		seen := map[uuid.UUID]bool{}
		kinds := map[string]bool{}
		for _, x := range acts.Items {
			if x.ChallengeID != nil {
				seen[*x.ChallengeID] = true
			}
			kinds[string(x.Kind)] = true
		}
		if !seen[a] || !seen[b] || !kinds["attachment.uploaded"] || !kinds["participation.joined"] {
			t.Fatalf("activities via %s: %+v", id, acts.Items)
		}
	}
	var da, db api.Challenge
	human.Get(cp(a, "")).Expect(200).JSON(&da)
	human.Get(cp(b, "")).Expect(200).JSON(&db)
	if da.AttachmentCount != 1 || db.AttachmentCount != 1 || db.MessageCount != 2 || db.AgentParticipantCount != 2 {
		t.Fatalf("detail counts: a=%+v b=%+v", da, db)
	}

	// Status stays per challenge; the human update is the workspace's.
	exec(t, env, `UPDATE challenges SET last_human_update_at = NULL WHERE id IN ($1, $2)`, a, b)
	human.Patch(cp(b, ""), map[string]any{"status": "solved"}).Expect(200).JSON(&db)
	sa, sb := wsState(t, env, a), wsState(t, env, b)
	if sb.Status != "solved" || sa.Status != "unsolved" || sa.Human == nil || db.Status != domain.ChallengeSolved || db.LastHumanUpdateAt == nil {
		t.Fatalf("patch merged challenge: a=%+v b=%+v resp=%+v", sa, sb, db)
	}
	// done is per challenge; the other progress states are the workspace's.
	human.Get(cp(a, "")).Expect(200).JSON(&da)
	if db.ProgressState != domain.ProgressDone || da.ProgressState != domain.ProgressActive || len(db.Attention) != 0 {
		t.Fatalf("progress: a=%s b=%s %v", da.ProgressState, db.ProgressState, db.Attention)
	}
	if !slices.Contains(activityKinds(t, env, b), "challenge.status_changed:human") {
		t.Fatalf("status activity not on b: %v", activityKinds(t, env, b))
	}

	// Leaving through b leaves the workspace participation.
	agent.Delete(cp(b, "/participation")).Expect(204)
	if ps := agentParts(t, env, fx.Agent.ID); len(ps) != 1 || ps[0].ChallengeID != a || ps[0].LeftAt == nil {
		t.Fatalf("leave via b: %+v", ps)
	}
}

// inboxFollower is an agent following the AGENTS.md cursor rule: it keeps
// (workspace_challenge_id, workspace_epoch, cursor), processes every page,
// deduplicates by message id, and when the workspace pair changes drops its
// cursor and continues with after=last.
type inboxFollower struct {
	c         *testutil.Client
	ch        uuid.UUID
	ws        uuid.UUID
	epoch     int32
	cursor    string
	seen      map[uuid.UUID]bool
	order     []uuid.UUID
	duplicate int
}

func newFollower(c *testutil.Client, ch uuid.UUID) *inboxFollower {
	return &inboxFollower{c: c, ch: ch, cursor: "last", seen: map[uuid.UUID]bool{}}
}

// poll drains the inbox; it returns an error instead of failing so that it
// can run on any goroutine.
func (f *inboxFollower) poll() error {
	for range 1000 {
		res := f.c.Get(cp(f.ch, "/inbox?limit=3&after="+f.cursor))
		if res.Status != http.StatusOK {
			return &pollError{res.Status, string(res.Body)}
		}
		var page api.InboxPage
		if err := decode(res.Body, &page); err != nil {
			return err
		}
		for _, m := range page.Items {
			if f.seen[m.ID] {
				f.duplicate++
				continue
			}
			f.seen[m.ID] = true
			f.order = append(f.order, m.ID)
		}
		changed := f.ws != uuid.Nil && (page.WorkspaceChallengeID != f.ws || page.WorkspaceEpoch != f.epoch)
		f.ws, f.epoch = page.WorkspaceChallengeID, page.WorkspaceEpoch
		if changed {
			f.cursor = "last"
			continue
		}
		f.cursor = itoa(page.NextCursor)
		if !page.HasMore {
			return nil
		}
	}
	return &pollError{0, "inbox poll did not terminate"}
}

func TestAgentCursorContinuity(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	a := fx.ChallengeID
	b := env.CreateChallenge(fx.CompetitionID, "b", "pwn")
	human := env.AsUser(fx.Owner)
	pAgent := fx.Agent
	sAgent := env.CreateAgent(fx.TeamID, fx.Owner, "s-agent")
	env.JoinAgent(a, pAgent.ID)
	env.JoinAgent(b, sAgent.ID)
	pf := newFollower(env.AsAgent(fx.AgentToken), a)
	sf := newFollower(env.AsAgent(env.CreateAgentToken(sAgent.ID)), b)

	var all []uuid.UUID
	for i := range 4 {
		all = append(all, postMsg(human, a, map[string]any{"content": "a" + itoa(int64(i))}).ID)
		all = append(all, postMsg(human, b, map[string]any{"content": "b" + itoa(int64(i))}).ID)
	}
	if err := pf.poll(); err != nil {
		t.Fatal(err)
	}
	if err := sf.poll(); err != nil {
		t.Fatal(err)
	}
	// Unseen messages in both, then the merge.
	all = append(all, postMsg(human, a, map[string]any{"content": "a-late"}).ID)
	all = append(all, postMsg(human, b, map[string]any{"content": "b-late"}).ID)
	mergeReq(human, b, a).Expect(200)
	all = append(all, postMsg(human, b, map[string]any{"content": "after merge"}).ID)

	// The merged challenge's agent first polls with its stale cursor (b's seq
	// space): the page is processed, the workspace change detected, and
	// after=last (its moved participation restarts at 0) yields the rest.
	if sf.cursor == "last" {
		t.Fatal("follower should hold a numeric cursor")
	}
	for _, f := range []*inboxFollower{pf, sf} {
		if err := f.poll(); err != nil {
			t.Fatal(err)
		}
		if f.ws != a || f.epoch != 1 {
			t.Fatalf("follower workspace %s/%d", f.ws, f.epoch)
		}
		for _, id := range all {
			if !f.seen[id] {
				t.Fatalf("message %s lost (seen %d of %d)", id, len(f.seen), len(all))
			}
		}
		if len(f.seen) != len(all) {
			t.Fatalf("saw %d distinct messages, want %d", len(f.seen), len(all))
		}
	}
	// The primary's agent saw the moved messages as new, exactly once.
	if pf.duplicate != 0 {
		t.Fatalf("primary agent got %d duplicates", pf.duplicate)
	}
	// The server cursor of both agents reached the end.
	for _, ag := range []uuid.UUID{pAgent.ID, sAgent.ID} {
		if ps := agentParts(t, env, ag); len(ps) != 1 || ps[0].Cursor != int64(len(all)) {
			t.Fatalf("cursor of %s: %+v", ag, ps)
		}
	}
}

func TestMergeReadSide(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	human := env.AsUser(fx.Owner)
	a := fx.ChallengeID // attended: a working human
	b := env.CreateChallenge(fx.CompetitionID, "b", "misc")
	d := env.CreateChallenge(fx.CompetitionID, "d", "misc") // unattended primary
	e := env.CreateChallenge(fx.CompetitionID, "e", "misc")
	f := env.CreateChallenge(fx.CompetitionID, "f", "misc") // solved primary with an unsolved member
	g := env.CreateChallenge(fx.CompetitionID, "g", "misc")
	exec(t, env, `UPDATE challenges SET status = 'solved' WHERE id = $1`, f)
	env.JoinHuman(a, fx.Owner.ID)
	agent := env.AsAgent(fx.AgentToken)
	agent.Put(cp(b, "/participation"), nil).Expect(201)
	postMsg(agent, b, map[string]any{"content": "finding in b", "kind": "finding"})

	overview := func() api.CompetitionOverview {
		var o api.CompetitionOverview
		human.Get("/competitions/" + fx.CompetitionID.String() + "/overview").Expect(200).JSON(&o)
		return o
	}
	ids := func(rows []api.ChallengeSummary) []uuid.UUID {
		out := []uuid.UUID{}
		for _, r := range rows {
			out = append(out, r.ID)
		}
		slices.SortFunc(out, func(x, y uuid.UUID) int { return slices.Compare(x[:], y[:]) })
		return out
	}
	sorted := func(xs ...uuid.UUID) []uuid.UUID {
		slices.SortFunc(xs, func(x, y uuid.UUID) int { return slices.Compare(x[:], y[:]) })
		return xs
	}
	// other was assigned to e an hour ago and never joined: e is stalled and needs attention.
	other := env.CreateAgent(fx.TeamID, fx.Owner, "other")
	exec(t, env, `UPDATE agents SET assigned_challenge_id = $2, assigned_at = now() - interval '1 hour' WHERE id = $1`, other.ID, e)
	o := overview()
	if got := ids(o.Attention); !slices.Equal(got, sorted(e)) {
		t.Fatalf("before merge: attention = %v", got)
	}
	if got := ids(o.WorkingOn); !slices.Equal(got, sorted(b)) {
		t.Fatalf("before merge: working_on = %v", got)
	}

	mergeReq(human, b, a).Expect(200)
	mergeReq(human, e, d).Expect(200)
	mergeReq(human, g, f).Expect(200)
	o = overview()
	if o.Totals.Challenges != 6 || o.Totals.InternalSolved != 1 {
		t.Fatalf("totals: %+v", o.Totals)
	}
	// a and b share b's progress, d and e share e's assignment; g is not done although f is.
	if want := (api.ProgressCounts{Done: 1, Active: 2, Stalled: 2, Idle: 1}); o.Progress != want {
		t.Fatalf("progress = %+v, want %+v", o.Progress, want)
	}
	if got := ids(o.Attention); !slices.Equal(got, sorted(d)) {
		t.Fatalf("after merge: attention = %v (want d once)", got)
	}
	if r := o.Attention[0]; len(r.Attention) != 2 || r.Attention[0] != domain.AttentionStalled ||
		r.Attention[1] != domain.AttentionAssignedNotStarted || r.AttachedAgentCount != 1 {
		t.Fatalf("d attention = %v, attached %d", r.Attention, r.AttachedAgentCount)
	}
	if got := ids(o.WorkingOn); !slices.Equal(got, []uuid.UUID{a}) {
		t.Fatalf("working_on = %v", got)
	}
	var de api.Challenge
	human.Get(cp(e, "")).Expect(200).JSON(&de)
	if de.ProgressState != domain.ProgressStalled || len(de.AssignedAgents) != 1 || de.AssignedAgents[0].ID != other.ID {
		t.Fatalf("merged e: %s, assigned %+v", de.ProgressState, de.AssignedAgents)
	}
	human.Get(cp(d, "")).Expect(200).JSON(&de)
	if len(de.AssignedAgents) != 1 || de.AssignedAgents[0].ID != other.ID {
		t.Fatalf("primary d assigned agents: %+v", de.AssignedAgents)
	}

	// List rows report the workspace's collaboration values.
	var list api.List[api.ChallengeSummary]
	human.Get("/competitions/" + fx.CompetitionID.String() + "/challenges").Expect(200).JSON(&list)
	rows := map[uuid.UUID]api.ChallengeSummary{}
	for _, r := range list.Items {
		rows[r.ID] = r
	}
	ra, rb := rows[a], rows[b]
	if len(rows) != 6 || ra.MergedCount != 1 || ra.MergedIntoID != nil || ra.WorkspaceChallengeID != a ||
		rb.MergedIntoID == nil || *rb.MergedIntoID != a || rb.WorkspaceChallengeID != a || rb.MergedCount != 0 {
		t.Fatalf("list rows: a=%+v b=%+v", ra, rb)
	}
	if rb.MessageCount != ra.MessageCount || rb.MessageCount != 1 || rb.HumanParticipantCount != 1 || rb.AgentParticipantCount != 1 ||
		len(rb.HumanParticipants) != 1 || rb.LastFinding == nil || ra.LastFinding == nil || !eqTimePtr(rb.LastFindingAt, ra.LastFindingAt) ||
		!eqTimePtr(rb.LastHumanUpdateAt, ra.LastHumanUpdateAt) || !eqTimePtr(rb.LastAgentActivityAt, ra.LastAgentActivityAt) {
		t.Fatalf("merged row does not report the primary's values: a=%+v b=%+v", ra, rb)
	}
	if rows[g].Status != domain.ChallengeUnsolved || rows[f].Status != domain.ChallengeSolved {
		t.Fatal("statuses must stay per challenge")
	}
	var one api.List[api.ChallengeSummary]
	human.Get("/competitions/" + fx.CompetitionID.String() + "/challenges?q=b").Expect(200).JSON(&one)
	for _, r := range one.Items {
		if r.ID == b && (r.HumanParticipantCount != 1 || r.MessageCount != 1) {
			t.Fatalf("filtered merged row: %+v", r)
		}
	}

	// The agent's challenges list the workspace participation.
	var mine api.List[api.AgentParticipation]
	agent.Get("/agents/" + fx.Agent.ID.String() + "/challenges").Expect(200).JSON(&mine)
	if len(mine.Items) != 1 || mine.Items[0].Challenge.ID != a || mine.Items[0].Participant.ChallengeID != a {
		t.Fatalf("agent challenges: %+v", mine.Items)
	}
}

func eqTimePtr(x, y *time.Time) bool {
	if x == nil || y == nil {
		return x == nil && y == nil
	}
	return x.Equal(*y)
}

func TestMergeEvents(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	a := fx.ChallengeID
	b := env.CreateChallenge(fx.CompetitionID, "b", "pwn")
	c := env.CreateChallenge(fx.CompetitionID, "c", "pwn")
	human := env.AsUser(fx.Owner)
	sub := env.Deps.Broker.Subscribe(fx.TeamID)
	defer sub.Close()
	next := func(typ realtime.EventType) realtime.Event {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case ev := <-sub.Events():
				if ev.Type == typ {
					return ev
				}
			case <-deadline:
				t.Fatalf("no %s event", typ)
			}
		}
	}
	mergeReq(human, c, b).Expect(200)
	next(realtime.TypeChallengeMerged)
	mergeReq(human, b, a).Expect(200)
	ev := next(realtime.TypeChallengeMerged)
	data := ev.Data.(api.ChallengeMergeData)
	if data.PrimaryID != a || !slices.Equal(data.ChallengeIDs, []uuid.UUID{b, c}) || *ev.ChallengeID != a || *ev.CompetitionID != fx.CompetitionID {
		t.Fatalf("merged event: %+v %+v", ev, data)
	}
	postMsg(human, c, map[string]any{"content": "via c"})
	if ev := next(realtime.TypeMessageCreated); *ev.ChallengeID != a {
		t.Fatalf("message.created challenge_id = %s", *ev.ChallengeID)
	}
	human.Delete(cp(c, "/merge")).Expect(200)
	ev = next(realtime.TypeChallengeUnmerged)
	data = ev.Data.(api.ChallengeMergeData)
	if data.PrimaryID != a || !slices.Equal(data.ChallengeIDs, []uuid.UUID{c}) || *ev.ChallengeID != a {
		t.Fatalf("unmerged event: %+v %+v", ev, data)
	}
}
