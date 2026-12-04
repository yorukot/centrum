package compsync_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

type harness struct {
	t      *testing.T
	env    *testutil.Env
	owner  testutil.User
	teamID uuid.UUID
	compID uuid.UUID
	fake   *ctfdtest.Server
	ids    map[string]int
	engine *compsync.Engine
}

// newHarness creates a CTFd competition against a seeded fake through the
// API and waits for the initial import.
func newHarness(t *testing.T) *harness {
	t.Helper()
	env := testutil.New(t)
	engine := compsync.For(env.Deps)
	if engine == nil {
		t.Fatal("no sync engine registered for the test deps")
	}
	t.Cleanup(engine.Wait) // before the pool closes (cleanups run LIFO)
	fake := ctfdtest.New()
	t.Cleanup(fake.Close)
	h := &harness{t: t, env: env, fake: fake, ids: fake.SeedDefault(), engine: engine}
	h.owner = env.CreateUser("owner")
	h.teamID = env.CreateTeam(h.owner, "Team "+uuid.NewString()[:8])
	var comp api.Competition
	env.AsUser(h.owner).Post("/competitions", map[string]any{
		"team_id": h.teamID, "name": "Fake CTF", "provider_kind": "ctfd",
		"integration": map[string]any{"base_url": fake.URL, "auth_mode": "token", "credentials": map[string]any{"token": "test-token"}},
	}).Expect(201).JSON(&comp)
	h.compID = comp.ID
	engine.Wait()
	return h
}

func (h *harness) ext(name string) string { return fmt.Sprint(h.ids[name]) }

func (h *harness) sync() api.SyncRun {
	h.t.Helper()
	run, err := h.engine.SyncNow(context.Background(), h.compID, domain.SyncTriggerManual, &h.owner.ID)
	if err != nil {
		h.t.Fatalf("SyncNow: %v", err)
	}
	return compsync.ToAPIRun(run, nil)
}

type chRow struct {
	ID                                                          uuid.UUID
	Name, Description, Category, ConnectionInfo                 string
	Status, Official, Presence                                  string
	Points                                                      int32
	Tags                                                        []string
	OfficialSolvedAt, LastFindingAt, ProviderSyncedAt, SolvedAt *time.Time
	MessageSeq                                                  int64
	UpdatedAt                                                   time.Time
}

func (h *harness) challenges() map[string]chRow {
	h.t.Helper()
	rows, err := h.env.Pool.Query(context.Background(), `
		SELECT id, external_id, name, description, category, connection_info, status, official_status,
		       provider_presence, points, tags, official_solved_at, last_finding_at, provider_synced_at,
		       solved_at, message_seq, updated_at
		FROM challenges WHERE competition_id = $1 AND external_id IS NOT NULL`, h.compID)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]chRow{}
	for rows.Next() {
		var c chRow
		var ext string
		if err := rows.Scan(&c.ID, &ext, &c.Name, &c.Description, &c.Category, &c.ConnectionInfo, &c.Status, &c.Official,
			&c.Presence, &c.Points, &c.Tags, &c.OfficialSolvedAt, &c.LastFindingAt, &c.ProviderSyncedAt,
			&c.SolvedAt, &c.MessageSeq, &c.UpdatedAt); err != nil {
			h.t.Fatal(err)
		}
		out[ext] = c
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	return out
}

type actRow struct {
	Kind, Actor string
	Data        map[string]any
}

func (h *harness) activities(challengeID uuid.UUID) []actRow {
	h.t.Helper()
	rows, err := h.env.Pool.Query(context.Background(),
		`SELECT kind, actor_kind, data FROM activities WHERE challenge_id = $1 ORDER BY id`, challengeID)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	var out []actRow
	for rows.Next() {
		var a actRow
		var data []byte
		if err := rows.Scan(&a.Kind, &a.Actor, &data); err != nil {
			h.t.Fatal(err)
		}
		_ = json.Unmarshal(data, &a.Data)
		out = append(out, a)
	}
	return out
}

func kinds(acts []actRow) []string {
	out := make([]string, 0, len(acts))
	for _, a := range acts {
		out = append(out, a.Kind)
	}
	return out
}

