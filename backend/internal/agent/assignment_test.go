package agent_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// assignmentActivities lists "kind reason/previous" of the agent.* activities of a challenge, oldest first.
func assignmentActivities(t *testing.T, env *testutil.Env, challengeID uuid.UUID) []string {
	t.Helper()
	rows, err := env.Pool.Query(context.Background(),
		`SELECT kind, data FROM activities WHERE challenge_id = $1 AND kind LIKE 'agent.%' ORDER BY id`, challengeID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind string
		var data map[string]any
		if err := rows.Scan(&kind, &data); err != nil {
			t.Fatal(err)
		}
		if r, ok := data["reason"].(string); ok {
			kind += " " + r
		}
		out = append(out, kind)
	}
	return out
}

func lastProgress(t *testing.T, env *testutil.Env, challengeID uuid.UUID) *time.Time {
	t.Helper()
	var at *time.Time
	if err := env.Pool.QueryRow(context.Background(), `SELECT last_progress_at FROM challenges WHERE id = $1`, challengeID).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestAssignment(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	member := env.CreateUser("member")
	env.AddMember(fx.TeamID, member, domain.RoleMember)
	outsider := env.CreateUser("outsider")
	otherTeam := env.CreateTeam(outsider, "Other")
	foreign := env.CreateChallenge(env.CreateCompetition(otherTeam, "Other CTF"), "theirs", "web")
	a := fx.ChallengeID
	b := env.CreateChallenge(fx.CompetitionID, "b", "pwn")
	path := agentPath(fx.Agent.ID, "/assignment")
	owner, mem, agent := env.AsUser(fx.Owner), env.AsUser(member), env.AsAgent(fx.AgentToken)

	sub := env.Deps.Broker.Subscribe(fx.TeamID)
	defer sub.Close()
	nextAssigned := func() (realtime.Event, api.AgentAssignedData) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case ev := <-sub.Events():
				if ev.Type == realtime.TypeAgentAssigned {
					return ev, ev.Data.(api.AgentAssignedData)
				}
			case <-deadline:
				t.Fatal("no agent.assigned event")
			}
		}
	}

	// Permissions and validation.
	agent.Put(path, map[string]any{"challenge_id": a}).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	agent.Delete(path).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	env.AsUser(outsider).Put(path, map[string]any{"challenge_id": foreign}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	owner.Put(path, map[string]any{"challenge_id": foreign}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	owner.Put(path, map[string]any{"challenge_id": uuid.Must(uuid.NewV7())}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	owner.Put(path, map[string]any{}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	// Any team member assigns (not only the owner of the agent).
	before := time.Now().Add(-time.Second)
	var ag api.Agent
	mem.Put(path, map[string]any{"challenge_id": a}).Expect(http.StatusOK).JSON(&ag)
	as := ag.Assignment
	if as == nil || as.ChallengeID != a || as.ChallengeName != "warmup" || as.CompetitionID != fx.CompetitionID ||
		as.CompetitionName != "Practice CTF" || as.AssignedBy == nil || as.AssignedBy.ID != member.ID || as.AssignedAt.Before(before) {
		t.Fatalf("assignment = %+v", as)
	}
	if ev, d := nextAssigned(); d.AgentID != fx.Agent.ID || d.ChallengeID == nil || *d.ChallengeID != a || d.PreviousChallengeID != nil ||
		ev.ChallengeID == nil || *ev.ChallengeID != a || ev.CompetitionID == nil || *ev.CompetitionID != fx.CompetitionID {
		t.Fatalf("event = %+v %+v", ev, d)
	}
	if lp := lastProgress(t, env, a); lp == nil || lp.Before(before) {
		t.Fatalf("assignment is meaningful progress: %v", lp)
	}
	// The agent sees it in GET /me; the agent detail, list and challenge detail show it.
	var me api.Me
	agent.Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Agent == nil || me.Agent.Assignment == nil || me.Agent.Assignment.ChallengeID != a {
		t.Fatalf("me = %+v", me.Agent)
	}
	var list api.List[api.Agent]
	owner.Get("/agents").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].Assignment == nil || list.Items[0].Assignment.ChallengeID != a {
		t.Fatalf("list = %+v", list.Items)
	}
	var ch api.Challenge
	owner.Get("/challenges/" + a.String()).Expect(http.StatusOK).JSON(&ch)
	if len(ch.AssignedAgents) != 1 || ch.AssignedAgents[0].ID != fx.Agent.ID || ch.AttachedAgentCount != 1 ||
		ch.ProgressState != domain.ProgressActive {
		t.Fatalf("challenge = %+v", ch)
	}
	// Humans' GET /me is unchanged.
	var hme api.Me
	owner.Get("/me").Expect(http.StatusOK).JSON(&hme)
	if hme.Agent != nil || hme.User == nil {
		t.Fatalf("human me = %+v", hme)
	}

	// Same target again: nothing happens.
	owner.Put(path, map[string]any{"challenge_id": a}).Expect(http.StatusOK)
	// Reassignment: agent.unassigned (reassigned) on a, agent.assigned on b.
	owner.Put(path, map[string]any{"challenge_id": b}).Expect(http.StatusOK).JSON(&ag)
	if ag.Assignment == nil || ag.Assignment.ChallengeID != b || ag.Assignment.AssignedBy.ID != fx.Owner.ID {
		t.Fatalf("reassigned = %+v", ag.Assignment)
	}
	if _, d := nextAssigned(); *d.ChallengeID != b || d.PreviousChallengeID == nil || *d.PreviousChallengeID != a {
		t.Fatalf("reassign event = %+v", d)
	}
	if got := strings.Join(assignmentActivities(t, env, a), ","); got != "agent.assigned,agent.unassigned reassigned" {
		t.Fatalf("activities on a = %s", got)
	}
	if got := strings.Join(assignmentActivities(t, env, b), ","); got != "agent.assigned" {
		t.Fatalf("activities on b = %s", got)
	}

	// A merged target resolves to its workspace primary.
	c := env.CreateChallenge(fx.CompetitionID, "c", "pwn")
	owner.Post("/challenges/"+c.String()+"/merge", map[string]any{"into_challenge_id": a}).Expect(http.StatusOK)
	owner.Put(path, map[string]any{"challenge_id": c}).Expect(http.StatusOK).JSON(&ag)
	if ag.Assignment == nil || ag.Assignment.ChallengeID != a || ag.Assignment.ChallengeName != "warmup" {
		t.Fatalf("merged target = %+v", ag.Assignment)
	}
	nextAssigned()

	// Unassign (idempotent).
	owner.Delete(path).Expect(http.StatusNoContent)
	if _, d := nextAssigned(); d.ChallengeID != nil || d.PreviousChallengeID == nil || *d.PreviousChallengeID != a {
		t.Fatalf("unassign event = %+v", d)
	}
	owner.Delete(path).Expect(http.StatusNoContent)
	agent.Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Agent.Assignment != nil {
		t.Fatalf("me after unassign = %+v", me.Agent.Assignment)
	}
	if got := assignmentActivities(t, env, a); got[len(got)-1] != "agent.unassigned unassigned" {
		t.Fatalf("activities on a = %v", got)
	}

	// Archiving clears it (agent.unassigned archived); archived agents cannot be assigned.
	owner.Put(path, map[string]any{"challenge_id": b}).Expect(http.StatusOK)
	nextAssigned()
	owner.Patch(agentPath(fx.Agent.ID, ""), map[string]any{"archived": true}).Expect(http.StatusOK).JSON(&ag)
	if ag.Assignment != nil || ag.ArchivedAt == nil {
		t.Fatalf("archived = %+v", ag)
	}
	if _, d := nextAssigned(); d.ChallengeID != nil || *d.PreviousChallengeID != b {
		t.Fatalf("archive event = %+v", d)
	}
	if got := assignmentActivities(t, env, b); got[len(got)-1] != "agent.unassigned archived" {
		t.Fatalf("activities on b = %v", got)
	}
	owner.Put(path, map[string]any{"challenge_id": b}).ExpectProblem(http.StatusConflict, httpapi.ProblemConflict)
	owner.Get("/challenges/" + b.String()).Expect(http.StatusOK).JSON(&ch)
	if len(ch.AssignedAgents) != 0 {
		t.Fatalf("archived agent still listed: %+v", ch.AssignedAgents)
	}
}

func TestCreateAgentWithAssignment(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	outsider := env.CreateUser("outsider")
	foreign := env.CreateChallenge(env.CreateCompetition(env.CreateTeam(outsider, "Other"), "Other CTF"), "theirs", "web")

	owner.Post("/agents", map[string]any{"name": "nope", "assign_challenge_id": foreign}).
		ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	var list api.List[api.Agent]
	owner.Get("/agents").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 {
		t.Fatalf("agent created despite the invalid assignment: %d agents", len(list.Items))
	}

	sub := env.Deps.Broker.Subscribe(fx.TeamID)
	defer sub.Close()
	var ag api.Agent
	owner.Post("/agents", map[string]any{"name": "solver", "assign_challenge_id": fx.ChallengeID}).Expect(http.StatusCreated).JSON(&ag)
	if ag.Assignment == nil || ag.Assignment.ChallengeID != fx.ChallengeID || ag.Assignment.AssignedBy.ID != fx.Owner.ID {
		t.Fatalf("created = %+v", ag)
	}
	deadline := time.After(2 * time.Second)
	for got := false; !got; {
		select {
		case ev := <-sub.Events():
			if ev.Type == realtime.TypeAgentAssigned && ev.Data.(api.AgentAssignedData).AgentID == ag.ID {
				got = true
			}
		case <-deadline:
			t.Fatal("no agent.assigned event")
		}
	}
	if got := assignmentActivities(t, env, fx.ChallengeID); len(got) != 1 || got[0] != "agent.assigned" {
		t.Fatalf("activities = %v", got)
	}
	// Name clashes still answer 409 and leave nothing behind.
	owner.Post("/agents", map[string]any{"name": "solver", "assign_challenge_id": fx.ChallengeID}).
		ExpectProblem(http.StatusConflict, httpapi.ProblemNameTaken)
	if got := assignmentActivities(t, env, fx.ChallengeID); len(got) != 1 {
		t.Fatalf("activities after clash = %v", got)
	}
	// Without assignment.
	owner.Post("/agents", map[string]any{"name": "free"}).Expect(http.StatusCreated).JSON(&ag)
	if ag.Assignment != nil {
		t.Fatalf("unassigned agent = %+v", ag.Assignment)
	}
	raw, _ := json.Marshal(ag)
	if !strings.Contains(string(raw), `"assignment":null`) {
		t.Fatalf("assignment must be present (null): %s", raw)
	}
}

func TestAgentsMd(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	var md api.AgentsMd
	owner.Get(agentPath(fx.Agent.ID, "/agents-md")).Expect(http.StatusOK).JSON(&md)
	if md.Filename != "AGENTS.md" {
		t.Fatalf("filename %q", md.Filename)
	}
	for _, want := range []string{"http://centrum.test/api/v1", fx.Agent.ID.String(), fx.Agent.Name, "centrum.env", "none yet",
		"No credentials in this copy. Ask your user to create a new token for this agent"} {
		if !strings.Contains(md.Content, want) {
			t.Errorf("AGENTS.md lacks %q", want)
		}
	}
	// The fixture token has no stored copy: no credentials.
	if md.IncludesCredentials || md.EnvFile != nil || strings.Contains(md.Content, "ctm_") || strings.Contains(md.Content, fx.AgentToken) ||
		strings.Contains(md.Content, "cat > centrum.env") {
		t.Error("GET agents-md contains a token or the setup commands")
	}
	owner.Put(agentPath(fx.Agent.ID, "/assignment"), map[string]any{"challenge_id": fx.ChallengeID}).Expect(http.StatusOK)
	owner.Get(agentPath(fx.Agent.ID, "/agents-md")).Expect(http.StatusOK).JSON(&md)
	if !strings.Contains(md.Content, "**warmup** in Practice CTF") || strings.Contains(md.Content, "none yet") {
		t.Errorf("AGENTS.md with assignment:\n%s", md.Content)
	}
}

func TestCentrumCLI(t *testing.T) {
	env := testutil.New(t)
	res := env.Anonymous().Get("/cli/centrum").Expect(http.StatusOK)
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/x-shellscript") {
		t.Fatalf("content type %q", ct)
	}
	if !strings.HasPrefix(string(res.Body), "#!/usr/bin/env bash") || !strings.Contains(string(res.Body), "/me/checkin") {
		t.Fatalf("script:\n%.200s", res.Body)
	}
}
