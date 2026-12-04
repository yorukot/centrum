package challenge_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// TestProgressTransitions walks one challenge through every progress state
// and attention reason. Writes happen at the real time; the read clock
// (Deps.Now) is moved forward to let time pass.
func TestProgressTransitions(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	var offset time.Duration
	env.Deps.Now = func() time.Time { return time.Now().UTC().Add(offset) }
	human, agent := env.AsUser(fx.Owner), env.AsAgent(fx.AgentToken)
	ch := cp(fx.ChallengeID, "")
	expect := func(label string, want domain.ProgressState, reasons ...domain.AttentionReason) {
		t.Helper()
		var c api.Challenge
		human.Get(ch).Expect(200).JSON(&c)
		if c.ProgressState != want || fmt.Sprint(c.Attention) != fmt.Sprint(reasons) {
			t.Fatalf("%s: %s %v, want %s %v", label, c.ProgressState, c.Attention, want, reasons)
		}
	}
	lastProgress := func() time.Time {
		t.Helper()
		var at *time.Time
		_ = env.Pool.QueryRow(context.Background(), `SELECT last_progress_at FROM challenges WHERE id = $1`, fx.ChallengeID).Scan(&at)
		if at == nil {
			t.Fatal("last_progress_at is null")
		}
		return *at
	}

	expect("new", domain.ProgressIdle)
	agent.Put(cp(fx.ChallengeID, "/participation"), map[string]any{"objective": "recon"}).Expect(201)
	expect("agent joined", domain.ProgressActive)

	// Without meaningful activity for CENTRUM_STALL_AFTER (30m) it stalls: an agent is attached.
	offset = 31 * time.Minute
	expect("30 minutes later", domain.ProgressStalled, domain.AttentionStalled)
	// Heartbeats and polling never count.
	before := lastProgress()
	agent.Post(cp(fx.ChallengeID, "/heartbeat"), nil).Expect(204)
	agent.Get(cp(fx.ChallengeID, "/messages")).Expect(200)
	agent.Get(cp(fx.ChallengeID, "/participants")).Expect(200)
	if !lastProgress().Equal(before) {
		t.Fatal("heartbeat or polling changed last_progress_at")
	}
	expect("after heartbeat", domain.ProgressStalled, domain.AttentionStalled)
	offset = 0
	expect("back to now", domain.ProgressActive)

	// Any message revives it.
	exec(t, env, `UPDATE challenges SET last_progress_at = last_progress_at - interval '31 minutes' WHERE id = $1`, fx.ChallengeID)
	expect("backdated", domain.ProgressStalled, domain.AttentionStalled)
	postMsg(agent, fx.ChallengeID, map[string]any{"content": "mapped the endpoints", "kind": "progress"})
	expect("message", domain.ProgressActive)

	// An agent reporting blocked needs a human; working again clears it.
	agent.Patch(cp(fx.ChallengeID, "/participation"), map[string]any{"status": "blocked"}).Expect(200)
	expect("blocked", domain.ProgressActive, domain.AttentionBlocked)
	agent.Patch(cp(fx.ChallengeID, "/participation"), map[string]any{"status": "working"}).Expect(200)
	expect("unblocked", domain.ProgressActive)

	// A request nobody answers for CENTRUM_UNANSWERED_REQUEST_AFTER (10m).
	postMsg(human, fx.ChallengeID, map[string]any{"content": "can someone check the cookie?", "kind": "request"})
	offset = 9 * time.Minute
	expect("fresh request", domain.ProgressActive)
	offset = 11 * time.Minute
	expect("unanswered request", domain.ProgressActive, domain.AttentionUnansweredRequest)
	offset = 0
	postMsg(agent, fx.ChallengeID, map[string]any{"content": "the cookie is signed"})
	offset = 11 * time.Minute
	expect("answered request", domain.ProgressActive)

	// A finished agent is not attached: without progress the challenge is idle.
	offset = 0
	agent.Patch(cp(fx.ChallengeID, "/participation"), map[string]any{"status": "finished"}).Expect(200)
	offset = 31 * time.Minute
	expect("agent finished", domain.ProgressIdle)

	// An assignment is progress and attaches the agent; not joining raises assigned_not_started.
	offset = 0
	other := env.CreateAgent(fx.TeamID, fx.Owner, "other")
	human.Put("/agents/"+other.ID.String()+"/assignment", map[string]any{"challenge_id": fx.ChallengeID}).Expect(200)
	expect("assigned", domain.ProgressActive)
	offset = 31 * time.Minute
	expect("assigned, not started", domain.ProgressStalled, domain.AttentionStalled, domain.AttentionAssignedNotStarted)

	// Solved: done, never any attention.
	offset = 0
	human.Patch(ch, map[string]any{"status": "solved"}).Expect(200)
	offset = 31 * time.Minute
	expect("solved", domain.ProgressDone)
	human.Patch(ch, map[string]any{"status": "unsolved"}).Expect(200)
	expect("reopened", domain.ProgressStalled, domain.AttentionStalled, domain.AttentionAssignedNotStarted)
}