func (h *harness) exec(sql string, args ...any) {
	h.t.Helper()
	if _, err := h.env.Pool.Exec(context.Background(), sql, args...); err != nil {
		h.t.Fatalf("exec %q: %v", sql, err)
	}
}

func (h *harness) competition() api.Competition {
	h.t.Helper()
	var c api.Competition
	h.env.AsUser(h.owner).Get("/competitions/" + h.compID.String()).Expect(200).JSON(&c)
	return c
}

type attRow struct {
	Name, Kind string
	ExternalID *string
	RemovedAt  *time.Time
}

func (h *harness) attachments(challengeID uuid.UUID) map[string]attRow {
	h.t.Helper()
	rows, err := h.env.Pool.Query(context.Background(),
		`SELECT name, kind, external_id, removed_at FROM attachments WHERE challenge_id = $1`, challengeID)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]attRow{}
	for rows.Next() {
		var a attRow
		if err := rows.Scan(&a.Name, &a.Kind, &a.ExternalID, &a.RemovedAt); err != nil {
			h.t.Fatal(err)
		}
		out[a.Name] = a
	}
	return out
}

func TestInitialImport(t *testing.T) {
	h := newHarness(t)
	comp := h.competition()
	if comp.LastSyncStatus == nil || *comp.LastSyncStatus != domain.SyncSucceeded || comp.LastSuccessfulSyncAt == nil {
		t.Fatalf("competition after initial import: status=%v error=%v", comp.LastSyncStatus, comp.LastSyncError)
	}
	if comp.Integration == nil || !comp.Integration.HasCredentials || comp.Integration.AuthMode != domain.AuthModeToken {
		t.Fatalf("integration = %+v", comp.Integration)
	}
	if comp.ChallengeCount != 3 || comp.NextSyncAt == nil {
		t.Fatalf("challenge_count = %d, next_sync_at = %v", comp.ChallengeCount, comp.NextSyncAt)
	}
	var meta map[string]any
	_ = json.Unmarshal(comp.ProviderMetadata, &meta)
	if meta["account_mode"] != "teams" || meta["account_name"] != "centrum-team" {
		t.Errorf("provider_metadata = %v", meta)
	}

	var st api.SyncStatus
	h.env.AsUser(h.owner).Get("/competitions/" + h.compID.String() + "/sync").Expect(200).JSON(&st)
	if st.CurrentRun != nil || len(st.RecentRuns) != 1 {
		t.Fatalf("sync status = %+v", st)
	}
	run := st.RecentRuns[0]
	if run.Trigger != domain.SyncTriggerInitial || run.Status != domain.SyncSucceeded || run.TriggeredBy == nil ||
		run.TriggeredBy.ID != h.owner.ID || run.FinishedAt == nil {
		t.Fatalf("initial run = %+v", run)
	}
	if s := run.Stats; s.ChallengesTotal != 3 || s.ChallengesCreated != 3 || s.ChallengesLocked != 1 || s.AttachmentsChanged != 2 {
		t.Fatalf("initial stats = %+v", s)
	}

	chs := h.challenges()
	if len(chs) != 3 {
		t.Fatalf("imported %d challenges, want 3 (hidden and locked ones skipped)", len(chs))
	}
	web := chs[h.ext("web-warmup")]
	if web.Name != "web-warmup" || web.Category != "web" || web.Points != 100 || !strings.Contains(web.Description, "warm-up") ||
		web.ConnectionInfo != "http://web.ctfd.test:8080" || !slices.Equal(web.Tags, []string{"easy"}) ||
		web.Official != "unsolved" || web.Status != "unsolved" || web.Presence != "present" || web.ProviderSyncedAt == nil {
		t.Fatalf("web-warmup = %+v", web)
	}
	atts := h.attachments(web.ID)
	if a, ok := atts["readme.txt"]; !ok || a.Kind != "provider" || a.ExternalID == nil ||
		*a.ExternalID != "/files/d34deee0f98a0ecb/readme.txt" || a.RemovedAt != nil {
		t.Fatalf("attachments = %+v", atts)
	}
	acts := h.activities(web.ID)
	if len(acts) != 1 || acts[0].Kind != "challenge.created" || acts[0].Actor != "system" || acts[0].Data["source"] != "sync" {
		t.Fatalf("activities = %+v", acts)
	}
}

