package flags_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd/ctfdtest"
	compsync "github.com/yorukot/centrum/backend/internal/competition/sync"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/flags"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// ctfdTeam is a team with a CTFd competition imported from the fake (token
// mode), an agent assigned to rev-me (flag "flag{r3v}") and a second agent.
type ctfdTeam struct {
	t       *testing.T
	env     *testutil.Env
	fake    *ctfdtest.Server
	engine  *compsync.Engine
	owner   testutil.User
	teamID  uuid.UUID
	compID  uuid.UUID
	human   *testutil.Client
	agent   *testutil.Client
	agentID uuid.UUID
	other   *testutil.Client
	by      map[string]api.ChallengeSummary
}

func newCTFdTeam(t *testing.T, opts ...testutil.Option) *ctfdTeam {
	t.Helper()
	env := testutil.New(t, opts...)
	engine := compsync.For(env.Deps)
	t.Cleanup(engine.Wait)
	fake := ctfdtest.New()
	t.Cleanup(fake.Close)
	ids := fake.SeedDefault()
	fake.Update(ids["rev-me"], func(c *ctfdtest.Challenge) { c.Flag = "flag{r3v}" })
	fake.Update(ids["web-warmup"], func(c *ctfdtest.Challenge) { c.Flag = "flag{w4rm}" })
	tm := &ctfdTeam{t: t, env: env, fake: fake, engine: engine}
	tm.owner = env.CreateUser("alice")
	tm.teamID = env.CreateTeam(tm.owner, "Team "+uuid.NewString()[:8])
	tm.human = env.AsUser(tm.owner)
	var comp api.Competition
	tm.human.Post("/competitions", map[string]any{
		"team_id": tm.teamID, "name": "Fake CTF", "provider_kind": "ctfd",
		"integration": map[string]any{"base_url": fake.URL, "auth_mode": "token", "credentials": map[string]any{"token": "test-token"}},
	}).Expect(http.StatusCreated).JSON(&comp)
	if !comp.CanSubmitFlags {
		t.Fatalf("token integration: can_submit_flags = false")
	}
	tm.compID = comp.ID
	engine.Wait()
	var list api.List[api.ChallengeSummary]
	tm.human.Get("/competitions/" + comp.ID.String() + "/challenges").Expect(http.StatusOK).JSON(&list)
	tm.by = map[string]api.ChallengeSummary{}
	for _, c := range list.Items {
		tm.by[c.Name] = c
	}
	a := env.CreateAgent(tm.teamID, tm.owner, "claude-1")
	b := env.CreateAgent(tm.teamID, tm.owner, "codex-1")
	tm.agentID = a.ID
	tm.agent = env.AsAgent(env.CreateAgentToken(a.ID))
	tm.other = env.AsAgent(env.CreateAgentToken(b.ID))
	tm.assign(a.ID, "rev-me")
	tm.assign(b.ID, "rev-me")
	return tm
}

func (tm *ctfdTeam) id(name string) uuid.UUID {
	c, ok := tm.by[name]
	if !ok {
		tm.t.Fatalf("no challenge %s", name)
	}
	return c.ID
}

func (tm *ctfdTeam) assign(agentID uuid.UUID, challenge string) {
	tm.t.Helper()
	tm.human.Put("/agents/"+agentID.String()+"/assignment", map[string]any{"challenge_id": tm.id(challenge)}).Expect(http.StatusOK)
}

func propose(t *testing.T, c *testutil.Client, value, query string, want int) api.MyFlagProposal {
	t.Helper()
	var out api.MyFlagProposal
	c.WithHeader("Content-Type", "text/plain").Post("/me/flags"+query, value).Expect(want).JSON(&out)
	return out
}

func checkinEvents(t *testing.T, c *testutil.Client) []api.MyEvent {
	t.Helper()
	var out api.MyCheckin
	c.Post("/me/checkin", nil).Expect(http.StatusOK).JSON(&out)
	return out.Events
}

func flagEventsOf(evs []api.MyEvent) []api.MyEvent {
	var out []api.MyEvent
	for _, e := range evs {
		if e.Flag != nil {
			out = append(out, e)
		}
	}
	return out
}

