package team_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func teamPath(id uuid.UUID, rest string) string { return "/teams/" + id.String() + rest }

func TestTeamLifecycle(t *testing.T) {
	env := testutil.New(t)
	alice := env.CreateUser("alice")
	teamID := env.CreateTeam(alice, "Red Team")
	c := env.AsUser(alice)

	var got api.Team
	c.Get(teamPath(teamID, "")).Expect(http.StatusOK).JSON(&got)
	if got.Name != "Red Team" || got.Role != domain.RoleOwner || got.MemberCount != 1 {
		t.Fatalf("unexpected team: %+v", got)
	}

	var renamed api.Team
	c.Patch(teamPath(teamID, ""), map[string]any{"name": "  Blue Team "}).Expect(http.StatusOK).JSON(&renamed)
	if renamed.Name != "Blue Team" {
		t.Fatalf("rename failed: %+v", renamed)
	}
	c.Patch(teamPath(teamID, ""), map[string]any{}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	c.Patch(teamPath(teamID, ""), map[string]any{"name": ""}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	var me api.Me
	c.Get("/me").Expect(http.StatusOK).JSON(&me)
	if len(me.Teams) != 1 || me.Teams[0].Name != "Blue Team" || *me.Teams[0].Role != domain.RoleOwner ||
		me.Workspace == nil || me.Workspace.ID != teamID || me.Workspace.Name != "Blue Team" {
		t.Fatalf("me teams: %+v, workspace %+v", me.Teams, me.Workspace)
	}

	// Teams are neither created nor listed through the API (single workspace).
	c.Get("/teams").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	c.Post("/teams", map[string]any{"name": "Second"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
}

func TestTeamIsolation(t *testing.T) {
	env := testutil.New(t)
	alice := env.CreateUser("alice")
	mallory := env.CreateUser("mallory")
	teamID := env.CreateTeam(alice, "Alice's")
	m := env.AsUser(mallory)

	// Other teams are invisible: always 404, never 403.
	m.Get(teamPath(teamID, "")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Patch(teamPath(teamID, ""), map[string]any{"name": "pwned"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Get(teamPath(teamID, "/members")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Get(teamPath(teamID, "/invites")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Post(teamPath(teamID, "/invites"), nil).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Delete(teamPath(teamID, "/members/"+alice.ID.String())).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	m.Get("/teams/not-a-uuid").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
}

func TestRolesAndMembers(t *testing.T) {
	env := testutil.New(t)
	owner := env.CreateUser("owner")
	admin := env.CreateUser("admin")
	member := env.CreateUser("member")
	teamID := env.CreateTeam(owner, "T")
	env.AddMember(teamID, admin, domain.RoleAdmin)
	env.AddMember(teamID, member, domain.RoleMember)
	o, a, m := env.AsUser(owner), env.AsUser(admin), env.AsUser(member)

	var members api.List[api.Member]
	m.Get(teamPath(teamID, "/members")).Expect(http.StatusOK).JSON(&members)
	if len(members.Items) != 3 || members.Items[0].Role != domain.RoleOwner {
		t.Fatalf("members: %+v", members.Items)
	}

	// Members cannot administer.
	m.Patch(teamPath(teamID, ""), map[string]any{"name": "x"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	m.Get(teamPath(teamID, "/invites")).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	m.Patch(teamPath(teamID, "/members/"+member.ID.String()), map[string]any{"role": "admin"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	m.Delete(teamPath(teamID, "/members/"+admin.ID.String())).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)

	// Admins manage members and admins but not owners.
	a.Patch(teamPath(teamID, ""), map[string]any{"name": "Renamed"}).Expect(http.StatusOK)
	var updated api.Member
	a.Patch(teamPath(teamID, "/members/"+member.ID.String()), map[string]any{"role": "admin"}).Expect(http.StatusOK).JSON(&updated)
	if updated.Role != domain.RoleAdmin || updated.User.ID != member.ID {
		t.Fatalf("updated member: %+v", updated)
	}
	a.Patch(teamPath(teamID, "/members/"+member.ID.String()), map[string]any{"role": "owner"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	a.Patch(teamPath(teamID, "/members/"+owner.ID.String()), map[string]any{"role": "member"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	a.Delete(teamPath(teamID, "/members/"+owner.ID.String())).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	a.Patch(teamPath(teamID, "/members/"+member.ID.String()), map[string]any{"role": "boss"}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	a.Patch(teamPath(teamID, "/members/"+uuid.New().String()), map[string]any{"role": "member"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)

	// The last owner can neither be demoted nor leave.
	o.Patch(teamPath(teamID, "/members/"+owner.ID.String()), map[string]any{"role": "admin"}).ExpectProblem(http.StatusConflict, httpapi.ProblemLastOwner)
	o.Delete(teamPath(teamID, "/members/"+owner.ID.String())).ExpectProblem(http.StatusConflict, httpapi.ProblemLastOwner)

	// With a second owner, the first one can step down.
	o.Patch(teamPath(teamID, "/members/"+admin.ID.String()), map[string]any{"role": "owner"}).Expect(http.StatusOK)
	o.Patch(teamPath(teamID, "/members/"+owner.ID.String()), map[string]any{"role": "member"}).Expect(http.StatusOK)

	// A member can leave on their own.
	plain := env.CreateUser("plain")
	env.AddMember(teamID, plain, domain.RoleMember)
	env.AsUser(plain).Delete(teamPath(teamID, "/members/"+plain.ID.String())).Expect(http.StatusNoContent)
	env.AsUser(plain).Get(teamPath(teamID, "")).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
}

func TestRemovingMemberDisablesTheirAgents(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	bob := env.CreateUser("bob")
	env.AddMember(fx.TeamID, bob, domain.RoleMember)
	agent := env.CreateAgent(fx.TeamID, bob, "bob-agent")
	token := env.CreateAgentToken(agent.ID)
	env.JoinAgent(fx.ChallengeID, agent.ID)
	env.JoinHuman(fx.ChallengeID, bob.ID)

	env.AsAgent(token).Get("/me").Expect(http.StatusOK)
	env.AsUser(fx.Owner).Delete(teamPath(fx.TeamID, "/members/"+bob.ID.String())).Expect(http.StatusNoContent)
	env.AsAgent(token).Get("/me").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemInvalidToken)

	ctx := context.Background()
	var archived, revoked bool
	if err := env.Pool.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM agents WHERE id = $1`, agent.ID).Scan(&archived); err != nil {
		t.Fatal(err)
	}
	if err := env.Pool.QueryRow(ctx, `SELECT bool_and(revoked_at IS NOT NULL) FROM agent_tokens WHERE agent_id = $1`, agent.ID).Scan(&revoked); err != nil {
		t.Fatal(err)
	}
	var open int
	if err := env.Pool.QueryRow(ctx, `SELECT count(*) FROM challenge_participants WHERE challenge_id = $1 AND left_at IS NULL AND (user_id = $2 OR agent_id = $3)`,
		fx.ChallengeID, bob.ID, agent.ID).Scan(&open); err != nil {
		t.Fatal(err)
	}
	if !archived || !revoked || open != 0 {
		t.Fatalf("archived=%v revoked=%v open participations=%d", archived, revoked, open)
	}
	// The owner's own agent is untouched.
	env.AsAgent(fx.AgentToken).Get("/me").Expect(http.StatusOK)
}

func TestInvites(t *testing.T) {
	env := testutil.New(t)
	owner := env.CreateUser("owner")
	teamID := env.CreateTeam(owner, "Invite Team")
	o := env.AsUser(owner)

	var inv api.Invite
	o.Post(teamPath(teamID, "/invites"), nil).Expect(http.StatusCreated).JSON(&inv)
	if inv.Role != domain.RoleMember || inv.Status != api.InviteValid || len(inv.Code) != 24 ||
		inv.URL != "http://centrum.test/invite/"+inv.Code || inv.CreatedBy == nil || inv.CreatedBy.ID != owner.ID {
		t.Fatalf("unexpected invite: %+v", inv)
	}
	if d := inv.ExpiresAt.Sub(inv.CreatedAt).Hours(); d < 167.9 || d > 168.1 {
		t.Fatalf("default expiry is %vh", d)
	}
	o.Post(teamPath(teamID, "/invites"), map[string]any{"role": "owner"}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	o.Post(teamPath(teamID, "/invites"), map[string]any{"expires_in_hours": 0}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	var pending api.List[api.Invite]
	o.Get(teamPath(teamID, "/invites")).Expect(http.StatusOK).JSON(&pending)
	if len(pending.Items) != 1 || pending.Items[0].ID != inv.ID {
		t.Fatalf("pending: %+v", pending.Items)
	}

	// Public preview, no authentication.
	var preview api.InvitePreview
	env.Anonymous().Get("/invites/" + inv.Code).Expect(http.StatusOK).JSON(&preview)
	if preview.Team.ID != teamID || preview.Team.Name != "Invite Team" || preview.Status != api.InviteValid {
		t.Fatalf("preview: %+v", preview)
	}
	env.Anonymous().Get("/invites/nope").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)

	// Accept requires a session.
	env.Anonymous().Post("/invites/"+inv.Code+"/accept", nil).ExpectProblem(http.StatusUnauthorized, httpapi.ProblemUnauthenticated)
	bob := env.CreateUser("bob")
	var joined api.Team
	env.AsUser(bob).Post("/invites/"+inv.Code+"/accept", nil).Expect(http.StatusOK).JSON(&joined)
	if joined.ID != teamID || joined.Role != domain.RoleMember || joined.MemberCount != 2 {
		t.Fatalf("joined: %+v", joined)
	}
	// Accepting again as a member is idempotent; anyone else gets 410.
	env.AsUser(bob).Post("/invites/"+inv.Code+"/accept", nil).Expect(http.StatusOK)
	env.AsUser(env.CreateUser("carol")).Post("/invites/"+inv.Code+"/accept", nil).ExpectProblem(http.StatusGone, httpapi.ProblemInviteUsed)
	env.Anonymous().Get("/invites/" + inv.Code).Expect(http.StatusOK).JSON(&preview)
	if preview.Status != api.InviteUsed {
		t.Fatalf("used invite preview status %q", preview.Status)
	}
	o.Get(teamPath(teamID, "/invites")).Expect(http.StatusOK).JSON(&pending)
	if len(pending.Items) != 0 {
		t.Fatalf("used invite still pending: %+v", pending.Items)
	}

	// Expired invites.
	var exp api.Invite
	o.Post(teamPath(teamID, "/invites"), map[string]any{"role": "admin", "expires_in_hours": 1}).Expect(http.StatusCreated).JSON(&exp)
	if _, err := env.Pool.Exec(context.Background(), `UPDATE team_invites SET expires_at = now() - interval '1 second' WHERE id = $1`, exp.ID); err != nil {
		t.Fatal(err)
	}
	env.AsUser(env.CreateUser("dave")).Post("/invites/"+exp.Code+"/accept", nil).ExpectProblem(http.StatusGone, httpapi.ProblemInviteExpired)

	// Revocation.
	var rev api.Invite
	o.Post(teamPath(teamID, "/invites"), nil).Expect(http.StatusCreated).JSON(&rev)
	o.Delete(teamPath(teamID, "/invites/"+rev.ID.String())).Expect(http.StatusNoContent)
	o.Delete(teamPath(teamID, "/invites/"+rev.ID.String())).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	env.AsUser(env.CreateUser("erin")).Post("/invites/"+rev.Code+"/accept", nil).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
}

func TestAgentsCannotUseTeamEndpoints(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	ag := env.AsAgent(fx.AgentToken)
	ag.Get(teamPath(fx.TeamID, "")).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Get(teamPath(fx.TeamID, "/members")).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Post(teamPath(fx.TeamID, "/invites"), nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Post("/invites/whatever/accept", nil).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
}