func TestSyncUpdatesProviderFieldsOnly(t *testing.T) {
	h := newHarness(t)
	before := h.challenges()
	web, rev := before[h.ext("web-warmup")], before[h.ext("rev-me")]

	// Collaboration data that synchronisation must never touch.
	agent := h.env.CreateAgent(h.teamID, h.owner, "solver")
	h.env.JoinHuman(web.ID, h.owner.ID)
	h.env.JoinAgent(web.ID, agent.ID)
	// Imported challenges are solved through synchronisation only.
	h.env.AsUser(h.owner).Patch("/challenges/"+web.ID.String(), map[string]any{"status": "solved"}).ExpectProblem(409, "provider-managed")
	h.env.AsUser(h.owner).Put("/agents/"+agent.ID.String()+"/assignment", map[string]any{"challenge_id": web.ID}).Expect(200)
	findingAt := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	h.exec(`INSERT INTO messages (id, team_id, challenge_id, origin_challenge_id, seq, sender_kind, sender_agent_id, kind, content, created_at)
	        VALUES ($1, $2, $3, $3, 1, 'agent', $4, 'finding', 'heap leak at 0x10', $5)`,
		uuid.Must(uuid.NewV7()), h.teamID, web.ID, agent.ID, findingAt)
	h.exec(`UPDATE challenges SET message_seq = 1, last_finding_at = $2 WHERE id = $1`, web.ID, findingAt)
	h.exec(`INSERT INTO attachments (id, challenge_id, kind, name, uploaded_by_kind, uploaded_by_agent_id, storage_path)
	        VALUES ($1, $2, 'artifact', 'exploit.py', 'agent', $3, 'artifacts/aa/aa')`, uuid.Must(uuid.NewV7()), web.ID, agent.ID)

	h.fake.Update(h.ids["web-warmup"], func(c *ctfdtest.Challenge) {
		c.Name = "web-warmup-v2"
		c.Value = 150
		c.Description = "New description."
		c.ConnectionInfo = "http://web2.ctfd.test"
		c.Tags = []string{"easy", "web"}
		c.Files = []ctfdtest.File{{Location: "aaaabbbbccccdddd/notes.txt", Content: []byte("notes")}}
	})
	run := h.sync()
	if run.Status != domain.SyncSucceeded || run.Trigger != domain.SyncTriggerManual {
		t.Fatalf("run = %+v", run)
	}
	if s := run.Stats; s.ChallengesUpdated != 1 || s.ChallengesCreated != 0 || s.AttachmentsChanged != 2 {
		t.Fatalf("stats = %+v", s)
	}

	after := h.challenges()
	w := after[h.ext("web-warmup")]
	if w.ID != web.ID || w.Name != "web-warmup-v2" || w.Points != 150 || w.Description != "New description." ||
		w.ConnectionInfo != "http://web2.ctfd.test" || !slices.Equal(w.Tags, []string{"easy", "web"}) {
		t.Fatalf("provider fields not updated: %+v", w)
	}
	var assigned *uuid.UUID
	_ = h.env.Pool.QueryRow(context.Background(), `SELECT assigned_challenge_id FROM agents WHERE id = $1`, agent.ID).Scan(&assigned)
	if assigned == nil || *assigned != web.ID {
		t.Fatalf("assignment changed by sync: %v", assigned)
	}
	if w.Status != "unsolved" || w.MessageSeq != 1 || w.LastFindingAt == nil || !w.LastFindingAt.Equal(findingAt) {
		t.Fatalf("collaboration fields changed: %+v", w)
	}
	var participants int
	_ = h.env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM challenge_participants WHERE challenge_id = $1 AND left_at IS NULL`, web.ID).Scan(&participants)
	if participants != 2 {
		t.Fatalf("participants = %d", participants)
	}
	atts := h.attachments(web.ID)
	if a := atts["readme.txt"]; a.RemovedAt == nil {
		t.Errorf("readme.txt should be marked removed: %+v", a)
	}
	if a, ok := atts["notes.txt"]; !ok || a.RemovedAt != nil || a.Kind != "provider" {
		t.Errorf("notes.txt = %+v", a)
	}
	if a, ok := atts["exploit.py"]; !ok || a.RemovedAt != nil {
		t.Errorf("artifact touched by sync: %+v", a)
	}

	acts := h.activities(web.ID)
	got := map[string]actRow{}
	for _, a := range acts {
		got[a.Kind] = a
		if strings.HasPrefix(a.Kind, "challenge.") && a.Kind != "challenge.status_changed" && a.Actor != "system" {
			t.Errorf("%s actor = %s, want system", a.Kind, a.Actor)
		}
	}
	if a := got["challenge.points_changed"]; a.Data["from"] != float64(100) || a.Data["to"] != float64(150) {
		t.Errorf("points_changed = %+v", a)
	}
	if _, ok := got["challenge.description_changed"]; !ok {
		t.Error("description_changed not recorded")
	}
	if a := got["challenge.connection_info_changed"]; a.Data["to"] != "http://web2.ctfd.test" {
		t.Errorf("connection_info_changed = %+v", a)
	}
	if a := got["challenge.updated"]; a.Data["source"] != "sync" || fmt.Sprint(a.Data["fields"]) != "[name tags]" || a.Data["from_name"] != "web-warmup" {
		t.Errorf("challenge.updated = %+v", a)
	}
	if a := got["challenge.attachments_changed"]; fmt.Sprint(a.Data["added"]) != "[notes.txt]" || fmt.Sprint(a.Data["removed"]) != "[readme.txt]" {
		t.Errorf("attachments_changed = %+v", a)
	}

	// Unchanged challenges keep updated_at but record the sync time.
	r := after[h.ext("rev-me")]
	if !r.UpdatedAt.Equal(rev.UpdatedAt) || !r.ProviderSyncedAt.After(*rev.ProviderSyncedAt) {
		t.Errorf("rev-me updated_at %v -> %v, synced %v -> %v", rev.UpdatedAt, r.UpdatedAt, rev.ProviderSyncedAt, r.ProviderSyncedAt)
	}
	if acts := h.activities(rev.ID); len(acts) != 1 {
		t.Errorf("unchanged challenge got activities: %v", kinds(acts))
	}

	// A no-op sync records nothing new.
	n := len(h.activities(web.ID))
	if run := h.sync(); run.Stats.ChallengesUpdated != 0 || run.Stats.AttachmentsChanged != 0 {
		t.Errorf("no-op sync stats = %+v", run.Stats)
	}
	if len(h.activities(web.ID)) != n {
		t.Error("no-op sync recorded activities")
	}
}

func TestMissingAndRestored(t *testing.T) {
	h := newHarness(t)
	rev := h.challenges()[h.ext("rev-me")]
	h.env.JoinHuman(rev.ID, h.owner.ID)

	h.fake.Update(h.ids["rev-me"], func(c *ctfdtest.Challenge) { c.State = "hidden" })
	run := h.sync()
	if run.Stats.ChallengesMissing != 1 {
		t.Fatalf("stats = %+v", run.Stats)
	}
	if c := h.challenges()[h.ext("rev-me")]; c.Presence != "missing" || c.Name != "rev-me" {
		t.Fatalf("rev-me = %+v", c)
	}
	var list api.List[api.ChallengeSummary]
	h.env.AsUser(h.owner).Get("/competitions/" + h.compID.String() + "/challenges?include_missing=false").Expect(200).JSON(&list)
	if len(list.Items) != 2 {
		t.Fatalf("include_missing=false returned %d", len(list.Items))
	}
	h.env.AsUser(h.owner).Get("/competitions/" + h.compID.String() + "/challenges").Expect(200).JSON(&list)
	if len(list.Items) != 3 {
		t.Fatalf("default list returned %d", len(list.Items))
	}
	if c := h.competition(); c.ChallengeCount != 2 {
		t.Errorf("challenge_count = %d (missing ones are not counted)", c.ChallengeCount)
	}

	// Still missing: no duplicate activity.
	h.sync()
	h.fake.Update(h.ids["rev-me"], func(c *ctfdtest.Challenge) { c.State = "visible" })
	run = h.sync()
	if run.Stats.ChallengesRestored != 1 {
		t.Fatalf("stats = %+v", run.Stats)
	}
	c := h.challenges()[h.ext("rev-me")]
	if c.Presence != "present" || c.ID != rev.ID {
		t.Fatalf("rev-me = %+v", c)
	}
	if got := kinds(h.activities(rev.ID)); !slices.Equal(got, []string{"challenge.created", "challenge.missing", "challenge.restored"}) {
		t.Fatalf("activities = %v", got)
	}
	var participants int
	_ = h.env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM challenge_participants WHERE challenge_id = $1`, rev.ID).Scan(&participants)
	if participants != 1 {
		t.Fatalf("participants = %d", participants)
	}
}

