package supervisor_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// setup is a team with a supervisor created through POST /supervisors with
// two workers on the fixture's challenge, and one more added on a second
// challenge.
type setup struct {
	env      *testutil.Env
	fx       testutil.Fixture
	second   uuid.UUID
	created  api.SupervisorCreated
	sup      *testutil.Client // the supervisor's token
	owner    *testutil.Client
	workerOf map[string]api.Agent
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	env := testutil.New(t)
	fx := env.NewFixture()
	s := &setup{env: env, fx: fx, owner: env.AsUser(fx.Owner), workerOf: map[string]api.Agent{}}
	s.second = env.CreateChallenge(fx.CompetitionID, "Heap 1", "pwn")
	s.owner.Post("/supervisors", map[string]any{
		"team_id": fx.TeamID, "name": "overseer", "harness": "claude-code", "challenge_ids": []uuid.UUID{fx.ChallengeID},
		"workers": []map[string]any{{"harness": "claude-code", "model": "opus", "count": 2, "name_prefix": "claude"}},
	}).Expect(http.StatusCreated).JSON(&s.created)
	var added api.List[api.Agent]
	s.owner.Post("/supervisors/"+s.created.Supervisor.ID.String()+"/workers", map[string]any{"challenge_id": s.second}).
		Expect(http.StatusCreated).JSON(&added)
	s.sup = env.AsAgent(s.created.Token.Secret)
	for _, w := range append(s.created.Workers, added.Items...) {
		s.workerOf[w.Name] = w
	}
	return s
}

func TestCreateSupervisor(t *testing.T) {
	s := newSetup(t)
	c := s.created
	if c.Supervisor.Kind != domain.AgentSupervisor || c.Supervisor.Assignment != nil || c.Supervisor.Fleet == nil ||
		c.Supervisor.Fleet.WorkerCount != 2 || c.Supervisor.SupervisorID != nil {
		t.Fatalf("supervisor: %+v", c.Supervisor)
	}
	if n := strings.Count(c.Token.AgentsMd, c.Token.Secret); n != 1 || !strings.Contains(c.Token.AgentsMd, "./centrum fleet checkin") {
		t.Fatalf("the supervisor's AGENTS.md holds the token %d times or is not the supervisor manual", n)
	}
	if c.Token.DefaultPrompt != nil {
		t.Fatal("a supervisor got a default prompt")
	}
	names := []string{}
	for _, w := range c.Workers {
		names = append(names, w.Name)
		if w.Kind != domain.AgentWorker || w.SupervisorID == nil || *w.SupervisorID != c.Supervisor.ID ||
			w.Assignment == nil || w.Assignment.AssignedBy == nil || w.Owner.ID != s.fx.Owner.ID ||
			deref(w.Harness) != "claude-code" || deref(w.Model) != "opus" || w.ActiveTokenCount != 1 || w.Fleet != nil {
			t.Fatalf("worker: %+v", w)
		}
	}
	if strings.Join(names, ",") != "claude-1,claude-2" || c.Workers[0].Assignment.ChallengeID != s.fx.ChallengeID {
		t.Fatalf("names: %v", names)
	}
	var list api.List[api.Agent]
	s.owner.Get("/agents?supervisor_id=" + c.Supervisor.ID.String()).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 3 {
		t.Fatalf("supervisor_id filter: %d agents", len(list.Items))
	}

	var me api.Me
	s.sup.Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Agent == nil || me.Agent.Kind != domain.AgentSupervisor || me.Agent.Fleet == nil || me.Agent.Fleet.WorkerCount != 3 {
		t.Fatalf("GET /me as the supervisor: %+v", me.Agent)
	}

	// The supervisor's own AGENTS.md never ends with the owner's default prompt.
	s.owner.Post("/prompts", map[string]any{"team_id": s.fx.TeamID, "title": "Style", "content": "Solve it fast.", "is_default": true}).
		Expect(http.StatusCreated)
	var md api.AgentsMd
	s.owner.Get("/agents/" + c.Supervisor.ID.String() + "/agents-md").Expect(http.StatusOK).JSON(&md)
	if md.DefaultPrompt != nil || strings.Contains(md.Content, "Solve it fast.") || !md.IncludesCredentials {
		t.Fatalf("supervisor agents-md: default_prompt %v, includes_credentials %v", md.DefaultPrompt, md.IncludesCredentials)
	}
	s.owner.Get("/agents/" + c.Workers[0].ID.String() + "/agents-md").Expect(http.StatusOK).JSON(&md)
	if md.DefaultPrompt == nil || !strings.Contains(md.Content, "Solve it fast.") {
		t.Fatal("a worker's AGENTS.md lacks the owner's default prompt")
	}

	// Supervisors are never assigned.
	s.owner.Put("/agents/"+c.Supervisor.ID.String()+"/assignment", map[string]any{"challenge_id": s.fx.ChallengeID}).
		ExpectProblem(http.StatusConflict, httpapi.ProblemConflict)

	// Mixed groups: every challenge gets every group, challenge by challenge;
	// a group that shares a prefix goes on numbering (claude-1 to 3 are taken).
	var mixed api.SupervisorCreated
	s.owner.Post("/supervisors", map[string]any{
		"team_id": s.fx.TeamID, "name": "mixed", "challenge_ids": []uuid.UUID{s.fx.ChallengeID, s.second},
		"workers": []map[string]any{
			{"harness": "claude-code", "model": "opus (max)", "count": 1, "name_prefix": "claude"},
			{"harness": "codex", "model": "gpt-5.6-sol", "count": 2, "name_prefix": "codex"},
			{"harness": "claude-code", "model": "sonnet", "count": 1, "name_prefix": "claude"},
		},
	}).Expect(http.StatusCreated).JSON(&mixed)
	var got []string
	for _, w := range mixed.Workers {
		ch := "first"
		if w.Assignment.ChallengeID == s.second {
			ch = "second"
		}
		got = append(got, w.Name+" "+deref(w.Harness)+" "+deref(w.Model)+" "+ch)
	}
	want := []string{
		"claude-4 claude-code opus (max) first", "codex-1 codex gpt-5.6-sol first", "codex-2 codex gpt-5.6-sol first",
		"claude-5 claude-code sonnet first",
		"claude-6 claude-code opus (max) second", "codex-3 codex gpt-5.6-sol second", "codex-4 codex gpt-5.6-sol second",
		"claude-7 claude-code sonnet second",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("mixed workers:\n%s", strings.Join(got, "\n"))
	}
}