func getFlag(t *testing.T, c *testutil.Client, challengeID, flagID uuid.UUID) api.Flag {
	t.Helper()
	var l api.FlagList
	c.Get("/challenges/" + challengeID.String() + "/flags").Expect(http.StatusOK).JSON(&l)
	for _, f := range l.Items {
		if f.ID == flagID {
			return f
		}
	}
	t.Fatalf("flag %s not listed", flagID)
	return api.Flag{}
}

// drain collects the events published so far.
func drain(sub *realtime.Subscription) []realtime.Event {
	var out []realtime.Event
	for {
		select {
		case ev := <-sub.Events():
			out = append(out, ev)
		case <-time.After(200 * time.Millisecond):
			return out
		}
	}
}

func types(evs []realtime.Event) []string {
	var out []string
	for _, e := range evs {
		out = append(out, string(e.Type))
	}
	return out
}

func TestFlagLifecycleWithCTFd(t *testing.T) {
	tm := newCTFdTeam(t)
	ctx := context.Background()
	rev := tm.id("rev-me")
	sub := tm.env.Deps.Broker.Subscribe(tm.teamID)
	defer sub.Close()

	// The agent proposes (and joins the challenge); the value is trimmed.
	tm.agent.Post("/me/checkin", nil).Expect(http.StatusOK)
	wrong := propose(t, tm.agent, "  flag{guess}\n", "?note=from%20the%20strings%20output", http.StatusCreated)
	if wrong.Value != "flag{guess}" || wrong.Status != domain.FlagPending || wrong.Duplicate || !wrong.Own ||
		wrong.Note == nil || *wrong.Note != "from the strings output" || wrong.Challenge != "rev-me" {
		t.Fatalf("proposal: %+v", wrong)
	}
	right := propose(t, tm.agent, "flag{r3v}", "", http.StatusCreated)
	other := propose(t, tm.other, "flag{other}", "", http.StatusCreated)
	if evs := drain(sub); !slices.Contains(types(evs), "flag.created") {
		t.Fatalf("events after proposals: %v", types(evs))
	}

	// A duplicate (by another agent too) returns the existing flag and creates nothing.
	dup := propose(t, tm.other, "flag{guess}", "", http.StatusOK)
	if !dup.Duplicate || dup.ID != wrong.ID || dup.Own {
		t.Fatalf("duplicate: %+v", dup)
	}
	var md string
	md = string(tm.agent.WithHeader("Accept", "text/markdown").WithHeader("Content-Type", "text/plain").
		Post("/me/flags", "flag{guess}").Expect(http.StatusOK).Body)
	if !strings.HasPrefix(md, "already proposed for rev-me: `flag{guess}` · pending · you") {
		t.Fatalf("duplicate markdown: %q", md)
	}
	if evs := drain(sub); slices.Contains(types(evs), "flag.created") {
		t.Fatalf("a duplicate published flag.created: %v", types(evs))
	}

	// The human list: newest first, counts, attention on the challenge.
	var list api.FlagList
	tm.human.Get("/flags?team_id=" + tm.teamID.String()).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 3 || list.Items[0].ID != other.ID || list.Counts.Pending != 3 || list.Counts.Open != 3 || list.Counts.Total != 3 {
		t.Fatalf("list: %d items, counts %+v", len(list.Items), list.Counts)
	}
	f := list.Items[2]
	if f.ProposedBy.Kind != domain.ParticipantAgent || f.ProposedBy.Agent == nil || f.ProposedBy.Agent.Name != "claude-1" ||
		f.ProposedBy.User != nil || !f.CanSubmit || f.Challenge.Name != "rev-me" || f.Competition.ID != tm.compID {
		t.Fatalf("flag: %+v", f)
	}
	var ch api.Challenge
	tm.human.Get("/challenges/" + rev.String()).Expect(http.StatusOK).JSON(&ch)
	if !ch.CanSubmitFlags || !slices.Contains(ch.Attention, domain.AttentionFlagPending) {
		t.Fatalf("challenge: can_submit_flags %v, attention %v", ch.CanSubmitFlags, ch.Attention)
	}

	// Agents cannot use the human endpoints.
	tm.agent.Post("/flags/"+wrong.ID.String()+"/submit", nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)

	// Incorrect: judged by the provider, never sent again.
	var judged api.Flag
	tm.human.Post("/flags/"+wrong.ID.String()+"/submit", nil).Expect(http.StatusOK).JSON(&judged)
	if judged.Status != domain.FlagIncorrect || judged.ResultMessage == nil || *judged.ResultMessage != "Incorrect" ||
		judged.CheckedBy == nil || *judged.CheckedBy != domain.FlagCheckedByProvider || judged.SubmittedBy == nil ||
		judged.SubmittedBy.ID != tm.owner.ID || judged.SubmittedAt == nil {
		t.Fatalf("incorrect: %+v", judged)
	}
	tm.human.Post("/flags/"+wrong.ID.String()+"/submit", nil).ExpectProblem(http.StatusConflict, httpapi.ProblemFlagChecked)
	tm.human.Post("/flags/"+wrong.ID.String()+"/dismiss", nil).ExpectProblem(http.StatusConflict, httpapi.ProblemFlagChecked)
	if n := len(tm.fake.Attempts()); n != 1 {
		t.Fatalf("attempts at the provider: %d", n)
	}

	// The verdict arrives once at the proposer's check-in, never at others'.
	evs := flagEventsOf(checkinEvents(t, tm.agent))
	if len(evs) != 1 || evs[0].Type != api.MyEventFlagIncorrect || evs[0].Flag.ID != wrong.ID ||
		!strings.Contains(evs[0].Message, "Your flag `flag{guess}` for rev-me was submitted by alice: incorrect (\"Incorrect\"). Do not propose it again.") {
		t.Fatalf("verdict events: %+v", evs)
	}
	if evs := flagEventsOf(checkinEvents(t, tm.agent)); len(evs) != 0 {
		t.Fatalf("verdict reported twice: %+v", evs)
	}
	if evs := flagEventsOf(checkinEvents(t, tm.other)); len(evs) != 0 {
		t.Fatalf("another agent got the verdict: %+v", evs)
	}

	// Correct: the challenge is solved officially, the other open flag is
	// dismissed by the system, and the agent learns both at check-in
	// (the dismissal of codex-1's flag is not reported to it).
	drain(sub)
	tm.human.Post("/flags/"+right.ID.String()+"/submit", nil).Expect(http.StatusOK).JSON(&judged)
	if judged.Status != domain.FlagCorrect || judged.Challenge.OfficialStatus != domain.OfficialSolved {
		t.Fatalf("correct: %+v", judged)
	}
	published := types(drain(sub))
	if !slices.Contains(published, "flag.updated") || !slices.Contains(published, "challenge.updated") {
		t.Fatalf("events after a correct flag: %v", published)
	}
	sys := getFlag(t, tm.human, rev, other.ID)
	if sys.Status != domain.FlagDismissed || sys.DismissedBy != nil || sys.DismissedAt == nil ||
		sys.ResultMessage == nil || *sys.ResultMessage != flags.SolvedMessage {
		t.Fatalf("system dismissal: %+v", sys)
	}
	tm.human.Get("/challenges/" + rev.String()).Expect(http.StatusOK).JSON(&ch)
	if ch.OfficialStatus != domain.OfficialSolved || ch.ProgressState != domain.ProgressDone || len(ch.Attention) != 0 {
		t.Fatalf("solved challenge: %+v", ch.ChallengeSummary)
	}
	var kinds []string
	rows, err := tm.env.Pool.Query(ctx, `SELECT kind || ':' || actor_kind FROM activities WHERE challenge_id = $1 ORDER BY created_at, id`, rev)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		kinds = append(kinds, k)
	}
	rows.Close()
	for _, want := range []string{"flag.proposed:agent", "flag.submitted:human", "challenge.official_solved:system", "flag.dismissed:system"} {
		if !slices.Contains(kinds, want) {
			t.Errorf("activity %s missing: %v", want, kinds)
		}
	}
	all := checkinEvents(t, tm.agent)
	if all[0].Type != api.MyEventSolved {
		t.Fatalf("first event %+v", all[0])
	}
	evs = flagEventsOf(all)
	if len(evs) != 1 || evs[0].Type != api.MyEventFlagCorrect {
		t.Fatalf("correct verdict events: %+v", all)
	}
	if evs := flagEventsOf(checkinEvents(t, tm.other)); len(evs) != 0 {
		t.Fatalf("system dismissal reported: %+v", evs)
	}

	// A system-dismissed flag can still be submitted: already solved.
	tm.human.Post("/flags/"+other.ID.String()+"/submit", nil).Expect(http.StatusOK).JSON(&judged)
	if judged.Status != domain.FlagAlreadySolved || judged.DismissedAt == nil {
		t.Fatalf("already solved: %+v", judged)
	}
	evs = flagEventsOf(checkinEvents(t, tm.other))
	if len(evs) != 1 || evs[0].Type != api.MyEventFlagAlreadySolved {
		t.Fatalf("already solved events: %+v", evs)
	}

	// A sync of the (now solved) fake keeps everything solved.
	if _, err := tm.engine.SyncNow(ctx, tm.compID, domain.SyncTriggerManual, &tm.owner.ID); err != nil {
		t.Fatal(err)
	}
	tm.human.Get("/challenges/" + rev.String()).Expect(http.StatusOK).JSON(&ch)
	if ch.OfficialStatus != domain.OfficialSolved {
		t.Fatalf("after sync: %s", ch.OfficialStatus)
	}
	var n int
	_ = tm.env.Pool.QueryRow(ctx, `SELECT count(*) FROM activities WHERE challenge_id = $1 AND kind = 'challenge.official_solved'`, rev).Scan(&n)
	if n != 1 {
		t.Fatalf("official_solved activities: %d", n)
	}
}