func TestFailureKeepsPreviousData(t *testing.T) {
	h := newHarness(t)
	before := h.competition()
	chs := h.challenges()

	// The listing fails: nothing may be marked missing.
	h.fake.Lock(func(s *ctfdtest.Server) { s.Fail["/api/v1/challenges"] = 500 })
	run := h.sync()
	if run.Status != domain.SyncFailed || run.Error == nil || !strings.Contains(*run.Error, "unreachable") && !strings.Contains(*run.Error, "500") {
		t.Fatalf("run = %+v (error %v)", run, deref(run.Error))
	}
	after := h.challenges()
	for ext, c := range chs {
		if a := after[ext]; a.Presence != "present" || a.Description != c.Description || a.Points != c.Points {
			t.Fatalf("challenge %s changed by a failed run: %+v", ext, a)
		}
	}
	comp := h.competition()
	if comp.LastSyncStatus == nil || *comp.LastSyncStatus != domain.SyncFailed || comp.LastSyncError == nil ||
		!comp.LastSuccessfulSyncAt.Equal(*before.LastSuccessfulSyncAt) || comp.ChallengeCount != 3 {
		t.Fatalf("competition after failure = %+v", comp)
	}
	first := comp.NextSyncAt.Sub(*comp.LastSyncFinishedAt)
	if first < 59*time.Second {
		t.Fatalf("next sync after 1 failure in %v", first)
	}

	// Authentication failure; the delay backs off.
	h.fake.Lock(func(s *ctfdtest.Server) { delete(s.Fail, "/api/v1/challenges"); s.Token = "rotated" })
	run = h.sync()
	if run.Status != domain.SyncFailed || !strings.Contains(deref(run.Error), "uthentication") {
		t.Fatalf("auth failure run error = %q", deref(run.Error))
	}
	comp = h.competition()
	if second := comp.NextSyncAt.Sub(*comp.LastSyncFinishedAt); second < 2*first-time.Second {
		t.Fatalf("backoff: %v then %v", first, second)
	}
	if strings.Contains(string(h.env.AsUser(h.owner).Get("/competitions/"+h.compID.String()+"/sync").Expect(200).Body), "test-token") {
		t.Fatal("credentials leaked")
	}

	// Recovery.
	h.fake.Lock(func(s *ctfdtest.Server) { s.Token = "test-token" })
	if run = h.sync(); run.Status != domain.SyncSucceeded {
		t.Fatalf("recovery run = %+v", run)
	}
	comp = h.competition()
	if comp.LastSyncError != nil || !comp.LastSuccessfulSyncAt.After(*before.LastSuccessfulSyncAt) {
		t.Fatalf("competition after recovery = %+v", comp)
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestOfficialSolveKeepsInternalStatus(t *testing.T) {
	h := newHarness(t)
	web := h.challenges()[h.ext("web-warmup")]
	solvedAt := time.Date(2026, 12, 4, 7, 50, 42, 685770000, time.UTC)
	h.fake.Solve(h.ids["web-warmup"], solvedAt)

	run := h.sync()
	if run.Stats.SolvesUpdated != 1 {
		t.Fatalf("stats = %+v", run.Stats)
	}
	c := h.challenges()[h.ext("web-warmup")]
	if c.Official != "solved" || c.OfficialSolvedAt == nil || !c.OfficialSolvedAt.Equal(solvedAt) {
		t.Fatalf("official = %s at %v", c.Official, c.OfficialSolvedAt)
	}
	if c.Status != "unsolved" || c.SolvedAt != nil {
		t.Fatalf("internal status changed by an official solve: %+v", c)
	}
	acts := h.activities(web.ID)
	last := acts[len(acts)-1]
	if last.Kind != "challenge.official_solved" || last.Actor != "system" || last.Data["solved_at"] == nil {
		t.Fatalf("activities = %+v", acts)
	}
	comp := h.competition()
	if comp.Score == nil || *comp.Score != 100 || comp.OfficialSolvedCount != 1 || comp.InternalSolvedCount != 0 {
		t.Fatalf("score = %v, official %d, internal %d", comp.Score, comp.OfficialSolvedCount, comp.InternalSolvedCount)
	}

	// The prerequisite is met now: the locked challenge is imported.
	if run.Stats.ChallengesCreated != 1 || run.Stats.ChallengesLocked != 0 {
		t.Fatalf("locked challenge not imported after unlock: %+v", run.Stats)
	}
	if c, ok := h.challenges()[h.ext("locked-misc")]; !ok || c.Name != "locked-misc" {
		t.Fatalf("locked-misc = %+v", c)
	}

	// A provider-side unsolve updates the official status without an activity.
	n := len(acts)
	h.fake.Unsolve(h.ids["web-warmup"])
	h.sync()
	if c := h.challenges()[h.ext("web-warmup")]; c.Official != "unsolved" || c.OfficialSolvedAt != nil {
		t.Fatalf("after unsolve = %+v", c)
	}
	if got := len(h.activities(web.ID)); got != n {
		t.Fatalf("unsolve recorded %d activities", got-n)
	}
}

func TestHiddenChallengeReleased(t *testing.T) {
	h := newHarness(t)
	h.fake.Update(h.ids["secret-crypto"], func(c *ctfdtest.Challenge) { c.State = "visible" })
	run := h.sync()
	if run.Stats.ChallengesCreated != 1 {
		t.Fatalf("stats = %+v", run.Stats)
	}
	c, ok := h.challenges()[h.ext("secret-crypto")]
	if !ok || c.Category != "crypto" || c.Points != 200 {
		t.Fatalf("secret-crypto = %+v", c)
	}
	if acts := h.activities(c.ID); len(acts) != 1 || acts[0].Kind != "challenge.created" {
		t.Fatalf("activities = %+v", acts)
	}
}

func TestDetailErrorKeepsDetails(t *testing.T) {
	h := newHarness(t)
	heap := h.challenges()[h.ext("heap-of-trouble")]
	h.fake.Lock(func(s *ctfdtest.Server) {
		s.Fail["/api/v1/challenges/"+h.ext("heap-of-trouble")] = 403
	})
	h.fake.Update(h.ids["heap-of-trouble"], func(c *ctfdtest.Challenge) { c.Value = 500 })
	run := h.sync()
	if run.Status != domain.SyncSucceeded || run.Stats.DetailErrors != 1 || len(run.Stats.Warnings) == 0 {
		t.Fatalf("run = %+v", run)
	}
	c := h.challenges()[h.ext("heap-of-trouble")]
	if c.Description != heap.Description || c.ConnectionInfo != heap.ConnectionInfo || c.Presence != "present" {
		t.Fatalf("details lost: %+v", c)
	}
	if c.Points != 500 {
		t.Fatalf("listing data not applied: points %d", c.Points)
	}
	if a := h.attachments(heap.ID)["chall.bin"]; a.RemovedAt != nil {
		t.Fatal("files of a partial challenge were removed")
	}
}

func TestAdvisoryLock(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	conn, err := h.env.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	k1, k2 := compsync.LockKeys(h.compID)
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1, $2)", k1, k2); err != nil {
		t.Fatal(err)
	}
	if _, err := h.engine.SyncNow(ctx, h.compID, domain.SyncTriggerManual, nil); !errors.Is(err, compsync.ErrInProgress) {
		t.Fatalf("SyncNow under a held lock: %v", err)
	}
	h.env.AsUser(h.owner).Post("/competitions/"+h.compID.String()+"/sync", nil).ExpectProblem(409, "sync-in-progress")
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_unlock($1, $2)", k1, k2); err != nil {
		t.Fatal(err)
	}
	if run := h.sync(); run.Status != domain.SyncSucceeded {
		t.Fatalf("run after unlock = %+v", run)
	}
	var runs int
	_ = h.env.Pool.QueryRow(ctx, `SELECT count(*) FROM competition_sync_runs WHERE competition_id = $1`, h.compID).Scan(&runs)
	if runs != 2 {
		t.Fatalf("runs = %d, want 2 (rejected attempts leave no run)", runs)
	}
}