func TestCreateSupervisorErrors(t *testing.T) {
	s := newSetup(t)
	body := func(name string, count int, challenges ...uuid.UUID) map[string]any {
		return map[string]any{"team_id": s.fx.TeamID, "name": name, "challenge_ids": append([]uuid.UUID{}, challenges...),
			"workers": []map[string]any{{"count": count, "name_prefix": "w"}}}
	}
	s.owner.Post("/supervisors", body("overseer", 1)).ExpectProblem(http.StatusConflict, httpapi.ProblemNameTaken)
	s.owner.Post("/supervisors", body("x", 1, uuid.New())).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	s.owner.Post("/supervisors", body("x", 51, s.fx.ChallengeID)).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	s.owner.Post("/supervisors", body("x", 1, s.fx.ChallengeID, s.fx.ChallengeID)).
		ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	s.owner.Post("/supervisors", body("x", 30, s.fx.ChallengeID, s.second)).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemFleetFull)
	bad := body("x", 1)
	bad["workers"] = []map[string]any{{"count": 1, "name_prefix": "../x"}}
	s.owner.Post("/supervisors", bad).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	bad["workers"] = []map[string]any{}
	bad["challenge_ids"] = []uuid.UUID{s.fx.ChallengeID}
	s.owner.Post("/supervisors", bad).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	// No challenges: a supervisor without workers.
	var c api.SupervisorCreated
	s.owner.Post("/supervisors", body("empty", 1)).Expect(http.StatusCreated).JSON(&c)
	if len(c.Workers) != 0 || c.Supervisor.Fleet == nil || c.Supervisor.Fleet.WorkerCount != 0 {
		t.Fatalf("empty supervisor: %+v", c)
	}
}