func TestCreateAndSubmitInOneStep(t *testing.T) {
	tm := newCTFdTeam(t)
	web := tm.id("web-warmup")
	var created api.FlagCreated
	tm.human.Post("/challenges/"+web.String()+"/flags", map[string]any{"value": "flag{nope}", "note": "**guess**"}).
		Expect(http.StatusCreated).JSON(&created)
	if created.Duplicate || created.Status != domain.FlagIncorrect || created.ProposedBy.Kind != domain.ParticipantHuman ||
		created.ProposedBy.User == nil || created.ProposedBy.User.ID != tm.owner.ID || created.ProposedBy.Agent != nil {
		t.Fatalf("created: %+v", created)
	}
	// The same value again: the existing flag, not sent again.
	tm.human.Post("/challenges/"+web.String()+"/flags", map[string]any{"value": "flag{nope}"}).Expect(http.StatusOK).JSON(&created)
	if !created.Duplicate || created.Status != domain.FlagIncorrect || len(tm.fake.Attempts()) != 1 {
		t.Fatalf("duplicate: %+v, attempts %d", created, len(tm.fake.Attempts()))
	}
	// submit: false keeps it pending; a later duplicate with submit sends it.
	tm.human.Post("/challenges/"+web.String()+"/flags", map[string]any{"value": "flag{w4rm}", "submit": false}).
		Expect(http.StatusCreated).JSON(&created)
	if created.Status != domain.FlagPending || created.SubmittedAt != nil {
		t.Fatalf("kept: %+v", created)
	}
	tm.human.Post("/challenges/"+web.String()+"/flags", map[string]any{"value": "flag{w4rm}"}).Expect(http.StatusOK).JSON(&created)
	if !created.Duplicate || created.Status != domain.FlagCorrect {
		t.Fatalf("submitted duplicate: %+v", created)
	}
	// Validation.
	for _, body := range []map[string]any{
		{"value": "   "}, {"value": "two\nlines"}, {"value": strings.Repeat("x", 1001)}, {"value": "a\x00b"},
		{"value": "ok", "note": strings.Repeat("n", 4001)},
	} {
		tm.human.Post("/challenges/"+web.String()+"/flags", body).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	}
	tm.human.Post("/challenges/"+web.String()+"/flags", map[string]any{"value": "x", "extra": 1}).Expect(http.StatusBadRequest)
}

