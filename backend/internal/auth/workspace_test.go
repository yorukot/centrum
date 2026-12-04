package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/auth"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func register(c *testutil.Client, name string, extra map[string]any) *testutil.Response {
	body := map[string]any{"email": name + "@example.com", "password": "password123", "display_name": name}
	for k, v := range extra {
		body[k] = v
	}
	return c.Post("/auth/register", body)
}

func countTeams(t *testing.T, env *testutil.Env) int {
	t.Helper()
	var n int
	if err := env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM teams`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWorkspaceBootstrapThenInviteOnly(t *testing.T) {
	env := testutil.New(t, testutil.WithConfig(func(c *config.Config) { c.WorkspaceName = "Pwn Club" }))
	if env.Deps.Config.AllowSignup {
		t.Fatal("CENTRUM_ALLOW_SIGNUP must default to false")
	}
	var info api.ServerInfo
	env.Anonymous().Get("/info").Expect(http.StatusOK).JSON(&info)
	if !info.SetupRequired || info.AllowSignup {
		t.Fatalf("fresh instance info: %+v", info)
	}

	// The first account creates the workspace and owns it, even with sign-up closed.
	alice := env.Anonymous()
	var me api.Me
	register(alice, "alice", nil).Expect(http.StatusCreated).JSON(&me)
	owner := domain.RoleOwner
	if me.Workspace == nil || me.Workspace.Name != "Pwn Club" || me.Workspace.Role == nil || *me.Workspace.Role != owner ||
		len(me.Teams) != 1 || me.Teams[0].ID != me.Workspace.ID {
		t.Fatalf("bootstrap me: %+v (workspace %+v)", me, me.Workspace)
	}
	ws := me.Workspace.ID
	alice.Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Workspace == nil || me.Workspace.ID != ws {
		t.Fatalf("GET /me workspace: %+v", me.Workspace)
	}
	env.Anonymous().Get("/info").Expect(http.StatusOK).JSON(&info)
	if info.SetupRequired {
		t.Fatal("setup_required after bootstrap")
	}

	// Later accounts need an invite.
	register(env.Anonymous(), "bob", nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemSignupDisabled)
	register(env.Anonymous(), "bob", map[string]any{"invite_code": "nope"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	var inv api.Invite
	alice.Post("/teams/"+ws.String()+"/invites", map[string]any{"role": "member"}).Expect(http.StatusCreated).JSON(&inv)
	register(env.Anonymous(), "bob", map[string]any{"invite_code": inv.Code}).Expect(http.StatusCreated).JSON(&me)
	if me.Workspace == nil || me.Workspace.ID != ws || *me.Workspace.Role != domain.RoleMember {
		t.Fatalf("invited me: %+v", me.Workspace)
	}
	if n := countTeams(t, env); n != 1 {
		t.Fatalf("%d teams, want 1", n)
	}
	// Renaming the workspace is PATCH /teams/{id}.
	alice.Patch("/teams/"+ws.String(), map[string]any{"name": "Renamed"}).Expect(http.StatusOK)
	alice.Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Workspace.Name != "Renamed" {
		t.Fatalf("renamed workspace: %+v", me.Workspace)
	}
}

func TestOpenSignupJoinsWorkspaceAsMember(t *testing.T) {
	env := testutil.New(t, testutil.WithConfig(func(c *config.Config) { c.AllowSignup = true }))
	var me api.Me
	alice := env.Anonymous()
	register(alice, "alice", nil).Expect(http.StatusCreated).JSON(&me)
	ws := me.Workspace.ID
	if me.Workspace.Name != "Centrum" || *me.Workspace.Role != domain.RoleOwner {
		t.Fatalf("bootstrap: %+v", me.Workspace)
	}
	register(env.Anonymous(), "bob", nil).Expect(http.StatusCreated).JSON(&me)
	if me.Workspace == nil || me.Workspace.ID != ws || *me.Workspace.Role != domain.RoleMember {
		t.Fatalf("open sign-up: %+v", me.Workspace)
	}
	// An invite still decides the role.
	var inv api.Invite
	alice.Post("/teams/"+ws.String()+"/invites", map[string]any{"role": "admin"}).Expect(http.StatusCreated).JSON(&inv)
	register(env.Anonymous(), "carol", map[string]any{"invite_code": inv.Code}).Expect(http.StatusCreated).JSON(&me)
	if *me.Workspace.Role != domain.RoleAdmin {
		t.Fatalf("invited admin: %+v", me.Workspace)
	}
	if n := countTeams(t, env); n != 1 {
		t.Fatalf("%d teams, want 1", n)
	}
}

// TestWorkspaceBootstrapRace holds the registration lock while several first
// registrations start on an empty instance, then releases it: exactly one
// becomes the owner, the others join as members (sign-up is closed), and
// there is one team.
func TestWorkspaceBootstrapRace(t *testing.T) {
	env := testutil.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, env.Pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, auth.WorkspaceBootstrapLockKey); err != nil {
		t.Fatal(err)
	}

	const n = 3 // stays within the smallest default pool (4 connections)
	type result struct {
		status int
		me     api.Me
		body   string
	}
	results := make([]result, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			res := register(env.Anonymous(), "racer"+strconv.Itoa(i), nil)
			results[i] = result{status: res.Status, body: string(res.Body)}
			_ = json.Unmarshal(res.Body, &results[i].me)
		})
	}
	// Wait until every registration waits for the lock, then let them go.
	for {
		var waiting int
		err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_locks
			WHERE locktype = 'advisory' AND NOT granted AND objid = $1::bigint::oid
			  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`,
			auth.WorkspaceBootstrapLockKey).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting == n {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, auth.WorkspaceBootstrapLockKey); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	owners, members := 0, 0
	for i, r := range results {
		if r.status != http.StatusCreated || r.me.Workspace == nil || r.me.Workspace.Role == nil {
			t.Fatalf("racer %d: %d %s", i, r.status, r.body)
		}
		switch *r.me.Workspace.Role {
		case domain.RoleOwner:
			owners++
		case domain.RoleMember:
			members++
		}
		if r.me.Workspace.ID != results[0].me.Workspace.ID {
			t.Fatalf("racers ended up in different workspaces")
		}
	}
	if owners != 1 || members != n-1 {
		t.Fatalf("owners=%d members=%d, want 1 and %d", owners, members, n-1)
	}
	if teams := countTeams(t, env); teams != 1 {
		t.Fatalf("%d teams, want 1", teams)
	}
	// A registration that starts after the bootstrap needs an invite again.
	register(env.Anonymous(), "late", nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemSignupDisabled)
}