func TestAddWorkers(t *testing.T) {
	s := newSetup(t)
	supPath := "/supervisors/" + s.created.Supervisor.ID.String()
	admin := s.env.CreateUser("admin")
	s.env.AddMember(s.fx.TeamID, admin, domain.RoleAdmin)
	s.env.AsUser(admin).Post(supPath+"/workers", map[string]any{"challenge_id": s.fx.ChallengeID}).
		ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	s.owner.Post("/supervisors/"+s.fx.Agent.ID.String()+"/workers", map[string]any{"challenge_id": s.fx.ChallengeID}).
		ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)

	// Defaults come from the newest worker; any number per challenge.
	var added api.List[api.Agent]
	s.owner.Post(supPath+"/workers", map[string]any{"challenge_id": s.fx.ChallengeID, "count": 9}).
		Expect(http.StatusCreated).JSON(&added)
	if len(added.Items) != 9 || added.Items[0].Name != "claude-4" || added.Items[8].Name != "claude-12" ||
		deref(added.Items[0].Model) != "opus" {
		t.Fatalf("added: %d, first %+v", len(added.Items), added.Items[0])
	}
	s.owner.Post(supPath+"/workers", map[string]any{"challenge_id": s.second, "name_prefix": "codex", "model": nil}).
		Expect(http.StatusCreated).JSON(&added)
	if added.Items[0].Name != "codex-1" || added.Items[0].Model != nil || deref(added.Items[0].Harness) != "claude-code" {
		t.Fatalf("explicit prefix and null model: %+v", added.Items[0])
	}

	// The cap: 13 active workers, 50 at most.
	s.owner.Post(supPath+"/workers", map[string]any{"challenge_id": s.second, "count": 38}).
		ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemFleetFull)

	// Concurrent adds cannot pass the cap together.
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- s.owner.Post(supPath+"/workers", map[string]any{"challenge_id": s.second, "count": 20}).Status
		}()
	}
	wg.Wait()
	close(codes)
	got := map[int]int{}
	for c := range codes {
		got[c]++
	}
	if got[http.StatusCreated] != 1 || got[http.StatusUnprocessableEntity] != 1 {
		t.Fatalf("concurrent adds: %v", got)
	}
}