func TestSubmitFailuresAreRetryable(t *testing.T) {
	tm := newCTFdTeam(t)
	p := propose(t, tm.agent, "flag{r3v}", "", http.StatusCreated)
	tm.fake.Lock(func(s *ctfdtest.Server) { s.RateLimitAttempts = 1; s.RetryAfter = "30" })
	var f api.Flag
	tm.human.Post("/flags/"+p.ID.String()+"/submit", nil).Expect(http.StatusOK).JSON(&f)
	if f.Status != domain.FlagRateLimited || f.ResultMessage == nil || !strings.Contains(*f.ResultMessage, "30 seconds") ||
		strings.Contains(*f.ResultMessage, "Slow down") || f.CheckedBy != nil {
		t.Fatalf("rate limited: %+v", f)
	}
	tm.fake.Lock(func(s *ctfdtest.Server) { s.Paused = true })
	tm.human.Post("/flags/"+p.ID.String()+"/submit", nil).Expect(http.StatusOK).JSON(&f)
	if f.Status != domain.FlagError || f.ResultMessage == nil || strings.Contains(*f.ResultMessage, "Fake CTF") {
		t.Fatalf("paused: %+v", f)
	}
	// Retryable outcomes are not verdicts: nothing at check-in, still open.
	if evs := flagEventsOf(checkinEvents(t, tm.agent)); len(evs) != 0 {
		t.Fatalf("retryable outcome reported: %+v", evs)
	}
	var ch api.Challenge
	tm.human.Get("/challenges/" + tm.id("rev-me").String()).Expect(http.StatusOK).JSON(&ch)
	if !slices.Contains(ch.Attention, domain.AttentionFlagPending) {
		t.Fatalf("attention: %v", ch.Attention)
	}
	// Dismissed, then submitted after all.
	tm.human.Post("/flags/"+p.ID.String()+"/dismiss", map[string]any{"message": "  CTF\npaused  "}).Expect(http.StatusOK).JSON(&f)
	if f.Status != domain.FlagDismissed || f.DismissedBy == nil || f.ResultMessage == nil || *f.ResultMessage != "CTF paused" {
		t.Fatalf("dismissed: %+v", f)
	}
	tm.human.Post("/flags/"+p.ID.String()+"/dismiss", nil).Expect(http.StatusOK) // unchanged
	tm.fake.Lock(func(s *ctfdtest.Server) { s.Paused = false })
	tm.human.Post("/flags/"+p.ID.String()+"/submit", nil).Expect(http.StatusOK).JSON(&f)
	if f.Status != domain.FlagCorrect || f.DismissedBy == nil {
		t.Fatalf("submitted after dismissal: %+v", f)
	}
	// The dismissal was superseded before any check-in: only the verdict is reported.
	evs := flagEventsOf(checkinEvents(t, tm.agent))
	if len(evs) != 1 || evs[0].Type != api.MyEventFlagCorrect {
		t.Fatalf("events: %+v", evs)
	}
}

