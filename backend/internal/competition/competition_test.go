package competition_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd/ctfdtest"
	compsync "github.com/yorukot/centrum/backend/internal/competition/sync"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func newEnv(t *testing.T) *testutil.Env {
	t.Helper()
	env := testutil.New(t)
	t.Cleanup(compsync.For(env.Deps).Wait)
	return env
}

func TestCompetitionCRUD(t *testing.T) {
	env := newEnv(t)
	owner := env.CreateUser("owner")
	member := env.CreateUser("member")
	teamID := env.CreateTeam(owner, "Team A")
	env.AddMember(teamID, member, domain.RoleMember)
	c := env.AsUser(owner)

	c.Post("/competitions", map[string]any{"team_id": teamID, "name": "", "provider_kind": "manual"}).ExpectProblem(422, "validation")
	c.Post("/competitions", map[string]any{"team_id": teamID, "name": "X", "provider_kind": "manual",
		"integration": map[string]any{"base_url": "https://ctf.example", "auth_mode": "none"}}).ExpectProblem(422, "validation")
	c.Post("/competitions", map[string]any{"team_id": teamID, "name": "X", "provider_kind": "manual",
		"starts_at": "2026-12-05T00:00:00Z", "ends_at": "2026-12-04T00:00:00Z"}).ExpectProblem(422, "validation")
	// Teams the caller does not belong to look like they do not exist.
	other := env.CreateUser("other")
	otherTeam := env.CreateTeam(other, "Team B")
	c.Post("/competitions", map[string]any{"team_id": otherTeam, "name": "X", "provider_kind": "manual"}).ExpectProblem(404, "not-found")

	var comp api.Competition
	c.Post("/competitions", map[string]any{"team_id": teamID, "name": " Practice ", "description": "Weekly practice.",
		"provider_kind": "manual", "sync_enabled": true, "starts_at": "2026-12-04T00:00:00Z"}).Expect(201).JSON(&comp)
	if comp.Name != "Practice" || comp.ProviderKind != domain.ProviderManual || comp.SyncEnabled || comp.Integration != nil ||
		comp.NextSyncAt != nil || comp.CreatedBy == nil || comp.CreatedBy.ID != owner.ID || comp.StartsAt == nil ||
		string(comp.ProviderMetadata) != "{}" || comp.SyncIntervalSeconds != 60 {
		t.Fatalf("created = %+v", comp)
	}
	path := "/competitions/" + comp.ID.String()

	var list api.List[api.Competition]
	c.Get("/competitions").Expect(200).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].ID != comp.ID {
		t.Fatalf("list = %+v", list.Items)
	}

	// Updates: any member; archived needs admin.
	m := env.AsUser(member)
	var upd api.Competition
	m.Patch(path, map[string]any{"name": "Practice 2", "ends_at": "2026-12-06T00:00:00Z", "sync_interval_seconds": 120}).Expect(200).JSON(&upd)
	if upd.Name != "Practice 2" || upd.EndsAt == nil || upd.SyncIntervalSeconds != 120 || upd.SyncEnabled {
		t.Fatalf("updated = %+v", upd)
	}
	m.Patch(path, map[string]any{"ends_at": "2026-12-01T00:00:00Z"}).ExpectProblem(422, "validation")
	m.Patch(path, map[string]any{}).ExpectProblem(422, "validation")
	m.Patch(path, map[string]any{"sync_interval_seconds": 5}).ExpectProblem(422, "validation")
	m.Patch(path, map[string]any{"archived": true}).ExpectProblem(403, "forbidden")
	m.Delete(path).ExpectProblem(403, "forbidden")
	m.Patch(path, map[string]any{"ends_at": nil}).Expect(200).JSON(&upd)
	if upd.EndsAt != nil {
		t.Fatal("ends_at not cleared")
	}

	// Archive and restore.
	c.Delete(path).Expect(204)
	c.Delete(path).Expect(204)
	c.Get("/competitions").Expect(200).JSON(&list)
	if len(list.Items) != 0 {
		t.Fatal("archived competition listed")
	}
	c.Get("/competitions?include_archived=true").Expect(200).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].ArchivedAt == nil {
		t.Fatalf("include_archived list = %+v", list.Items)
	}
	c.Patch(path, map[string]any{"archived": false}).Expect(200).JSON(&upd)
	if upd.ArchivedAt != nil {
		t.Fatal("not restored")
	}

	// Cross-team access is 404; agents may read.
	env.AsUser(other).Get(path).ExpectProblem(404, "not-found")
	env.AsUser(other).Patch(path, map[string]any{"name": "x"}).ExpectProblem(404, "not-found")
	env.AsUser(other).Get(path+"/overview").ExpectProblem(404, "not-found")
	agent := env.CreateAgent(teamID, owner, "reader")
	a := env.AsAgent(env.CreateAgentToken(agent.ID))
	a.Get(path).Expect(200)
	a.Get("/competitions").Expect(200).JSON(&list)
	if len(list.Items) != 1 {
		t.Fatalf("agent list = %d", len(list.Items))
	}
	a.Get(path + "/categories").Expect(200)
	a.Post("/competitions", map[string]any{"team_id": teamID, "name": "x", "provider_kind": "manual"}).Expect(403)
	otherAgent := env.CreateAgent(otherTeam, other, "spy")
	env.AsAgent(env.CreateAgentToken(otherAgent.ID)).Get(path).ExpectProblem(404, "not-found")

	// Manual competitions have no integration and do not sync.
	c.Put(path+"/integration", map[string]any{"base_url": "https://ctf.example", "auth_mode": "none"}).ExpectProblem(409, "not-syncable")
	c.Post(path+"/sync", nil).ExpectProblem(409, "not-syncable")
}