func TestManualTriggerEndpoint(t *testing.T) {
	h := newHarness(t)
	var run api.SyncRun
	h.env.AsUser(h.owner).Post("/competitions/"+h.compID.String()+"/sync", nil).Expect(202).JSON(&run)
	if run.Status != domain.SyncRunning || run.Trigger != domain.SyncTriggerManual || run.TriggeredBy == nil {
		t.Fatalf("started run = %+v", run)
	}
	h.engine.Wait()
	var st api.SyncStatus
	h.env.AsUser(h.owner).Get("/competitions/" + h.compID.String() + "/sync?limit=1").Expect(200).JSON(&st)
	if len(st.RecentRuns) != 1 || st.RecentRuns[0].ID != run.ID || st.RecentRuns[0].Status != domain.SyncSucceeded {
		t.Fatalf("sync status = %+v", st)
	}

	// Agents may read the status but not trigger.
	agent := h.env.CreateAgent(h.teamID, h.owner, "reader")
	tok := h.env.CreateAgentToken(agent.ID)
	h.env.AsAgent(tok).Get("/competitions/" + h.compID.String() + "/sync").Expect(200)
	h.env.AsAgent(tok).Post("/competitions/"+h.compID.String()+"/sync", nil).Expect(403)

	// Archived competitions are not syncable.
	h.env.AsUser(h.owner).Delete("/competitions/" + h.compID.String()).Expect(204)
	h.env.AsUser(h.owner).Post("/competitions/"+h.compID.String()+"/sync", nil).ExpectProblem(409, "not-syncable")
	if c := h.competition(); c.NextSyncAt != nil || c.ArchivedAt == nil {
		t.Fatalf("archived competition = %+v", c)
	}
}