func TestConcurrentSubmitsSendOnce(t *testing.T) {
	tm := newCTFdTeam(t)
	p := propose(t, tm.agent, "flag{r3v}", "", http.StatusCreated)
	tm.fake.Lock(func(s *ctfdtest.Server) { s.Delay = 300 * time.Millisecond })
	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = tm.human.Post("/flags/"+p.ID.String()+"/submit", nil).Status
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == http.StatusOK {
			ok++
		} else if c != http.StatusConflict {
			t.Fatalf("status %d", c)
		}
	}
	if ok != 1 || len(tm.fake.Attempts()) != 1 {
		t.Fatalf("ok responses %d, attempts %d (%v)", ok, len(tm.fake.Attempts()), codes)
	}
}

func TestInterruptedSubmissionIsSwept(t *testing.T) {
	tm := newCTFdTeam(t)
	ctx := context.Background()
	p := propose(t, tm.agent, "flag{lost}", "", http.StatusCreated)
	old := time.Now().Add(-flags.StaleAfter - time.Minute)
	if _, err := tm.env.Pool.Exec(ctx, `UPDATE flags SET status = 'submitting', updated_at = $2 WHERE id = $1`, p.ID, old); err != nil {
		t.Fatal(err)
	}
	tm.human.Post("/flags/"+p.ID.String()+"/submit", nil).ExpectProblem(http.StatusConflict, httpapi.ProblemFlagSubmitting)
	tm.human.Post("/flags/"+p.ID.String()+"/dismiss", nil).ExpectProblem(http.StatusConflict, httpapi.ProblemFlagSubmitting)
	if err := flags.SweepInterrupted(ctx, tm.env.Deps); err != nil {
		t.Fatal(err)
	}
	f := getFlag(t, tm.human, tm.id("rev-me"), p.ID)
	if f.Status != domain.FlagError || f.ResultMessage == nil || !strings.Contains(*f.ResultMessage, "outcome is unknown") {
		t.Fatalf("swept: %+v", f)
	}
}

