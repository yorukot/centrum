package avatar_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/avatar"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// scene is a team with activity in every place a user object is serialised.
type scene struct {
	env          *testutil.Env
	fx           testutil.Fixture
	bob          testutil.User
	emails       map[string]string // user ID -> email
	competition  uuid.UUID         // created through the API (created_by set)
	messageID    uuid.UUID         // the agent's finding
	replyID      uuid.UUID         // Bob's request (the agent has a receipt for it)
	inviteTeamID uuid.UUID
}

func newScene(t *testing.T, opts ...testutil.Option) *scene {
	env := testutil.New(t, opts...)
	fx := env.NewFixture()
	bob := env.CreateUser("bob")
	env.AddMember(fx.TeamID, bob, domain.RoleMember)
	s := &scene{env: env, fx: fx, bob: bob, emails: map[string]string{
		fx.Owner.ID.String(): fx.Owner.Email, bob.ID.String(): bob.Email,
	}}
	owner, member, agent := env.AsUser(fx.Owner), env.AsUser(bob), env.AsAgent(fx.AgentToken)
	ch := "/challenges/" + fx.ChallengeID.String()

	env.JoinAgent(fx.ChallengeID, fx.Agent.ID)
	env.JoinHuman(fx.ChallengeID, bob.ID)
	var msg api.Message
	agent.Post(ch+"/messages", map[string]any{"content": "canary at 0x48", "kind": "finding"}).Expect(http.StatusCreated).JSON(&msg)
	s.messageID = msg.ID
	var reply api.Message
	member.Post(ch+"/messages", map[string]any{"content": "can someone check libc?", "kind": "request", "reply_to_id": msg.ID}).
		Expect(http.StatusCreated).JSON(&reply)
	s.replyID = reply.ID
	agent.Get(ch + "/inbox").Expect(http.StatusOK) // receipts

	env.Pool.Exec(t.Context(), `INSERT INTO attachments (id, challenge_id, kind, name, size, content_type, sha256, storage_path,
		uploaded_by_kind, uploaded_by_user_id) VALUES ($1, $2, 'artifact', 'notes.txt', 3, 'text/plain', 'abc', 'artifacts/x', 'human', $3)`,
		uuid.Must(uuid.NewV7()), fx.ChallengeID, bob.ID)
	env.Pool.Exec(t.Context(), `INSERT INTO activities (id, team_id, competition_id, challenge_id, actor_kind, actor_user_id, kind, data)
		VALUES ($1, $2, $3, $4, 'human', $5, 'challenge.updated', '{"fields":["description"]}')`,
		uuid.Must(uuid.NewV7()), fx.TeamID, fx.CompetitionID, fx.ChallengeID, fx.Owner.ID)

	var comp struct {
		ID uuid.UUID `json:"id"`
	}
	owner.Post("/competitions", map[string]any{"team_id": fx.TeamID, "name": "Live CTF", "provider_kind": "manual"}).
		Expect(http.StatusCreated).JSON(&comp)
	s.competition = comp.ID
	owner.Post("/teams/"+fx.TeamID.String()+"/invites", map[string]any{}).Expect(http.StatusCreated)
	owner.Post("/agents/"+fx.Agent.ID.String()+"/tokens", map[string]any{"name": "second"}).Expect(http.StatusCreated)
	member.Post("/prompts", map[string]any{"team_id": fx.TeamID, "title": "Recon", "content": "Enumerate first."}).Expect(http.StatusCreated)
	return s
}

// userObjects walks a JSON document and returns every object that has a
// display_name: the user objects (User and UserRef).
func userObjects(v any, out *[]map[string]any) {
	switch x := v.(type) {
	case map[string]any:
		if _, ok := x["display_name"]; ok {
			*out = append(*out, x)
		}
		for _, e := range x {
			userObjects(e, out)
		}
	case []any:
		for _, e := range x {
			userObjects(e, out)
		}
	}
}

