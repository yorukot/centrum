package participation_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/config"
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

func TestAgentParticipationLifecycle(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	agent := env.AsAgent(fx.AgentToken)
	path := chPath(fx.ChallengeID, "/participation")

	// First join: 201, status defaults to working, meaningful agent activity only.
	var p api.Participant
	agent.Put(path, map[string]any{"objective": "  Reverse the VM  "}).Expect(http.StatusCreated).JSON(&p)
	if p.Kind != domain.ParticipantAgent || p.Agent == nil || p.Agent.ID != fx.Agent.ID || p.User != nil ||
		p.Status != domain.StatusWorking || p.Objective == nil || *p.Objective != "Reverse the VM" ||
		p.LeftAt != nil || p.FinishedAt != nil || p.LastActivityAt == nil || p.LastSeenAt == nil ||
		p.StatusUpdatedAt == nil || p.Freshness != domain.FreshnessRecent || !p.IsActive ||
		p.InboxCursor == nil || *p.InboxCursor != 0 || p.Agent.Owner.ID != fx.Owner.ID {
		t.Fatalf("unexpected participant: %+v", p)
	}
	ct := readChallengeTimes(t, env, fx.ChallengeID)
	if ct.Human != nil || ct.Agent == nil {
		t.Fatalf("agent join must bump only last_agent_activity_at: %+v", ct)
	}

	// Idempotent re-join without changes: 200, same row.
	var again api.Participant
	agent.Put(path, map[string]any{"objective": "Reverse the VM"}).Expect(http.StatusOK).JSON(&again)
	if again.ID != p.ID || !again.JoinedAt.Equal(p.JoinedAt) {
		t.Fatalf("rejoin changed the row: %+v", again)
	}

	// Finished sets finished_at; moving away clears it.
	var fin api.Participant
	agent.Patch(path, map[string]any{"status": "finished"}).Expect(http.StatusOK).JSON(&fin)
	if fin.Status != domain.StatusFinished || fin.FinishedAt == nil || fin.IsActive {
		t.Fatalf("finish: %+v", fin)
	}
	var back api.Participant
	agent.Patch(path, map[string]any{"status": "blocked", "objective": nil}).Expect(http.StatusOK).JSON(&back)
	if back.Status != domain.StatusBlocked || back.FinishedAt != nil || back.Objective != nil {
		t.Fatalf("unfinish: %+v", back)
	}

	// Validation.
	agent.Patch(path, map[string]any{}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	agent.Patch(path, map[string]any{"status": "running"}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	long := make([]byte, 1001)
	for i := range long {
		long[i] = 'x'
	}
	agent.Put(path, map[string]any{"objective": string(long)}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	agent.Patch(path, map[string]any{"bogus": 1}).ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)

	// Leave keeps the row; PATCH then conflicts; leaving twice is fine.
	agent.Delete(path).Expect(http.StatusNoContent)
	agent.Delete(path).Expect(http.StatusNoContent)
	agent.Patch(path, map[string]any{"status": "working"}).ExpectProblem(http.StatusConflict, httpapi.ProblemNotParticipating)
	var list api.List[api.Participant]
	agent.Get(chPath(fx.ChallengeID, "/participants")).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 0 {
		t.Fatalf("left participant listed by default: %+v", list.Items)
	}
	agent.Get(chPath(fx.ChallengeID, "/participants?include_left=true")).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].LeftAt == nil || list.Items[0].IsActive {
		t.Fatalf("include_left: %+v", list.Items)
	}

	// Resume: same row, left_at cleared, joined_at moves, status back to working.
	var resumed api.Participant
	agent.Put(path, nil).Expect(http.StatusOK).JSON(&resumed)
	if resumed.ID != p.ID || resumed.LeftAt != nil || !resumed.JoinedAt.After(p.JoinedAt) || resumed.Status != domain.StatusWorking {
		t.Fatalf("resume: %+v (first join %v)", resumed, p.JoinedAt)
	}

	// Activities recorded for every meaningful change, all by the agent.
	var kinds []string
	rows, err := env.Pool.Query(context.Background(),
		`SELECT kind FROM activities WHERE challenge_id = $1 AND actor_agent_id = $2 ORDER BY id`, fx.ChallengeID, fx.Agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		kinds = append(kinds, k)
	}
	want := []string{"participation.joined", "participation.status_changed", "participation.status_changed",
		"participation.objective_changed", "participation.left", "participation.joined"}
	if len(kinds) != len(want) {
		t.Fatalf("activities %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("activities %v, want %v", kinds, want)
		}
	}
	if ct := readChallengeTimes(t, env, fx.ChallengeID); ct.Human != nil {
		t.Fatalf("agent actions bumped last_human_update_at: %+v", ct)
	}
}

// Humans never join, update or leave by hand, nor send heartbeats: they join
// automatically by posting a message or uploading a file.
func TestHumanParticipationIsAutomatic(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	path := chPath(fx.ChallengeID, "/participation")

	owner.Put(path, map[string]any{"status": "idle"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)
	owner.Patch(path, map[string]any{"status": "working"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)
	owner.Delete(path).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)
	owner.Post(chPath(fx.ChallengeID, "/heartbeat"), nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)
	var n int
	_ = env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM challenge_participants WHERE challenge_id = $1`, fx.ChallengeID).Scan(&n)
	if n != 0 {
		t.Fatalf("%d participations after rejected requests", n)
	}

	// Publishing joins the human (working); a second message reuses the participation.
	owner.Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": "looking at it"}).Expect(http.StatusCreated)
	owner.Post(chPath(fx.ChallengeID, "/messages"), map[string]any{"content": "still here"}).Expect(http.StatusCreated)
	var list api.List[api.Participant]
	owner.Get(chPath(fx.ChallengeID, "/participants")).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].Kind != domain.ParticipantHuman || list.Items[0].User.ID != fx.Owner.ID ||
		list.Items[0].Status != domain.StatusWorking || list.Items[0].InboxCursor != nil {
		t.Fatalf("participants = %+v", list.Items)
	}
	if ct := readChallengeTimes(t, env, fx.ChallengeID); ct.Human == nil || ct.Agent != nil {
		t.Fatalf("human post must bump only last_human_update_at: %+v", ct)
	}
}

func TestAgentHeartbeatIsPresenceOnly(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	pid := env.JoinAgent(fx.ChallengeID, fx.Agent.ID)
	agent := env.AsAgent(fx.AgentToken)
	agent.Post(chPath(fx.ChallengeID, "/heartbeat"), nil).Expect(http.StatusNoContent)
	var seen, activity *time.Time
	_ = env.Pool.QueryRow(context.Background(), `SELECT last_seen_at, last_activity_at FROM challenge_participants WHERE id = $1`, pid).Scan(&seen, &activity)
	if seen == nil || activity != nil {
		t.Fatalf("agent heartbeat: last_seen_at=%v last_activity_at=%v", seen, activity)
	}
	if ct := readChallengeTimes(t, env, fx.ChallengeID); ct.Agent != nil || ct.Human != nil {
		t.Fatalf("agent heartbeat bumped challenge timestamps: %+v", ct)
	}
	var progress *time.Time
	_ = env.Pool.QueryRow(context.Background(), `SELECT last_progress_at FROM challenges WHERE id = $1`, fx.ChallengeID).Scan(&progress)
	if progress != nil {
		t.Fatalf("agent heartbeat is not progress: last_progress_at = %v", progress)
	}
}

func TestFreshness(t *testing.T) {
	env := testutil.New(t, testutil.WithConfig(func(c *config.Config) { c.StaleAfter = 5 * time.Minute }))
	fx := env.NewFixture()
	recent := env.CreateAgent(fx.TeamID, fx.Owner, "recent")
	stale := env.CreateAgent(fx.TeamID, fx.Owner, "stale")
	never := env.CreateAgent(fx.TeamID, fx.Owner, "never")
	ctx := context.Background()
	for _, a := range []testutil.Agent{recent, stale, never} {
		env.JoinAgent(fx.ChallengeID, a.ID)
	}
	env.Pool.Exec(ctx, `UPDATE challenge_participants SET last_seen_at = now() - interval '1 minute' WHERE agent_id = $1`, recent.ID)
	env.Pool.Exec(ctx, `UPDATE challenge_participants SET last_seen_at = now() - interval '6 minutes' WHERE agent_id = $1`, stale.ID)
	env.Pool.Exec(ctx, `UPDATE challenge_participants SET status = 'blocked' WHERE agent_id = $1`, never.ID)

	var list api.List[api.Participant]
	env.AsUser(fx.Owner).Get(chPath(fx.ChallengeID, "/participants?kind=agent")).Expect(http.StatusOK).JSON(&list)
	got := map[uuid.UUID]api.Participant{}
	for _, p := range list.Items {
		got[p.Agent.ID] = p
	}
	if p := got[recent.ID]; p.Freshness != domain.FreshnessRecent || !p.IsActive {
		t.Fatalf("recent: %+v", p)
	}
	if p := got[stale.ID]; p.Freshness != domain.FreshnessStale || p.IsActive {
		t.Fatalf("stale: %+v", p)
	}
	if p := got[never.ID]; p.Freshness != domain.FreshnessUnknown || p.IsActive || p.Status != domain.StatusBlocked {
		t.Fatalf("never seen: %+v", p)
	}
	env.AsUser(fx.Owner).Get(chPath(fx.ChallengeID, "/participants?kind=robot")).ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
}

func TestAgentChallengesAndIsolation(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	other := env.CreateAgent(fx.TeamID, fx.Owner, "other")
	otherToken := env.CreateAgentToken(other.ID)
	agent := env.AsAgent(fx.AgentToken)
	agent.Put(chPath(fx.ChallengeID, "/participation"), map[string]any{"objective": "x"}).Expect(http.StatusCreated)

	var list api.List[api.AgentParticipation]
	agent.Get("/agents/" + fx.Agent.ID.String() + "/challenges").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].Challenge.ID != fx.ChallengeID || list.Items[0].Challenge.Name != "warmup" ||
		list.Items[0].Competition.ID != fx.CompetitionID || list.Items[0].Participant.Objective == nil {
		t.Fatalf("agent challenges: %+v", list.Items)
	}
	env.AsUser(fx.Owner).Get("/agents/" + fx.Agent.ID.String() + "/challenges").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 {
		t.Fatalf("human view: %+v", list.Items)
	}
	// Another agent of the same team may not list it.
	env.AsAgent(otherToken).Get("/agents/"+fx.Agent.ID.String()+"/challenges").ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)

	// Another team: 404 everywhere.
	mallory := env.CreateUser("mallory")
	env.CreateTeam(mallory, "Evil")
	m := env.AsUser(mallory)
	m.Get(chPath(fx.ChallengeID, "/participants")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Put(chPath(fx.ChallengeID, "/participation"), nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)
	m.Post(chPath(fx.ChallengeID, "/heartbeat"), nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)
	m.Get("/agents/"+fx.Agent.ID.String()+"/challenges").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Get(chPath(uuid.Must(uuid.NewV7()), "/participants")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
}

func TestParticipationEvents(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	sub := env.Deps.Broker.Subscribe(fx.TeamID)
	defer sub.Close()
	agent := env.AsAgent(fx.AgentToken)
	agent.Put(chPath(fx.ChallengeID, "/participation"), nil).Expect(http.StatusCreated)
	ev := nextEvent(t, sub)
	if ev.Type != realtime.TypeParticipationUpdated || ev.ChallengeID == nil || *ev.ChallengeID != fx.ChallengeID {
		t.Fatalf("event: %+v", ev)
	}
	// A no-op re-join publishes nothing; a leave does.
	agent.Put(chPath(fx.ChallengeID, "/participation"), nil).Expect(http.StatusOK)
	agent.Delete(chPath(fx.ChallengeID, "/participation")).Expect(http.StatusNoContent)
	ev = nextEvent(t, sub)
	data := ev.Data.(struct {
		Participant api.Participant `json:"participant"`
	})
	if data.Participant.LeftAt == nil {
		t.Fatalf("expected the leave event, got %+v", data.Participant)
	}
}

func nextEvent(t *testing.T, sub *realtime.Subscription) realtime.Event {
	t.Helper()
	select {
	case ev := <-sub.Events():
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("no realtime event")
	}
	return realtime.Event{}
}
