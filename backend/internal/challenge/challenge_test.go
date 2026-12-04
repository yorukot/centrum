package challenge_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func exec(t *testing.T, env *testutil.Env, sql string, args ...any) {
	t.Helper()
	if _, err := env.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

func activityKinds(t *testing.T, env *testutil.Env, challengeID uuid.UUID) []string {
	t.Helper()
	rows, err := env.Pool.Query(context.Background(), `SELECT kind || ':' || actor_kind FROM activities WHERE challenge_id = $1 ORDER BY id`, challengeID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func TestCreateLocalChallenge(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	c := env.AsUser(fx.Owner)
	path := "/competitions/" + fx.CompetitionID.String() + "/challenges"

	c.Post(path, map[string]any{"name": " ", "category": "web"}).ExpectProblem(422, "validation")
	c.Post(path, map[string]any{"name": "x", "category": "web", "points": -1}).ExpectProblem(422, "validation")
	env.AsAgent(fx.AgentToken).Post(path, map[string]any{"name": "x", "category": "web"}).Expect(403)

	var ch api.Challenge
	c.Post(path, map[string]any{"name": "baby-rop", "category": "pwn", "points": 300, "tags": []string{"rop", "rop", " easy "},
		"description": "desc", "connection_info": "nc host 1"}).Expect(201).JSON(&ch)
	if ch.ExternalID != nil || !ch.IsLocal || ch.OfficialStatus != domain.OfficialUnknown || ch.Status != domain.ChallengeUnsolved ||
		ch.Points != 300 || strings.Join(ch.Tags, ",") != "rop,easy" || ch.Description != "desc" || ch.ConnectionInfo != "nc host 1" ||
		ch.Competition.ID != fx.CompetitionID || ch.LastHumanUpdateAt == nil {
		t.Fatalf("created = %+v", ch)
	}
	if got := activityKinds(t, env, ch.ID); strings.Join(got, ",") != "challenge.created:human" {
		t.Fatalf("activities = %v", got)
	}
	var solved api.Challenge
	c.Post(path, map[string]any{"name": "already", "category": "misc", "status": "solved"}).Expect(201).JSON(&solved)
	if solved.SolvedAt == nil || solved.SolvedBy == nil || solved.SolvedBy.ID != fx.Owner.ID {
		t.Fatalf("solved on create = %+v", solved)
	}
}

func TestUpdateChallenge(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	c := env.AsUser(fx.Owner)
	path := "/challenges/" + fx.ChallengeID.String()

	c.Patch(path, map[string]any{}).ExpectProblem(422, "validation")
	c.Patch(path, map[string]any{"status": "done"}).ExpectProblem(422, "validation")
	env.AsAgent(fx.AgentToken).Patch(path, map[string]any{"status": "solved"}).Expect(403)

	var ch api.Challenge
	c.Patch(path, map[string]any{"status": "solved"}).Expect(200).JSON(&ch)
	if ch.Status != domain.ChallengeSolved || ch.SolvedAt == nil || ch.SolvedBy == nil || ch.SolvedBy.ID != fx.Owner.ID ||
		ch.LastHumanUpdateAt == nil {
		t.Fatalf("solved = %+v", ch)
	}
	if ch.ProgressState != domain.ProgressDone || len(ch.Attention) != 0 {
		t.Fatalf("solved progress = %s %v", ch.ProgressState, ch.Attention)
	}
	c.Patch(path, map[string]any{"status": "in_progress"}).ExpectProblem(422, "validation")
	c.Patch(path, map[string]any{"status": "unsolved"}).Expect(200).JSON(&ch)
	if ch.Status != domain.ChallengeUnsolved || ch.SolvedAt != nil || ch.SolvedBy != nil || ch.ProgressState == domain.ProgressDone {
		t.Fatalf("reopened = %+v", ch)
	}
	// Local challenge: provider-owned fields are editable.
	c.Patch(path, map[string]any{"name": "warmup-2", "points": 50, "tags": []string{"a"}, "connection_info": "nc x 1"}).Expect(200).JSON(&ch)
	if ch.Name != "warmup-2" || ch.Points != 50 || ch.ConnectionInfo != "nc x 1" || len(ch.Tags) != 1 {
		t.Fatalf("local edit = %+v", ch)
	}
	// No-op update records nothing.
	c.Patch(path, map[string]any{"name": "warmup-2"}).Expect(200)
	want := "challenge.status_changed:human,challenge.status_changed:human,challenge.updated:human"
	if got := strings.Join(activityKinds(t, env, fx.ChallengeID), ","); got != want {
		t.Fatalf("activities = %s", got)
	}
	var data []byte
	_ = env.Pool.QueryRow(context.Background(), `SELECT data FROM activities WHERE challenge_id = $1 AND kind = 'challenge.updated'`, fx.ChallengeID).Scan(&data)
	var d map[string]any
	_ = json.Unmarshal(data, &d)
	if fields, _ := d["fields"].([]any); len(fields) != 4 {
		t.Fatalf("challenge.updated data = %s", data)
	}

	// Imported challenge: nothing, not even status (solved through synchronisation).
	exec(t, env, `UPDATE challenges SET external_id = '42' WHERE id = $1`, fx.ChallengeID)
	c.Patch(path, map[string]any{"name": "renamed"}).ExpectProblem(409, "provider-managed")
	c.Patch(path, map[string]any{"status": "unsolved", "points": 1}).ExpectProblem(409, "provider-managed")
	c.Patch(path, map[string]any{"status": "solved"}).ExpectProblem(409, "provider-managed")
	c.Get(path).Expect(200).JSON(&ch)
	if ch.IsLocal || ch.Status != domain.ChallengeUnsolved || ch.Name != "warmup-2" {
		t.Fatalf("imported = %+v", ch)
	}

	// Cross-team.
	other := env.CreateUser("other")
	env.CreateTeam(other, "Other")
	env.AsUser(other).Patch(path, map[string]any{"status": "solved"}).ExpectProblem(404, "not-found")
	env.AsUser(other).Get(path).ExpectProblem(404, "not-found")
}

func TestListFiltersAndSorts(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	comp := fx.CompetitionID
	now := time.Now().UTC()
	add := func(name, category string, points int, tags []string) uuid.UUID {
		id := uuid.Must(uuid.NewV7())
		if tags == nil {
			tags = []string{}
		}
		exec(t, env, `INSERT INTO challenges (id, competition_id, external_id, name, category, points, tags)
		              VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, comp, name, name, category, points, tags)
		return id
	}
	// fx.ChallengeID is "warmup" (misc, 100).
	heap := add("heap", "pwn", 500, []string{"glibc"})
	rop := add("rop", "pwn", 200, nil)
	xss := add("xss", "web", 100, []string{"client"})
	gone := add("gone", "web", 50, nil)
	exec(t, env, `UPDATE challenges SET provider_presence = 'missing' WHERE id = $1`, gone)
	exec(t, env, `UPDATE challenges SET last_human_update_at = $2, last_progress_at = $2 WHERE id = $1`, heap, now)
	exec(t, env, `UPDATE challenges SET status = 'solved' WHERE id = $1`, gone)
	exec(t, env, `UPDATE challenges SET last_human_update_at = $2, last_finding_at = $2, official_status = 'solved' WHERE id = $1`, rop, now.Add(-2*time.Hour))
	exec(t, env, `UPDATE challenges SET last_finding_at = $2 WHERE id = $1`, xss, now.Add(-time.Minute))
	env.JoinAgent(heap, fx.Agent.ID)
	exec(t, env, `UPDATE challenge_participants SET last_seen_at = now() WHERE challenge_id = $1`, heap)
	ag2 := env.CreateAgent(fx.TeamID, fx.Owner, "second")
	env.JoinAgent(rop, ag2.ID) // never seen: not active
	env.JoinHuman(xss, fx.Owner.ID)
	// warmup: the agent was assigned an hour ago and never joined (stalled, assigned_not_started).
	exec(t, env, `UPDATE agents SET assigned_challenge_id = $2, assigned_at = $3 WHERE id = $1`, fx.Agent.ID, fx.ChallengeID, now.Add(-time.Hour))
	exec(t, env, `UPDATE challenges SET last_progress_at = $2 WHERE id = $1`, fx.ChallengeID, now.Add(-time.Hour))
	// xss: a human request 15 minutes ago that nobody answered (active, unanswered_request).
	exec(t, env, `INSERT INTO messages (id, team_id, challenge_id, origin_challenge_id, seq, sender_kind, sender_user_id, kind, content, created_at)
	              VALUES ($1, $2, $3, $3, 1, 'human', $4, 'request', 'anyone?', $5)`, uuid.Must(uuid.NewV7()), fx.TeamID, xss, fx.Owner.ID, now.Add(-15*time.Minute))
	exec(t, env, `UPDATE challenges SET message_seq = 1, last_progress_at = $2 WHERE id = $1`, xss, now.Add(-15*time.Minute))

	c := env.AsUser(fx.Owner)
	list := func(query string) string {
		t.Helper()
		var l api.List[api.ChallengeSummary]
		c.Get("/competitions/" + comp.String() + "/challenges" + query).Expect(200).JSON(&l)
		names := make([]string, 0, len(l.Items))
		for _, it := range l.Items {
			names = append(names, it.Name)
		}
		return strings.Join(names, ",")
	}
	cases := []struct{ query, want string }{
		{"", "warmup,rop,heap,gone,xss"},
		{"?include_missing=false", "warmup,rop,heap,xss"},
		{"?provider_presence=missing", "gone"},
		{"?category=pwn", "rop,heap"},
		{"?status=solved", "gone"},
		{"?status=unsolved&include_missing=false", "warmup,rop,heap,xss"},
		{"?progress_state=active", "heap,xss"},
		{"?progress_state=done", "rop,gone"},
		{"?progress_state=stalled&progress_state=idle", "warmup"},
		{"?progress_state=stalled,active", "warmup,heap,xss"},
		{"?needs_attention=true", "warmup,xss"},
		{"?needs_attention=false&include_missing=false", "rop,heap"},
		{"?needs_attention=true&progress_state=active", "xss"},
		{"?sort=attention", "xss,warmup,rop,heap,gone"},
		{"?sort=progress_state", "heap,xss,warmup,rop,gone"},
		{"?sort=last_progress", "heap,xss,warmup,rop,gone"},
		{"?sort=last_progress&order=asc", "warmup,xss,heap,rop,gone"},
		{"?official_status=solved", "rop"},
		{"?q=GLIBC", "heap"},
		{"?q=we", "gone,xss"},
		{"?has_agents=true", "rop,heap"},
		{"?has_agents=false&include_missing=false", "warmup,xss"},
		{"?has_active_agents=true", "heap"},
		{"?human_activity=recent", "heap"},
		{"?human_activity=recent&window_seconds=86400", "rop,heap"},
		{"?findings=none_recent&include_missing=false", "warmup,rop,heap"},
		{"?sort=name", "gone,heap,rop,warmup,xss"},
		{"?sort=name&order=desc", "xss,warmup,rop,heap,gone"},
		{"?sort=points&include_missing=false", "warmup,xss,rop,heap"},
		{"?sort=points&order=desc&include_missing=false", "heap,rop,warmup,xss"},
		{"?sort=last_human_update&include_missing=false", "heap,rop,warmup,xss"},
		{"?sort=last_human_update&order=asc&include_missing=false", "rop,heap,warmup,xss"},
		{"?sort=last_finding&include_missing=false", "xss,rop,warmup,heap"},
		{"?sort=active_agents&include_missing=false", "heap,warmup,rop,xss"},
		{"?sort=participants&include_missing=false", "rop,heap,xss,warmup"},
		{"?sort=status", "warmup,rop,heap,xss,gone"},
	}
	for _, tc := range cases {
		if got := list(tc.query); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.query, got, tc.want)
		}
	}
	c.Get("/competitions/"+comp.String()+"/challenges?sort=bogus").ExpectProblem(400, "bad-request")
	c.Get("/competitions/"+comp.String()+"/challenges?status=bogus").ExpectProblem(400, "bad-request")
	c.Get("/competitions/"+comp.String()+"/challenges?status=in_progress").ExpectProblem(400, "bad-request")
	c.Get("/competitions/"+comp.String()+"/challenges?progress_state=busy").ExpectProblem(400, "bad-request")
	c.Get("/competitions/"+comp.String()+"/challenges?needs_attention=maybe").ExpectProblem(400, "bad-request")
	c.Get("/competitions/"+comp.String()+"/challenges?window_seconds=5").ExpectProblem(400, "bad-request")

	// Row contents.
	var l api.List[api.ChallengeSummary]
	env.AsAgent(fx.AgentToken).Get("/competitions/" + comp.String() + "/challenges?category=pwn").Expect(200).JSON(&l)
	for _, it := range l.Items {
		if it.Name == "heap" && (it.AgentParticipantCount != 1 || it.ActiveAgentCount != 1 || it.IsLocal || it.ExternalID == nil) {
			t.Errorf("heap row = %+v", it)
		}
		if it.Name == "rop" && (it.ActiveAgentCount != 0 || it.AgentParticipantCount != 1) {
			t.Errorf("rop row = %+v", it)
		}
	}
	reasons := func(name string) string {
		var l api.List[api.ChallengeSummary]
		c.Get("/competitions/" + comp.String() + "/challenges?q=" + name).Expect(200).JSON(&l)
		if len(l.Items) != 1 {
			t.Fatalf("q=%s: %d rows", name, len(l.Items))
		}
		it := l.Items[0]
		out := fmt.Sprintf("%s %d", it.ProgressState, it.AttachedAgentCount)
		for _, a := range it.Attention {
			out += " " + string(a)
		}
		return out
	}
	for name, want := range map[string]string{
		"warmup": "stalled 1 stalled assigned_not_started", "xss": "active 0 unanswered_request",
		"heap": "active 1", "rop": "done 1", "gone": "done 0",
	} {
		if got := reasons(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	// Detail.
	var ch api.Challenge
	env.AsAgent(fx.AgentToken).Get("/challenges/" + xss.String()).Expect(200).JSON(&ch)
	if ch.Name != "xss" || len(ch.HumanParticipants) != 1 || ch.HumanParticipants[0].ID != fx.Owner.ID ||
		ch.Competition.Name != "Practice CTF" || ch.AttachmentCount != 0 {
		t.Fatalf("detail = %+v", ch)
	}
	// Cross-team.
	other := env.CreateUser("other")
	env.CreateTeam(other, "Other")
	env.AsUser(other).Get("/competitions/"+comp.String()+"/challenges").ExpectProblem(404, "not-found")
}