func (s *scene) endpoints() []struct {
	name   string
	client *testutil.Client
	path   string
	email  bool // full User objects (with the email) are expected here
} {
	fx := s.fx
	owner, agent := s.env.AsUser(fx.Owner), s.env.AsAgent(fx.AgentToken)
	ch := "/challenges/" + fx.ChallengeID.String()
	team := fx.TeamID.String()
	return []struct {
		name   string
		client *testutil.Client
		path   string
		email  bool
	}{
		{"me (human)", owner, "/me", true},
		{"me (agent): agent owner", agent, "/me", false},
		{"team members", owner, "/teams/" + team + "/members", true},
		{"team invites: created_by", owner, "/teams/" + team + "/invites", false},
		{"competition: created_by", owner, "/competitions/" + s.competition.String(), false},
		{"challenge: participants, last finding sender", owner, ch, false},
		{"challenge list", owner, "/competitions/" + fx.CompetitionID.String() + "/challenges", false},
		{"participants", owner, ch + "/participants", false},
		{"messages: senders, reply excerpts", owner, ch + "/messages", false},
		{"message", agent, ch + "/messages/" + s.messageID.String(), false},
		{"receipts: agent owners", owner, ch + "/messages/" + s.replyID.String() + "/receipts", false},
		{"agent inbox", agent, ch + "/inbox?after=0", false},
		{"activities: actors", owner, ch + "/activities", false},
		{"attachments: uploaders", owner, ch + "/attachments", false},
		{"agents: owners", owner, "/agents?team_id=" + team, false},
		{"agent", owner, "/agents/" + fx.Agent.ID.String(), false},
		{"agent tokens: created_by", owner, "/agents/" + fx.Agent.ID.String() + "/tokens", false},
		{"prompts: authors", owner, "/prompts?team_id=" + team, false},
	}
}

func TestAvatarURLOnEveryUserObject(t *testing.T) {
	s := newScene(t)
	total := 0
	for _, ep := range s.endpoints() {
		res := ep.client.Get(ep.path).Expect(http.StatusOK)
		var doc any
		res.JSON(&doc)
		var users []map[string]any
		userObjects(doc, &users)
		if len(users) == 0 {
			t.Errorf("%s (%s): no user objects in %s", ep.name, ep.path, res.Body)
			continue
		}
		for _, u := range users {
			id, _ := u["id"].(string)
			email, known := s.emails[id]
			if !known {
				t.Errorf("%s: unexpected user %v", ep.name, u)
				continue
			}
			if got, ok := u["avatar_url"].(string); !ok || got != avatar.GravatarURL(email) {
				t.Errorf("%s: user %s avatar_url = %#v, want %s", ep.name, id, u["avatar_url"], avatar.GravatarURL(email))
			}
			if _, hasEmail := u["email"]; hasEmail != ep.email {
				t.Errorf("%s: user object %v: email present = %v, want %v", ep.name, u, hasEmail, ep.email)
			}
		}
		total += len(users)
	}
	t.Logf("checked %d user objects", total)
}

func TestAvatarURLNullWhenDisabled(t *testing.T) {
	s := newScene(t, testutil.WithConfig(func(c *config.Config) { c.Gravatar = false }))
	for _, ep := range s.endpoints() {
		var doc any
		ep.client.Get(ep.path).Expect(http.StatusOK).JSON(&doc)
		var users []map[string]any
		userObjects(doc, &users)
		for _, u := range users {
			if v, ok := u["avatar_url"]; !ok || v != nil {
				t.Errorf("%s: avatar_url = %#v, want null", ep.name, v)
			}
		}
	}
}

func TestAvatarURLInRealtimeEvents(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	env.JoinAgent(fx.ChallengeID, fx.Agent.ID)
	sub := env.Deps.Broker.Subscribe(fx.TeamID)
	defer sub.Close()
	ch := "/challenges/" + fx.ChallengeID.String() + "/messages"
	env.AsUser(fx.Owner).Post(ch, map[string]any{"content": "hello", "kind": "discussion"}).Expect(http.StatusCreated)
	env.AsAgent(fx.AgentToken).Post(ch, map[string]any{"content": "hi", "kind": "progress"}).Expect(http.StatusCreated)

	want := avatar.GravatarURL(fx.Owner.Email)
	seen := 0
	deadline := time.After(3 * time.Second)
	for seen < 2 {
		select {
		case ev := <-sub.Events():
			b, err := json.Marshal(ev)
			if err != nil {
				t.Fatal(err)
			}
			var doc any
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			var users []map[string]any
			userObjects(doc, &users)
			for _, u := range users {
				if u["avatar_url"] != want {
					t.Errorf("%s: avatar_url = %#v, want %s", ev.Type, u["avatar_url"], want)
				}
			}
			if strings.HasPrefix(string(ev.Type), "message.") {
				if len(users) == 0 {
					t.Errorf("%s carries no user object: %s", ev.Type, b)
				}
				seen++
			}
		case <-deadline:
			t.Fatalf("saw %d message events", seen)
		}
	}
}