func TestScheduler(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	// An interrupted run of a crashed process is failed on start-up.
	stale := uuid.Must(uuid.NewV7())
	h.exec(`INSERT INTO competition_sync_runs (id, competition_id, trigger, status) VALUES ($1, $2, 'scheduled', 'running')`, stale, h.compID)
	h.exec(`UPDATE competitions SET next_sync_at = now() - interval '1 second' WHERE id = $1`, h.compID)
	h.engine.Tick = 50 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- h.engine.Run(ctx) }()

	deadline := time.Now().Add(15 * time.Second)
	for {
		var n int
		_ = h.env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM competition_sync_runs
			WHERE competition_id = $1 AND trigger = 'scheduled' AND status = 'succeeded'`, h.compID).Scan(&n)
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatal("the scheduler did not run the due competition")
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var status, msg string
	_ = h.env.Pool.QueryRow(context.Background(), `SELECT status, coalesce(error, '') FROM competition_sync_runs WHERE id = $1`, stale).Scan(&status, &msg)
	if status != "failed" || !strings.Contains(msg, "Interrupted") {
		t.Fatalf("stale run = %s %q", status, msg)
	}
	c := h.competition()
	if c.NextSyncAt == nil || c.NextSyncAt.Before(time.Now().Add(30*time.Second)) {
		t.Fatalf("next_sync_at = %v", c.NextSyncAt)
	}
}