// TestRemovedEndpoints: team creation/listing (single workspace), team search
// and the human inbox are gone.
func TestRemovedEndpoints(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	c := env.AsUser(fx.Owner)
	c.Get("/teams").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	c.Post("/teams", map[string]any{"name": "Second"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	c.Get("/search?team_id="+fx.TeamID.String()+"&q=heap").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	c.Get("/inbox?team_id="+fx.TeamID.String()).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	c.Put("/inbox/read", map[string]any{"team_id": fx.TeamID}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	// What stays: the workspace itself.
	c.Get("/teams/" + fx.TeamID.String()).Expect(http.StatusOK)
	if n := countTeams(t, env); n != 1 {
		t.Fatalf("%d teams", n)
	}
}

// TestTeamIDDefaultsToWorkspace: listing operations and create requests work
// without team_id; an explicit team_id is still accepted.
func TestTeamIDDefaultsToWorkspace(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	// A second (newer) team the owner also belongs to: the oldest stays the workspace.
	other := env.CreateUser("other")
	second := env.CreateTeam(other, "Second")
	env.AddMember(second, fx.Owner, domain.RoleMember)
	secondComp := env.CreateCompetition(second, "Elsewhere CTF")
	c := env.AsUser(fx.Owner)

	var me api.Me
	c.Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Workspace == nil || me.Workspace.ID != fx.TeamID || len(me.Teams) != 2 || me.Teams[0].ID != fx.TeamID {
		t.Fatalf("workspace %+v teams %+v", me.Workspace, me.Teams)
	}

	type idList struct {
		Items []struct {
			ID     string `json:"id"`
			TeamID string `json:"team_id"`
		} `json:"items"`
	}
	for _, path := range []string{"/competitions", "/agents", "/prompts"} {
		var l idList
		c.Get(path).Expect(http.StatusOK).JSON(&l)
		for _, it := range l.Items {
			if it.TeamID != fx.TeamID.String() {
				t.Errorf("%s without team_id listed %s of team %s", path, it.ID, it.TeamID)
			}
		}
		c.Get(path + "?team_id=" + second.String()).Expect(http.StatusOK)
	}
	var comps idList
	c.Get("/competitions").Expect(http.StatusOK).JSON(&comps)
	if len(comps.Items) != 1 || comps.Items[0].ID != fx.CompetitionID.String() {
		t.Fatalf("default competitions: %+v", comps)
	}
	c.Get("/competitions?team_id=" + second.String()).Expect(http.StatusOK).JSON(&comps)
	if len(comps.Items) != 1 || comps.Items[0].ID != secondComp.String() {
		t.Fatalf("explicit team_id competitions: %+v", comps)
	}

	// Create requests without team_id land in the workspace.
	var created struct {
		TeamID string `json:"team_id"`
	}
	c.Post("/competitions", map[string]any{"name": "Default CTF", "provider_kind": "manual"}).Expect(http.StatusCreated).JSON(&created)
	if created.TeamID != fx.TeamID.String() {
		t.Fatalf("competition created in %s", created.TeamID)
	}
	c.Post("/agents", map[string]any{"name": "default-agent"}).Expect(http.StatusCreated).JSON(&created)
	if created.TeamID != fx.TeamID.String() {
		t.Fatalf("agent created in %s", created.TeamID)
	}
	c.Post("/prompts", map[string]any{"title": "Default", "content": ""}).Expect(http.StatusCreated).JSON(&created)
	if created.TeamID != fx.TeamID.String() {
		t.Fatalf("prompt created in %s", created.TeamID)
	}

	// Agents default to their own team.
	var agents idList
	env.AsAgent(fx.AgentToken).Get("/competitions").Expect(http.StatusOK).JSON(&agents)
	if len(agents.Items) != 2 {
		t.Fatalf("agent competitions: %+v", agents)
	}
	// A human without a team has no default.
	env.AsUser(env.CreateUser("teamless")).Get("/prompts").ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
}