func TestCreateCTFdCompetitionAndIntegration(t *testing.T) {
	env := newEnv(t)
	fake := ctfdtest.New()
	t.Cleanup(fake.Close)
	fake.SeedDefault()
	owner := env.CreateUser("owner")
	teamID := env.CreateTeam(owner, "Team A")
	c := env.AsUser(owner)
	body := func(integration map[string]any) map[string]any {
		return map[string]any{"team_id": teamID, "name": "Fake CTF", "provider_kind": "ctfd", "integration": integration}
	}

	c.Post("/competitions", map[string]any{"team_id": teamID, "name": "x", "provider_kind": "ctfd"}).ExpectProblem(422, "validation")
	p := c.Post("/competitions", body(map[string]any{"base_url": fake.URL, "auth_mode": "token"})).ExpectProblem(422, "validation")
	if len(p.Errors) == 0 || p.Errors[0].Field != "integration.credentials.token" {
		t.Fatalf("errors = %+v", p.Errors)
	}
	c.Post("/competitions", body(map[string]any{"base_url": "ftp://x", "auth_mode": "none"})).ExpectProblem(422, "validation")
	p = c.Post("/competitions", body(map[string]any{"base_url": fake.URL, "auth_mode": "token",
		"credentials": map[string]any{"token": "wrong"}})).ExpectProblem(422, "provider-error")
	if !strings.Contains(p.Detail, "uthentication") {
		t.Fatalf("detail = %q", p.Detail)
	}
	var list api.List[api.Competition]
	c.Get("/competitions").Expect(200).JSON(&list)
	if len(list.Items) != 0 {
		t.Fatal("a competition was created despite the failed verification")
	}

	res := c.Post("/competitions", body(map[string]any{"base_url": fake.URL + "/", "auth_mode": "token",
		"credentials": map[string]any{"token": "Token test-token"}, "settings": map[string]any{"user_mode": "teams"}})).Expect(201)
	if strings.Contains(string(res.Body), "test-token") {
		t.Fatal("credentials echoed")
	}
	var comp api.Competition
	res.JSON(&comp)
	if comp.Integration == nil || comp.Integration.BaseURL != fake.URL || !comp.Integration.HasCredentials ||
		comp.Integration.Settings.UserMode != "teams" || comp.Integration.Settings.VerifyTLS == nil || !*comp.Integration.Settings.VerifyTLS {
		t.Fatalf("integration = %+v", comp.Integration)
	}
	if comp.LastSyncStatus == nil || (*comp.LastSyncStatus != domain.SyncRunning && *comp.LastSyncStatus != domain.SyncSucceeded) {
		t.Fatalf("last_sync_status = %v", comp.LastSyncStatus)
	}
	compsync.For(env.Deps).Wait()
	path := "/competitions/" + comp.ID.String()

	// Credentials are stored encrypted.
	var sealed []byte
	if err := env.Pool.QueryRow(context.Background(), `SELECT encrypted_credentials FROM competition_integrations WHERE competition_id = $1`, comp.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if len(sealed) == 0 || strings.Contains(string(sealed), "test-token") {
		t.Fatal("credentials not encrypted")
	}

	// PUT: omitted credentials are kept (verification still passes).
	var integ api.Integration
	c.Put(path+"/integration", map[string]any{"base_url": fake.URL, "auth_mode": "token", "settings": map[string]any{"verify_tls": false}}).Expect(200).JSON(&integ)
	if !integ.HasCredentials || integ.Settings.VerifyTLS == nil || *integ.Settings.VerifyTLS || integ.Settings.UserMode != "auto" {
		t.Fatalf("integration = %+v", integ)
	}
	// A failing verification changes nothing.
	c.Put(path+"/integration", map[string]any{"base_url": fake.URL, "auth_mode": "token", "credentials": map[string]any{"token": "nope"}}).ExpectProblem(422, "provider-error")
	c.Put(path+"/integration", map[string]any{"base_url": fake.URL, "auth_mode": "token", "credentials": nil}).ExpectProblem(422, "validation")
	// Switch to username/password.
	res = c.Put(path+"/integration", map[string]any{"base_url": fake.URL, "auth_mode": "password",
		"credentials": map[string]any{"username": "player1", "password": "player-pass"}}).Expect(200)
	if strings.Contains(string(res.Body), "player-pass") {
		t.Fatal("password echoed")
	}
	res.JSON(&integ)
	if integ.AuthMode != domain.AuthModePassword || !integ.HasCredentials {
		t.Fatalf("integration = %+v", integ)
	}
	c.Put(path+"/integration", map[string]any{"base_url": fake.URL, "auth_mode": "password",
		"credentials": map[string]any{"username": "player1", "password": "bad"}}).ExpectProblem(422, "provider-error")
	// The integration change schedules a sync now; it succeeds with the new mode.
	got := getCompetition(t, c, path)
	if got.NextSyncAt == nil || got.NextSyncAt.After(time.Now().Add(time.Second)) {
		t.Fatalf("next_sync_at = %v", got.NextSyncAt)
	}
	run, err := compsync.For(env.Deps).SyncNow(context.Background(), comp.ID, domain.SyncTriggerManual, nil)
	if err != nil || run.Status != string(domain.SyncSucceeded) {
		t.Fatalf("sync with password auth: %v %+v", err, run)
	}
	// Clearing credentials requires a mode that needs none.
	c.Put(path+"/integration", map[string]any{"base_url": fake.URL, "auth_mode": "none", "credentials": map[string]any{"token": "x"}}).ExpectProblem(422, "validation")
	agent := env.CreateAgent(teamID, owner, "a")
	env.AsAgent(env.CreateAgentToken(agent.ID)).Put(path+"/integration", map[string]any{"base_url": fake.URL, "auth_mode": "none"}).Expect(403)
	if body := string(c.Get(path).Expect(200).Body); strings.Contains(body, "player-pass") || strings.Contains(body, "test-token") {
		t.Fatal("credentials returned by getCompetition")
	}
}

func getCompetition(t *testing.T, c *testutil.Client, path string) api.Competition {
	t.Helper()
	var comp api.Competition
	c.Get(path).Expect(200).JSON(&comp)
	return comp
}

// --- overview -------------------------------------------------------------------------

func TestOverviewAndCategories(t *testing.T) {
	env := newEnv(t)
	ctx := context.Background()
	owner := env.CreateUser("owner")
	helper := env.CreateUser("helper")
	teamID := env.CreateTeam(owner, "Team A")
	env.AddMember(teamID, helper, domain.RoleMember)
	compID := env.CreateCompetition(teamID, "Overview CTF")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := env.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("exec %q: %v", sql, err)
		}
	}
	add := func(name, category string, points int, status, official, presence string) uuid.UUID {
		id := uuid.Must(uuid.NewV7())
		exec(`INSERT INTO challenges (id, competition_id, name, category, points, status, official_status, provider_presence)
		      VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, compID, name, category, points, status, official, presence)
		return id
	}
	now := time.Now().UTC()
	old := now.Add(-3 * time.Hour)
	a1 := env.CreateAgent(teamID, owner, "a1")
	a2 := env.CreateAgent(teamID, owner, "a2")
	a3 := env.CreateAgent(teamID, owner, "a3")
	agentPart := func(ch uuid.UUID, ag testutil.Agent, status string, seen time.Time) {
		exec(`INSERT INTO challenge_participants (id, challenge_id, kind, agent_id, status, last_seen_at, status_updated_at)
		      VALUES ($1, $2, 'agent', $3, $4, $5, $6)`, uuid.Must(uuid.NewV7()), ch, ag.ID, status, seen, old)
	}
	humanPart := func(ch uuid.UUID, u testutil.User, status string, activeAt time.Time) {
		exec(`INSERT INTO challenge_participants (id, challenge_id, kind, user_id, status, status_updated_at, last_activity_at)
		      VALUES ($1, $2, 'human', $3, $4, $5, $5)`, uuid.Must(uuid.NewV7()), ch, u.ID, status, activeAt)
	}
	progressAt := func(ch uuid.UUID, at time.Time) {
		exec(`UPDATE challenges SET last_progress_at = $2 WHERE id = $1`, ch, at)
	}
	seq := map[uuid.UUID]int{}
	message := func(ch uuid.UUID, kind string, agent *testutil.Agent, user *testutil.User, at time.Time) {
		seq[ch]++
		if agent != nil {
			exec(`INSERT INTO messages (id, team_id, challenge_id, origin_challenge_id, seq, sender_kind, sender_agent_id, kind, content, created_at)
			      VALUES ($1, $2, $3, $3, $4, 'agent', $5, $6, 'msg', $7)`, uuid.Must(uuid.NewV7()), teamID, ch, seq[ch], agent.ID, kind, at)
		} else {
			exec(`INSERT INTO messages (id, team_id, challenge_id, origin_challenge_id, seq, sender_kind, sender_user_id, kind, content, created_at)
			      VALUES ($1, $2, $3, $3, $4, 'human', $5, $6, 'msg', $7)`, uuid.Must(uuid.NewV7()), teamID, ch, seq[ch], user.ID, kind, at)
		}
		exec(`UPDATE challenges SET message_seq = $2 WHERE id = $1`, ch, seq[ch])
	}

	// Defaults: CENTRUM_STALL_AFTER 30m, CENTRUM_UNANSWERED_REQUEST_AFTER 10m, CENTRUM_STALE_AFTER 10m.
	// A: active (progress 2m ago), human working, fresh agent working.
	chA := add("A-web", "web", 100, "unsolved", "unsolved", "present")
	humanPart(chA, owner, "working", now)
	agentPart(chA, a1, "working", now)
	progressAt(chA, now.Add(-2*time.Minute))
	// B: nobody, never any progress: idle.
	add("B-web", "web", 200, "unsolved", "unsolved", "present")
	// C: only a stale agent "working", last progress 3h ago: stalled.
	chC := add("C-pwn", "pwn", 300, "unsolved", "unsolved", "present")
	agentPart(chC, a2, "working", old)
	progressAt(chC, old)
	// D: solved internally, a blocked participant remains: done, no attention.
	chD := add("D-pwn", "pwn", 400, "solved", "unsolved", "present")
	humanPart(chD, helper, "blocked", old)
	progressAt(chD, now)
	// E: officially solved, nobody: done.
	add("E-crypto", "crypto", 500, "unsolved", "solved", "present")
	// F: missing (excluded from progress and lists).
	chF := add("F-misc", "misc", 50, "unsolved", "unsolved", "missing")
	agentPart(chF, a3, "working", now)
	progressAt(chF, old)
	// G: human idle; an agent participant posted a blocker after its last status change (open),
	// the human posted one before changing status (closed). Active, blocked.
	chG := add("G-rev", "rev", 250, "unsolved", "unsolved", "present")
	humanPart(chG, helper, "idle", old)
	exec(`UPDATE challenge_participants SET status_updated_at = $3 WHERE challenge_id = $1 AND user_id = $2`, chG, helper.ID, now)
	agentPart(chG, a3, "idle", now)
	message(chG, "blocker", &a3, nil, now.Add(-time.Minute))
	message(chG, "blocker", nil, &helper, now.Add(-2*time.Minute))
	progressAt(chG, now.Add(-time.Minute))
	// K: merged into G: G's progress state and attention; never listed separately.
	chK := add("K-rev", "rev", 50, "unsolved", "unsolved", "present")
	exec(`UPDATE challenges SET merged_into_id = $2 WHERE id = $1`, chK, chG)
	// H: a fresh agent reports blocked; a finding just now.
	chH := add("H-rev", "rev", 150, "unsolved", "unsolved", "present")
	agentPart(chH, a2, "blocked", now)
	message(chH, "finding", &a2, nil, now)
	exec(`UPDATE challenges SET last_finding_at = $2 WHERE id = $1`, chH, now)
	progressAt(chH, now)
	// I: closed blocker, then a human request 20m ago nobody answered: active, unanswered_request.
	chI := add("I-rev", "rev", 175, "unsolved", "unsolved", "present")
	humanPart(chI, owner, "working", now)
	message(chI, "blocker", nil, &owner, now.Add(-time.Hour))
	message(chI, "request", nil, &owner, now.Add(-20*time.Minute))
	progressAt(chI, now.Add(-20*time.Minute))
	// J: a1 was assigned 2h ago and never joined: stalled (attached by assignment), assigned_not_started.
	chJ := add("J-misc", "misc", 75, "unsolved", "unsolved", "present")
	exec(`UPDATE agents SET assigned_challenge_id = $2, assigned_at = $3, assigned_by_user_id = $4 WHERE id = $1`,
		a1.ID, chJ, now.Add(-2*time.Hour), owner.ID)
	progressAt(chJ, now.Add(-2*time.Hour))

	var ov api.CompetitionOverview
	env.AsUser(owner).Get("/competitions/" + compID.String() + "/overview").Expect(200).JSON(&ov)
	if ov.Competition.ID != compID || ov.Sync.CompetitionID != compID {
		t.Fatalf("overview header = %+v", ov)
	}
	want := api.ChallengeTotals{Challenges: 11, Present: 10, Missing: 1, OfficialSolved: 1, InternalSolved: 1, Unsolved: 9}
	if ov.Totals != want {
		t.Fatalf("totals = %+v, want %+v", ov.Totals, want)
	}
	if want := (api.ProgressCounts{Done: 2, Active: 5, Stalled: 2, Idle: 1}); ov.Progress != want {
		t.Fatalf("progress = %+v, want %+v", ov.Progress, want)
	}
	// Active agents: a1 (A); a2 is blocked on H and stale on C, a3 is idle on G and on a missing challenge.
	// Recently seen agents: a1, a2 (H), a3 (G). Active humans (activity within 30m): owner (A, I).
	if ov.ActiveAgentCount != 1 || ov.RecentlySeenAgentCount != 3 || ov.ActiveHumanCount != 1 {
		t.Fatalf("agents: active %d, recently seen %d, humans %d", ov.ActiveAgentCount, ov.RecentlySeenAgentCount, ov.ActiveHumanCount)
	}
	listed := func(rows []api.ChallengeSummary) string {
		var out []string
		for _, r := range rows {
			reasons := make([]string, 0, len(r.Attention))
			for _, a := range r.Attention {
				reasons = append(reasons, string(a))
			}
			out = append(out, r.Name+"["+strings.Join(reasons, "+")+"]")
		}
		return strings.Join(out, ",")
	}
	// Ordered: most urgent first (blocked 8, unanswered_request 4, assigned_not_started 2, stalled 1),
	// ties in the default order (category, points, name).
	if got, want := listed(ov.Attention), "H-rev[blocked],G-rev[blocked],I-rev[unanswered_request],J-misc[stalled+assigned_not_started],C-pwn[stalled]"; got != want {
		t.Errorf("attention = %s, want %s", got, want)
	}
	// Active workspaces, most recent progress first.
	if got, want := listed(ov.WorkingOn), "H-rev[blocked],G-rev[blocked],A-web[],I-rev[unanswered_request]"; got != want {
		t.Errorf("working_on = %s, want %s", got, want)
	}
	for _, r := range append(ov.WorkingOn, ov.Attention...) {
		switch r.Name {
		case "G-rev":
			if r.OpenBlockerCount != 1 || r.MessageCount != 2 || r.ProgressState != domain.ProgressActive || r.MergedCount != 1 {
				t.Errorf("G-rev = %+v", r)
			}
		case "I-rev":
			if r.OpenBlockerCount != 0 {
				t.Errorf("I-rev open blockers = %d", r.OpenBlockerCount)
			}
		case "A-web":
			if r.ActiveAgentCount != 1 || r.HumanParticipantCount != 1 || len(r.HumanParticipants) != 1 || r.AttachedAgentCount != 1 {
				t.Errorf("A-web = %+v", r)
			}
		case "J-misc":
			if r.ProgressState != domain.ProgressStalled || r.AttachedAgentCount != 1 || r.AgentParticipantCount != 0 {
				t.Errorf("J-misc = %+v", r)
			}
		}
	}

	var cats api.List[api.CategoryStats]
	env.AsUser(owner).Get("/competitions/" + compID.String() + "/categories").Expect(200).JSON(&cats)
	got := map[string]api.CategoryStats{}
	var order []string
	for _, c := range cats.Items {
		got[c.Name] = c
		order = append(order, c.Name)
	}
	if strings.Join(order, ",") != "crypto,misc,pwn,rev,web" {
		t.Fatalf("categories = %v (missing challenges are not counted)", order)
	}
	if c := got["web"]; c.ChallengeCount != 2 || c.ActiveAgentCount != 1 || c.PointsTotal != 300 {
		t.Errorf("web = %+v", c)
	}
	if c := got["pwn"]; c.InternalSolvedCount != 1 || c.ActiveAgentCount != 0 {
		t.Errorf("pwn = %+v", c)
	}
	if c := got["crypto"]; c.OfficialSolvedCount != 1 {
		t.Errorf("crypto = %+v", c)
	}
}