func TestSyncSolveDismissesOpenFlags(t *testing.T) {
	tm := newCTFdTeam(t)
	ctx := context.Background()
	p := propose(t, tm.agent, "flag{maybe}", "", http.StatusCreated)
	tm.fake.Solve(mustExt(t, tm, "rev-me"), time.Now().Add(-time.Minute))
	if _, err := tm.engine.SyncNow(ctx, tm.compID, domain.SyncTriggerManual, &tm.owner.ID); err != nil {
		t.Fatal(err)
	}
	f := getFlag(t, tm.human, tm.id("rev-me"), p.ID)
	if f.Status != domain.FlagDismissed || f.DismissedBy != nil || f.ResultMessage == nil || *f.ResultMessage != flags.SolvedMessage {
		t.Fatalf("after the sync solve: %+v", f)
	}
	all := checkinEvents(t, tm.agent)
	if len(flagEventsOf(all)) != 0 || len(all) == 0 || all[0].Type != api.MyEventSolved {
		t.Fatalf("events: %+v", all)
	}
}

func mustExt(t *testing.T, tm *ctfdTeam, name string) int {
	t.Helper()
	c := tm.by[name]
	var n int
	if c.ExternalID == nil {
		t.Fatalf("%s has no external ID", name)
	}
	if _, err := fmt.Sscan(*c.ExternalID, &n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestManualCompetitionVerdicts(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	agent := env.AsAgent(fx.AgentToken)
	other := env.CreateChallenge(fx.CompetitionID, "second", "misc")
	owner.Put("/agents/"+fx.Agent.ID.String()+"/assignment", map[string]any{"challenge_id": fx.ChallengeID}).Expect(http.StatusOK)

	var comp api.Competition
	owner.Get("/competitions/" + fx.CompetitionID.String()).Expect(http.StatusOK).JSON(&comp)
	var ch api.Challenge
	owner.Get("/challenges/" + fx.ChallengeID.String()).Expect(http.StatusOK).JSON(&ch)
	if comp.CanSubmitFlags || ch.CanSubmitFlags {
		t.Fatalf("manual competition can submit: %v %v", comp.CanSubmitFlags, ch.CanSubmitFlags)
	}
	a := propose(t, agent, "flag{a}", "", http.StatusCreated)
	b := propose(t, agent, "flag{b}", "", http.StatusCreated)
	c := propose(t, agent, "flag{c}", "", http.StatusCreated)
	if a.Status != domain.FlagPending {
		t.Fatalf("%+v", a)
	}
	// createFlag ignores submit without the capability.
	var created api.FlagCreated
	owner.Post("/challenges/"+other.String()+"/flags", map[string]any{"value": "flag{x}"}).Expect(http.StatusCreated).JSON(&created)
	if created.Status != domain.FlagPending || created.CanSubmit {
		t.Fatalf("created: %+v", created)
	}

	owner.Post("/flags/"+a.ID.String()+"/submit", nil).ExpectProblem(http.StatusConflict, httpapi.ProblemNotSubmittable)
	owner.Post("/flags/"+a.ID.String()+"/verdict", map[string]any{"verdict": "maybe"}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	var f api.Flag
	owner.Post("/flags/"+a.ID.String()+"/verdict", map[string]any{"verdict": "incorrect", "message": "tried it on the scoreboard"}).
		Expect(http.StatusOK).JSON(&f)
	if f.Status != domain.FlagIncorrect || f.CheckedBy == nil || *f.CheckedBy != domain.FlagCheckedByManual ||
		f.ResultMessage == nil || *f.ResultMessage != "tried it on the scoreboard" {
		t.Fatalf("manual incorrect: %+v", f)
	}
	owner.Post("/flags/"+a.ID.String()+"/verdict", map[string]any{"verdict": "correct"}).ExpectProblem(http.StatusConflict, httpapi.ProblemFlagChecked)
	owner.Post("/flags/"+b.ID.String()+"/dismiss", map[string]any{"message": "wrong format"}).Expect(http.StatusOK)

	// A correct manual verdict solves the challenge internally and dismisses
	// the remaining open flag (c).
	owner.Post("/flags/"+b.ID.String()+"/verdict", map[string]any{"verdict": "correct"}).Expect(http.StatusOK).JSON(&f)
	if f.Status != domain.FlagCorrect || f.Challenge.Status != domain.ChallengeSolved {
		t.Fatalf("manual correct: %+v", f)
	}
	owner.Get("/challenges/" + fx.ChallengeID.String()).Expect(http.StatusOK).JSON(&ch)
	if ch.Status != domain.ChallengeSolved || ch.SolvedBy == nil || ch.SolvedBy.ID != fx.Owner.ID {
		t.Fatalf("challenge: %+v", ch.ChallengeSummary)
	}
	sys := getFlag(t, owner, fx.ChallengeID, c.ID)
	if sys.Status != domain.FlagDismissed || sys.DismissedBy != nil {
		t.Fatalf("c: %+v", sys)
	}
	evs := checkinEvents(t, agent)
	var got []api.MyEventType
	for _, e := range evs {
		got = append(got, e.Type)
	}
	// The dismissal of b was superseded by its verdict; c's system dismissal is silent.
	if !slices.Equal(got, []api.MyEventType{api.MyEventSolved, api.MyEventFlagIncorrect, api.MyEventFlagCorrect}) {
		t.Fatalf("events: %+v", evs)
	}
	if !strings.Contains(evs[2].Message, "checked by hand by owner") {
		t.Fatalf("message: %q", evs[2].Message)
	}

	// Mark solved on another challenge dismisses its open flags too.
	owner.Patch("/challenges/"+other.String(), map[string]any{"status": "solved"}).Expect(http.StatusOK)
	sys = getFlag(t, owner, other, created.ID)
	if sys.Status != domain.FlagDismissed || sys.DismissedBy != nil {
		t.Fatalf("after Mark solved: %+v", sys)
	}
}

func TestAgentLayerFlags(t *testing.T) {
	env := testutil.New(t, testutil.WithConfig(func(c *config.Config) { c.FlagRateLimit = 3 }))
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	agent := env.AsAgent(fx.AgentToken)
	second := env.CreateChallenge(fx.CompetitionID, "Second Part", "misc")
	owner.Post("/challenges/"+second.String()+"/merge", map[string]any{"into_challenge_id": fx.ChallengeID}).Expect(http.StatusOK)

	// Without an assignment: 409 no-assignment.
	agent.Get("/me/flags").ExpectProblem(http.StatusConflict, httpapi.ProblemNoAssignment)
	owner.Put("/agents/"+fx.Agent.ID.String()+"/assignment", map[string]any{"challenge_id": fx.ChallengeID}).Expect(http.StatusOK)
	// Humans cannot use the agent layer.
	owner.Get("/me/flags").ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)

	// JSON body, the challenge parameter (case-insensitive), and validation.
	var p api.MyFlagProposal
	agent.Post("/me/flags", map[string]any{"value": "flag{json}", "challenge": "second part"}).Expect(http.StatusCreated).JSON(&p)
	if p.Challenge != "Second Part" {
		t.Fatalf("challenge: %+v", p)
	}
	pr := agent.WithHeader("Content-Type", "text/plain").Post("/me/flags?challenge=nope", "flag{x}").
		ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	if !strings.Contains(pr.Detail, "warmup") || !strings.Contains(pr.Detail, "Second Part") {
		t.Fatalf("detail: %q", pr.Detail)
	}
	agent.WithHeader("Content-Type", "text/plain").Post("/me/flags", "a\nb").ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	agent.WithHeader("Content-Type", "text/plain").Post("/me/flags", "   ").ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	// Markdown proposal; the agent joined the workspace.
	out := string(agent.WithHeader("Accept", "text/markdown").WithHeader("Content-Type", "text/plain").
		Post("/me/flags", "flag{md}").Expect(http.StatusCreated).Body)
	if !strings.HasPrefix(out, "proposed flag for warmup: `flag{md}` (pending)\n") || !strings.Contains(out, "Do not submit flags to the CTF platform yourself.") {
		t.Fatalf("markdown: %q", out)
	}
	var parts []api.Participant
	var plist api.List[api.Participant]
	owner.Get("/challenges/" + fx.ChallengeID.String() + "/participants").Expect(http.StatusOK).JSON(&plist)
	parts = plist.Items
	if len(parts) != 1 || parts[0].Kind != domain.ParticipantAgent {
		t.Fatalf("participants: %+v", parts)
	}

	// The rate limit (3 per 10 minutes here): duplicates do not count.
	propose(t, agent, "flag{md}", "", http.StatusOK)
	propose(t, agent, "flag{third}", "", http.StatusCreated)
	res := agent.WithHeader("Content-Type", "text/plain").Post("/me/flags", "flag{fourth}")
	res.ExpectProblem(http.StatusTooManyRequests, httpapi.ProblemRateLimited)
	if res.Header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	propose(t, agent, "flag{third}", "", http.StatusOK) // a duplicate still answers

	// Lists: GET /me/flags (all, newest first) and /me/challenge (flags + count).
	var l api.MyFlagList
	agent.Get("/me/flags").Expect(http.StatusOK).JSON(&l)
	if len(l.Items) != 3 || l.Items[0].Value != "flag{third}" || l.NextCursor != nil {
		t.Fatalf("my flags: %+v", l)
	}
	listMD := string(agent.WithHeader("Accept", "text/markdown").Get("/me/flags").Expect(http.StatusOK).Body)
	if !strings.HasPrefix(listMD, "# Flags: warmup (3)\n") || !strings.Contains(listMD, "`flag{json}` for Second Part · pending · you") {
		t.Fatalf("list markdown: %q", listMD)
	}
	var mc api.MyChallenge
	agent.Get("/me/challenge").Expect(http.StatusOK).JSON(&mc)
	if mc.FlagCount != 3 || len(mc.Flags) != 3 {
		t.Fatalf("my challenge: %d flags, count %d", len(mc.Flags), mc.FlagCount)
	}
	// The human workspace list is the union; the team list filters by challenge only.
	var fl api.FlagList
	owner.Get("/challenges/" + fx.ChallengeID.String() + "/flags").Expect(http.StatusOK).JSON(&fl)
	if len(fl.Items) != 3 || fl.Counts.Pending != 3 {
		t.Fatalf("workspace flags: %+v", fl.Counts)
	}
	owner.Get("/flags?challenge_id=" + fx.ChallengeID.String()).Expect(http.StatusOK).JSON(&fl)
	if len(fl.Items) != 2 || fl.Counts.Total != 2 {
		t.Fatalf("challenge filter: %d items, %+v", len(fl.Items), fl.Counts)
	}
	owner.Get("/flags?status=pending,bogus").Expect(http.StatusBadRequest)
	owner.Get("/flags?status=incorrect&status=dismissed").Expect(http.StatusOK).JSON(&fl)
	if len(fl.Items) != 0 || fl.Counts.Total != 3 {
		t.Fatalf("status filter: %d items, %+v", len(fl.Items), fl.Counts)
	}
	// Pagination.
	owner.Get("/flags?limit=2").Expect(http.StatusOK).JSON(&fl)
	if len(fl.Items) != 2 || fl.NextCursor == nil {
		t.Fatalf("page 1: %d, %v", len(fl.Items), fl.NextCursor)
	}
	first, next := slices.Clone(fl.Items), *fl.NextCursor
	fl = api.FlagList{}
	owner.Get("/flags?limit=2&cursor=" + next).Expect(http.StatusOK).JSON(&fl)
	if len(fl.Items) != 1 || fl.NextCursor != nil || fl.Items[0].ID == first[0].ID || fl.Items[0].ID == first[1].ID {
		t.Fatalf("page 2: %+v", fl.Items)
	}

	// Another team cannot see or act on the flags.
	stranger := env.CreateUser("mallory")
	env.CreateTeam(stranger, "Other")
	env.AsUser(stranger).Post("/flags/"+p.ID.String()+"/dismiss", nil).Expect(http.StatusNotFound)
	env.AsUser(stranger).Get("/challenges/" + fx.ChallengeID.String() + "/flags").Expect(http.StatusNotFound)
}
