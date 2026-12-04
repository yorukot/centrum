package activity_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

type stamps struct {
	HumanUpdate, AgentActivity, Finding *time.Time
}

func challengeStamps(t *testing.T, env *testutil.Env, id uuid.UUID) stamps {
	t.Helper()
	var s stamps
	err := env.Pool.QueryRow(context.Background(),
		`SELECT last_human_update_at, last_agent_activity_at, last_finding_at FROM challenges WHERE id = $1`, id).
		Scan(&s.HumanUpdate, &s.AgentActivity, &s.Finding)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func participantStamps(t *testing.T, env *testutil.Env, participantID uuid.UUID) (seen, active *time.Time) {
	t.Helper()
	err := env.Pool.QueryRow(context.Background(),
		`SELECT last_seen_at, last_activity_at FROM challenge_participants WHERE id = $1`, participantID).Scan(&seen, &active)
	if err != nil {
		t.Fatal(err)
	}
	return seen, active
}

func agentSeen(t *testing.T, env *testutil.Env, agentID uuid.UUID) *time.Time {
	t.Helper()
	var seen *time.Time
	if err := env.Pool.QueryRow(context.Background(), `SELECT last_seen_at FROM agents WHERE id = $1`, agentID).Scan(&seen); err != nil {
		t.Fatal(err)
	}
	return seen
}

func TestRecordAppliesPresenceRules(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	rec := env.Deps.Activity
	ctx := context.Background()
	humanPart := env.JoinHuman(fx.ChallengeID, fx.Owner.ID)
	agentPart := env.JoinAgent(fx.ChallengeID, fx.Agent.ID)
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	record := func(e activity.Entry) store.Activity {
		t.Helper()
		var row store.Activity
		err := env.Deps.InTx(ctx, func(q *store.Queries) error {
			var err error
			row, err = rec.Record(ctx, q, e)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}

	// Agent meaningful action: agent fields only, never last_human_update_at.
	row := record(activity.Entry{
		TeamID: fx.TeamID, CompetitionID: &fx.CompetitionID, ChallengeID: &fx.ChallengeID,
		Actor: activity.Agent(fx.Agent.ID), Kind: domain.ActivityParticipationStatusChanged,
		Data: map[string]any{"from": "working", "to": "blocked"}, At: t0,
	})
	if row.ActorKind != "agent" || string(row.Data) == "{}" || !row.CreatedAt.Equal(t0) {
		t.Fatalf("unexpected row: %+v", row)
	}
	s := challengeStamps(t, env, fx.ChallengeID)
	if s.HumanUpdate != nil || s.AgentActivity == nil || !s.AgentActivity.Equal(t0) || s.Finding != nil {
		t.Fatalf("after agent action: %+v", s)
	}
	if seen, active := participantStamps(t, env, agentPart); seen == nil || active == nil || !active.Equal(t0) {
		t.Fatalf("agent participant stamps: %v %v", seen, active)
	}
	if hs, ha := participantStamps(t, env, humanPart); ha != nil && ha.Equal(t0) {
		t.Fatalf("human participant touched by agent action: %v %v", hs, ha)
	}
	if seen := agentSeen(t, env, fx.Agent.ID); seen == nil || seen.Before(t0) {
		t.Fatalf("agent last_seen_at: %v", seen)
	}

	// Human meaningful action.
	t1 := t0.Add(time.Minute)
	record(activity.Entry{
		TeamID: fx.TeamID, CompetitionID: &fx.CompetitionID, ChallengeID: &fx.ChallengeID,
		Actor: activity.Human(fx.Owner.ID), Kind: domain.ActivityChallengeUpdated, At: t1,
	})
	s = challengeStamps(t, env, fx.ChallengeID)
	if s.HumanUpdate == nil || !s.HumanUpdate.Equal(t1) || !s.AgentActivity.Equal(t0) {
		t.Fatalf("after human action: %+v", s)
	}
	if _, active := participantStamps(t, env, humanPart); active == nil || !active.Equal(t1) {
		t.Fatalf("human participant last_activity_at: %v", active)
	}

	// Timestamps never move backwards.
	record(activity.Entry{
		TeamID: fx.TeamID, CompetitionID: &fx.CompetitionID, ChallengeID: &fx.ChallengeID,
		Actor: activity.Human(fx.Owner.ID), Kind: domain.ActivityChallengeUpdated, At: t0.Add(-time.Hour),
	})
	if s = challengeStamps(t, env, fx.ChallengeID); !s.HumanUpdate.Equal(t1) {
		t.Fatalf("last_human_update_at moved backwards: %v", s.HumanUpdate)
	}

	// System actions (sync) touch nothing; SkipTouch records only.
	t2 := t1.Add(time.Minute)
	record(activity.Entry{
		TeamID: fx.TeamID, CompetitionID: &fx.CompetitionID, ChallengeID: &fx.ChallengeID,
		Actor: activity.System(), Kind: domain.ActivityChallengePointsChanged, Data: map[string]any{"from": 100, "to": 50}, At: t2,
	})
	record(activity.Entry{
		TeamID: fx.TeamID, CompetitionID: &fx.CompetitionID, ChallengeID: &fx.ChallengeID,
		Actor: activity.Human(fx.Owner.ID), Kind: domain.ActivityChallengeUpdated, At: t2, SkipTouch: true,
	})
	if s = challengeStamps(t, env, fx.ChallengeID); !s.HumanUpdate.Equal(t1) || !s.AgentActivity.Equal(t0) || s.Finding != nil {
		t.Fatalf("system/skip-touch changed stamps: %+v", s)
	}

	// Findings (Touch without an activity row, as message publishing does).
	t3 := t2.Add(time.Minute)
	err := env.Deps.InTx(ctx, func(q *store.Queries) error {
		return rec.Touch(ctx, q, activity.Touch{ChallengeID: fx.ChallengeID, Actor: activity.Agent(fx.Agent.ID), Finding: true, At: t3})
	})
	if err != nil {
		t.Fatal(err)
	}
	if s = challengeStamps(t, env, fx.ChallengeID); s.Finding == nil || !s.Finding.Equal(t3) || !s.AgentActivity.Equal(t3) || !s.HumanUpdate.Equal(t1) {
		t.Fatalf("after finding: %+v", s)
	}
}

func TestRecordValidation(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	rec := env.Deps.Activity
	ctx := context.Background()
	bad := []activity.Entry{
		{TeamID: fx.TeamID, Actor: activity.Human(fx.Owner.ID), Kind: "nope"},
		{TeamID: fx.TeamID, Actor: activity.Actor{Kind: domain.ActorHuman}, Kind: domain.ActivityChallengeUpdated},
		{TeamID: fx.TeamID, Actor: activity.Actor{Kind: domain.ActorSystem, UserID: &fx.Owner.ID}, Kind: domain.ActivityChallengeUpdated},
		{TeamID: fx.TeamID, ChallengeID: &fx.ChallengeID, Actor: activity.System(), Kind: domain.ActivityChallengeUpdated},
		{TeamID: fx.TeamID, Actor: activity.System(), Kind: domain.ActivityChallengeUpdated, Data: []int{1}},
	}
	for i, e := range bad {
		err := env.Deps.InTx(ctx, func(q *store.Queries) error {
			_, err := rec.Record(ctx, q, e)
			return err
		})
		if err == nil {
			t.Errorf("entry %d: expected an error", i)
		}
	}
}

func TestObserveIsThrottled(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	part := env.JoinAgent(fx.ChallengeID, fx.Agent.ID)
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	rec := activity.NewRecorder(env.Queries, activity.Options{Now: func() time.Time { return now }})
	ctx := context.Background()

	rec.ObserveAgent(ctx, fx.Agent.ID, fx.ChallengeID)
	seen, active := participantStamps(t, env, part)
	if seen == nil || !seen.Equal(now) || active != nil {
		t.Fatalf("first observation: seen=%v active=%v", seen, active)
	}
	first := now
	now = now.Add(5 * time.Second)
	rec.ObserveAgent(ctx, fx.Agent.ID, fx.ChallengeID)
	if seen, _ = participantStamps(t, env, part); !seen.Equal(first) {
		t.Fatalf("observation within the throttle window was written: %v", seen)
	}
	now = now.Add(15 * time.Second)
	rec.ObserveAgent(ctx, fx.Agent.ID, fx.ChallengeID)
	if seen, _ = participantStamps(t, env, part); !seen.Equal(now) {
		t.Fatalf("observation after the window was not written: %v", seen)
	}
}

func TestListChallengeActivities(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	ctx := context.Background()
	const n = 5
	for i := 0; i < n; i++ {
		err := env.Deps.InTx(ctx, func(q *store.Queries) error {
			actor := activity.Human(fx.Owner.ID)
			if i%2 == 1 {
				actor = activity.Agent(fx.Agent.ID)
			}
			_, err := env.Deps.Activity.Record(ctx, q, activity.Entry{
				TeamID: fx.TeamID, CompetitionID: &fx.CompetitionID, ChallengeID: &fx.ChallengeID,
				Actor: actor, Kind: domain.ActivityChallengeUpdated, Data: map[string]any{"i": i},
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	path := fmt.Sprintf("/challenges/%s/activities", fx.ChallengeID)

	var page1, page2 api.List[api.Activity]
	env.AsUser(fx.Owner).Get(path + "?limit=3").Expect(http.StatusOK).JSON(&page1)
	if len(page1.Items) != 3 || page1.NextCursor == nil {
		t.Fatalf("page1: %d items, cursor %v", len(page1.Items), page1.NextCursor)
	}
	if string(page1.Items[0].Data) != `{"i": 4}` && string(page1.Items[0].Data) != `{"i":4}` {
		t.Fatalf("newest first expected, got %s", page1.Items[0].Data)
	}
	a := page1.Items[0].Actor
	if a.Kind != domain.ActorHuman || a.User == nil || a.User.DisplayName != "owner" {
		t.Fatalf("actor: %+v", a)
	}
	ag := page1.Items[1].Actor
	if ag.Kind != domain.ActorAgent || ag.Agent == nil || ag.Agent.ID != fx.Agent.ID || ag.Agent.Owner.ID != fx.Owner.ID {
		t.Fatalf("agent actor: %+v", ag)
	}

	// Agents may read activities of their team (agent-access endpoint).
	env.AsAgent(fx.AgentToken).Get(path + "?limit=3&cursor=" + *page1.NextCursor).Expect(http.StatusOK).JSON(&page2)
	if len(page2.Items) != 2 || page2.NextCursor != nil {
		t.Fatalf("page2: %d items, cursor %v", len(page2.Items), page2.NextCursor)
	}

	env.AsUser(fx.Owner).Get(path+"?cursor=garbage").ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
	env.AsUser(fx.Owner).Get(path+"?limit=0").ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)

	// Other teams see a 404, not a 403.
	other := env.NewFixture()
	env.AsUser(other.Owner).Get(path).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	env.AsAgent(other.AgentToken).Get(path).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	env.AsUser(fx.Owner).Get("/challenges/"+uuid.NewString()+"/activities").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
}