func TestThread(t *testing.T) {
	s := newSetup(t)
	path := "/supervisors/" + s.created.Supervisor.ID.String() + "/messages"
	member := s.env.CreateUser("member")
	s.env.AddMember(s.fx.TeamID, member, domain.RoleMember)
	s.env.AsUser(member).Post(path, map[string]any{"content": "hi"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	s.owner.Post(path, map[string]any{"content": ""}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	sub := s.env.Deps.Broker.Subscribe(s.fx.TeamID)
	defer sub.Close()
	var first, replay api.SupervisorMessage
	keyed := s.owner.WithHeader("Idempotency-Key", "k1")
	keyed.Post(path, map[string]any{"content": "Add two workers on Heap 1."}).Expect(http.StatusCreated).JSON(&first)
	keyed.Post(path, map[string]any{"content": "Add two workers on Heap 1."}).Expect(http.StatusOK).JSON(&replay)
	if first.ID != replay.ID || first.Seq != 1 || first.SenderKind != "human" || first.Sender == nil {
		t.Fatalf("first %+v, replay %+v", first, replay)
	}
	select {
	case ev := <-sub.Events():
		if ev.Type != "supervisor.message.created" {
			t.Fatalf("event %s", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no supervisor.message.created")
	}

	// The supervisor gets it once, at its check-in.
	var c api.MyFleetCheckin
	s.sup.Post("/me/fleet/checkin", nil).Expect(http.StatusOK).JSON(&c)
	if len(c.Instructions) != 1 || c.Instructions[0].ID != first.ID || len(c.Events) != 0 || c.PreviousCheckinAt != nil {
		t.Fatalf("first check-in: %+v", c)
	}
	s.sup.Post("/me/fleet/checkin", nil).Expect(http.StatusOK).JSON(&c)
	if len(c.Instructions) != 0 || c.PreviousCheckinAt == nil {
		t.Fatalf("second check-in: %+v", c)
	}

	// Its report, as raw Markdown.
	var report api.SupervisorMessage
	s.sup.WithHeader("Content-Type", "text/markdown").Post("/me/fleet/messages", "Added claude-4 and claude-5.").
		Expect(http.StatusCreated).JSON(&report)
	if report.Seq != 2 || report.SenderKind != "supervisor" || report.Sender != nil {
		t.Fatalf("report: %+v", report)
	}
	// Instructions after a report still arrive.
	s.owner.Post(path, map[string]any{"content": "Stop."}).Expect(http.StatusCreated)
	s.sup.Post("/me/fleet/checkin", nil).Expect(http.StatusOK).JSON(&c)
	if len(c.Instructions) != 1 || c.Instructions[0].Seq != 3 {
		t.Fatalf("third check-in: %+v", c.Instructions)
	}

	var page api.SupervisorMessagePage
	s.env.AsUser(member).Get(path).Expect(http.StatusOK).JSON(&page)
	if len(page.Items) != 3 || page.LatestSeq != 3 || page.HasMore {
		t.Fatalf("page: %+v", page)
	}
	s.env.AsUser(member).Get(path + "?before=3&limit=1").Expect(http.StatusOK).JSON(&page)
	if len(page.Items) != 1 || page.Items[0].Seq != 2 || !page.HasMore {
		t.Fatalf("backward page: %+v", page)
	}
	s.sup.Get("/me/fleet/messages?after=1").Expect(http.StatusOK).JSON(&page)
	if len(page.Items) != 2 || page.NextCursor != 3 {
		t.Fatalf("forward page: %+v", page)
	}
	md := s.sup.WithHeader("Accept", "text/markdown").Get("/me/fleet/messages").Expect(http.StatusOK)
	if !strings.Contains(string(md.Body), "#1 · owner (user)") || !strings.Contains(string(md.Body), "#2 · you") {
		t.Fatalf("thread Markdown:\n%s", md.Body)
	}
}

func TestTokenScope(t *testing.T) {
	s := newSetup(t)
	s.sup.Get("/me/challenge").ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	s.sup.Get("/challenges/"+s.fx.ChallengeID.String()).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	s.env.AsAgent(s.fx.AgentToken).Get("/me/fleet").ExpectProblem(http.StatusForbidden, httpapi.ProblemSupervisorOnly)
	s.owner.Get("/me/fleet").ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)
}

func TestFleetSnapshotAndFiles(t *testing.T) {
	s := newSetup(t)
	// A challenge named like the first one gets "-2"; more than 8 workers
	// stay one challenge entry (the helper opens more windows).
	clash := s.env.CreateChallenge(s.fx.CompetitionID, "WARMUP!", "misc")
	s.owner.Post("/supervisors/"+s.created.Supervisor.ID.String()+"/workers",
		map[string]any{"challenge_id": s.fx.ChallengeID, "count": 8}).Expect(http.StatusCreated)
	s.owner.Post("/supervisors/"+s.created.Supervisor.ID.String()+"/workers",
		map[string]any{"challenge_id": clash}).Expect(http.StatusCreated)

	var f api.Fleet
	s.sup.Get("/me/fleet").Expect(http.StatusOK).JSON(&f)
	if f.MaxWorkersPerWindow != 8 || len(f.Workers) != 12 || len(f.Windows) != 3 {
		t.Fatalf("fleet: %d workers, %d windows", len(f.Workers), len(f.Windows))
	}
	byID := map[uuid.UUID]api.FleetWindow{}
	for _, w := range f.Windows {
		byID[w.Challenge.ID] = w
	}
	if w := byID[s.fx.ChallengeID]; w.Window != "warmup" || w.WorkerCount != 10 {
		t.Fatalf("warmup window: %+v", w)
	}
	if w := byID[clash]; w.Window != "warmup-2" {
		t.Fatalf("clashing window: %+v", w)
	}
	if w := byID[s.second]; w.Window != "heap-1" {
		t.Fatalf("heap window: %+v", w)
	}
	for _, w := range f.Workers {
		if w.Dir == nil || *w.Dir != *w.Window+"/"+w.Name {
			t.Fatalf("worker dir: %+v", w)
		}
	}
	md := s.sup.WithHeader("Accept", "text/markdown").Get("/me/fleet").Expect(http.StatusOK)
	if !strings.Contains(string(md.Body), "12 workers on 3 challenges") || !strings.Contains(string(md.Body), "- claude-1 (warmup/claude-1) · claude-code · opus: never seen") {
		t.Fatalf("fleet Markdown:\n%s", md.Body)
	}

	// The worker's files: no token in AGENTS.md, the stored one in centrum.env.
	var files api.FleetWorkerAgentsMd
	s.sup.Get("/me/fleet/workers/CLAUDE-1/agents-md").Expect(http.StatusOK).JSON(&files)
	if files.Dir != "warmup/claude-1" || strings.Contains(files.Content, "ctm_") ||
		!strings.Contains(files.Content, "A supervisor runs you") || !strings.Contains(files.EnvFile, "CENTRUM_TOKEN='ctm_") {
		t.Fatalf("files: dir %q", files.Dir)
	}
	token := between(files.EnvFile, "CENTRUM_TOKEN='", "'")
	var me api.Me
	s.env.AsAgent(token).Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Agent.Name != "claude-1" {
		t.Fatalf("the env file's token is %s's", me.Agent.Name)
	}

	// A worker without a stored token gets a new one named "supervisor".
	bare := s.env.AddWorker(testutil.Agent{ID: s.created.Supervisor.ID, TeamID: s.fx.TeamID, OwnerID: s.fx.Owner.ID}, "bare", &s.second)
	s.sup.Get("/me/fleet/workers/" + bare.ID.String() + "/agents-md").Expect(http.StatusOK).JSON(&files)
	var tokens api.List[api.AgentToken]
	s.owner.Get("/agents/" + bare.ID.String() + "/tokens").Expect(http.StatusOK).JSON(&tokens)
	if len(tokens.Items) != 1 || tokens.Items[0].Name != "supervisor" || tokens.Items[0].CreatedBy != nil {
		t.Fatalf("minted token: %+v", tokens.Items)
	}
	s.sup.Get("/me/fleet/workers/" + bare.ID.String() + "/agents-md").Expect(http.StatusOK)
	s.owner.Get("/agents/" + bare.ID.String() + "/tokens").Expect(http.StatusOK).JSON(&tokens)
	if len(tokens.Items) != 1 {
		t.Fatal("a second fetch minted another token")
	}

	// Not this supervisor's: 404.
	other := s.env.CreateSupervisor(s.fx.TeamID, s.fx.Owner, "other")
	s.env.AsAgent(s.env.CreateAgentToken(other.ID)).Get("/me/fleet/workers/claude-1/agents-md").
		ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	s.sup.Get("/me/fleet/workers/"+s.fx.Agent.ID.String()+"/agents-md").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)

	var challenges api.FleetChallengeList
	s.sup.Get("/me/fleet/challenges").Expect(http.StatusOK).JSON(&challenges)
	if len(challenges.Items) != 3 {
		t.Fatalf("challenges: %+v", challenges.Items)
	}
}

func TestFleetMoveArchiveHealthAndEvents(t *testing.T) {
	s := newSetup(t)
	ctx := context.Background()
	var c api.MyFleetCheckin
	s.sup.Post("/me/fleet/checkin", nil).Expect(http.StatusOK).JSON(&c) // the first: no events

	// The supervisor's own move is not reported back; its actor is the supervisor.
	var moved api.FleetWorker
	s.sup.Put("/me/fleet/workers/claude-1/assignment?challenge_id="+s.second.String(), nil).Expect(http.StatusOK).JSON(&moved)
	if moved.Dir == nil || *moved.Dir != "heap-1/claude-1" {
		t.Fatalf("moved: %+v", moved)
	}
	var actorAgent *uuid.UUID
	if err := s.env.Pool.QueryRow(ctx, `SELECT actor_agent_id FROM activities WHERE kind = 'agent.assigned'
		AND challenge_id = $1 ORDER BY created_at DESC LIMIT 1`, s.second).Scan(&actorAgent); err != nil {
		t.Fatal(err)
	}
	if actorAgent == nil || *actorAgent != s.created.Supervisor.ID {
		t.Fatalf("move actor: %v", actorAgent)
	}
	var a api.Agent
	s.owner.Get("/agents/" + s.workerOf["claude-1"].ID.String()).Expect(http.StatusOK).JSON(&a)
	if a.Assignment == nil || a.Assignment.AssignedBy != nil {
		t.Fatalf("assigned_by after a supervisor's move: %+v", a.Assignment)
	}
	s.sup.Post("/me/fleet/workers", map[string]any{"challenge_id": s.second}).Expect(http.StatusCreated)
	s.sup.Post("/me/fleet/checkin", nil).Expect(http.StatusOK).JSON(&c)
	if len(c.Events) != 0 {
		t.Fatalf("own changes reported back: %+v", c.Events)
	}

	// A person's move, rename and archive are.
	s.owner.Put("/agents/"+s.workerOf["claude-2"].ID.String()+"/assignment", map[string]any{"challenge_id": s.second}).
		Expect(http.StatusOK)
	s.owner.Patch("/agents/"+s.workerOf["claude-3"].ID.String(), map[string]any{"name": "claude-x"}).Expect(http.StatusOK)
	s.owner.Patch("/agents/"+s.workerOf["claude-1"].ID.String(), map[string]any{"archived": true}).Expect(http.StatusOK)
	s.owner.Post("/supervisors/"+s.created.Supervisor.ID.String()+"/workers", map[string]any{"challenge_id": s.second}).
		Expect(http.StatusCreated)
	s.sup.Post("/me/fleet/checkin", nil).Expect(http.StatusOK).JSON(&c)
	types := eventTypes(c.Events)
	for _, want := range []string{"worker_moved", "worker_renamed", "worker_archived", "worker_added"} {
		if !strings.Contains(types, want) {
			t.Fatalf("events %s lack %s", types, want)
		}
	}

	// Health: agent.updated only on a change; 409 once archived.
	sub := s.env.Deps.Broker.Subscribe(s.fx.TeamID)
	defer sub.Close()
	var w api.FleetWorker
	s.sup.Put("/me/fleet/workers/claude-2/health", map[string]any{"state": "running", "note": "solving"}).
		Expect(http.StatusOK).JSON(&w)
	if w.Health == nil || w.Health.State != domain.HealthRunning || deref(w.Health.Note) != "solving" {
		t.Fatalf("health: %+v", w.Health)
	}
	s.sup.Put("/me/fleet/workers/claude-2/health?state=running&note=solving", nil).Expect(http.StatusOK)
	updates := 0
	for done := false; !done; {
		select {
		case ev := <-sub.Events():
			if ev.Type == "agent.updated" {
				updates++
			}
		case <-time.After(300 * time.Millisecond):
			done = true
		}
	}
	if updates != 1 {
		t.Fatalf("%d agent.updated events for one health change", updates)
	}
	s.sup.Put("/me/fleet/workers/claude-2/health?state=asleep", nil).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	// Archive by the supervisor: idempotent, by ID.
	id := s.workerOf["claude-2"].ID.String()
	s.sup.Post("/me/fleet/workers/"+id+"/archive", nil).Expect(http.StatusOK).JSON(&w)
	if w.ArchivedAt == nil {
		t.Fatal("not archived")
	}
	s.sup.Post("/me/fleet/workers/"+id+"/archive", nil).Expect(http.StatusOK)
	s.sup.Put("/me/fleet/workers/"+id+"/health?state=running", nil).ExpectProblem(http.StatusConflict, httpapi.ProblemConflict)
	s.sup.Post("/me/fleet/workers/claude-2/archive", nil).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)

	// Stale, recovered, never seen and solved.
	worker := s.workerOf["claude-3"] // renamed claude-x
	if _, err := s.env.Pool.Exec(ctx, `UPDATE agents SET last_seen_at = now() WHERE id = $1`, worker.ID); err != nil {
		t.Fatal(err)
	}
	s.sup.Put("/me/fleet/workers/claude-x/health?state=starting", nil).Expect(http.StatusOK)
	s.sup.Post("/me/fleet/checkin", nil).Expect(http.StatusOK).JSON(&c)
	s.env.Deps.Now = func() time.Time { return time.Now().UTC().Add(time.Hour) }
	if _, err := s.env.Pool.Exec(ctx, `UPDATE challenges SET status = 'solved' WHERE id = $1`, s.second); err != nil {
		t.Fatal(err)
	}
	s.sup.Post("/me/fleet/checkin", nil).Expect(http.StatusOK).JSON(&c)
	types = eventTypes(c.Events)
	for _, want := range []string{"stale", "solved"} {
		if !strings.Contains(types, want) {
			t.Fatalf("events %s lack %s", types, want)
		}
	}
	md := s.sup.WithHeader("Accept", "text/markdown").Post("/me/fleet/checkin", nil).Expect(http.StatusOK)
	if !strings.Contains(string(md.Body), "# Fleet check-in: overseer") || strings.Contains(string(md.Body), "## Events") {
		t.Fatalf("a check-in with nothing new:\n%s", md.Body)
	}
}

func eventTypes(events []api.FleetEvent) string {
	var out []string
	for _, e := range events {
		out = append(out, e.Type)
	}
	return strings.Join(out, ",")
}

func between(s, from, to string) string {
	_, rest, _ := strings.Cut(s, from)
	v, _, _ := strings.Cut(rest, to)
	return v
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
