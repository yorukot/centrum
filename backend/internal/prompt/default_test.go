package prompt_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func promptEvents(sub *realtime.Subscription) []uuid.UUID {
	var out []uuid.UUID
	for {
		select {
		case ev := <-sub.Events():
			if d, ok := ev.Data.(api.PromptEventData); ok && ev.Type == "prompt.updated" {
				out = append(out, d.PromptID)
			}
		case <-time.After(150 * time.Millisecond):
			return out
		}
	}
}

// defaults lists the prompts the client sees as its default (list and detail agree).
func defaults(t *testing.T, c *testutil.Client) []uuid.UUID {
	t.Helper()
	var l api.PromptList
	c.Get("/prompts").Expect(http.StatusOK).JSON(&l)
	var out []uuid.UUID
	for _, p := range l.Items {
		var full api.Prompt
		c.Get("/prompts/" + p.ID.String()).Expect(http.StatusOK).JSON(&full)
		if full.IsDefault != p.IsDefault {
			t.Fatalf("list and detail disagree on %s", p.ID)
		}
		if p.IsDefault {
			out = append(out, p.ID)
		}
	}
	return out
}

func TestDefaultPromptIsPerUser(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	bob := env.CreateUser("bob")
	env.AddMember(fx.TeamID, bob, domain.RoleMember)
	owner, b := env.AsUser(fx.Owner), env.AsUser(bob)
	sub := env.Deps.Broker.Subscribe(fx.TeamID)
	defer sub.Close()

	var p1, p2 api.Prompt
	owner.Post("/prompts", map[string]any{"title": "One", "content": "one", "is_default": true}).Expect(http.StatusCreated).JSON(&p1)
	b.Post("/prompts", map[string]any{"title": "Two", "content": "two"}).Expect(http.StatusCreated).JSON(&p2)
	if !p1.IsDefault || p2.IsDefault {
		t.Fatalf("created: %v %v", p1.IsDefault, p2.IsDefault)
	}
	promptEvents(sub)
	// Each user has their own default; another member's choice changes nothing for you.
	b.Patch("/prompts/"+p2.ID.String(), map[string]any{"is_default": true}).Expect(http.StatusOK)
	if got := defaults(t, b); !slices.Equal(got, []uuid.UUID{p2.ID}) {
		t.Fatalf("bob's defaults %v", got)
	}
	if got := defaults(t, owner); !slices.Equal(got, []uuid.UUID{p1.ID}) {
		t.Fatalf("owner's defaults %v", got)
	}
	// Switching replaces the caller's previous default; default-only changes publish nothing
	// and do not touch updated_by / updated_at.
	var after api.Prompt
	owner.Patch("/prompts/"+p2.ID.String(), map[string]any{"is_default": true}).Expect(http.StatusOK).JSON(&after)
	if got := defaults(t, owner); !slices.Equal(got, []uuid.UUID{p2.ID}) {
		t.Fatalf("owner's defaults after switching %v", got)
	}
	if !after.UpdatedAt.Equal(p2.UpdatedAt) || after.UpdatedBy == nil || after.UpdatedBy.ID != bob.ID {
		t.Fatalf("a default change edited the prompt: %+v", after)
	}
	if evs := promptEvents(sub); len(evs) != 0 {
		t.Fatalf("default-only changes published %v", evs)
	}
	// false clears only the caller's own default; on a prompt that is not theirs it is a no-op.
	owner.Patch("/prompts/"+p1.ID.String(), map[string]any{"is_default": false}).Expect(http.StatusOK)
	if got := defaults(t, owner); !slices.Equal(got, []uuid.UUID{p2.ID}) {
		t.Fatalf("clearing another prompt changed the default: %v", got)
	}
	owner.Patch("/prompts/"+p2.ID.String(), map[string]any{"is_default": false}).Expect(http.StatusOK)
	if got := defaults(t, owner); len(got) != 0 {
		t.Fatalf("owner's defaults after clearing %v", got)
	}
	if got := defaults(t, b); !slices.Equal(got, []uuid.UUID{p2.ID}) {
		t.Fatalf("bob's default changed: %v", got)
	}
	// An edit with is_default still publishes for the edit.
	owner.Patch("/prompts/"+p1.ID.String(), map[string]any{"title": "One!", "is_default": true}).Expect(http.StatusOK)
	if evs := promptEvents(sub); !slices.Equal(evs, []uuid.UUID{p1.ID}) {
		t.Fatalf("events after an edit %v", evs)
	}
	// Deleting a prompt removes it as anyone's default.
	owner.Delete("/prompts/" + p2.ID.String()).Expect(http.StatusNoContent)
	if got := defaults(t, b); len(got) != 0 {
		t.Fatalf("bob's defaults after delete %v", got)
	}
	if got := defaults(t, owner); !slices.Equal(got, []uuid.UUID{p1.ID}) {
		t.Fatalf("owner's defaults after delete %v", got)
	}
	env.AsAgent(fx.AgentToken).Patch("/prompts/"+p1.ID.String(), map[string]any{"is_default": true}).Expect(http.StatusForbidden)
}

func TestOwnerDefaultPromptEndsAgentsMd(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture() // fx.Agent is owned by fx.Owner
	admin := env.CreateUser("admin")
	env.AddMember(fx.TeamID, admin, domain.RoleAdmin)
	owner := env.AsUser(fx.Owner)
	agentsMd := func() api.AgentsMd {
		var md api.AgentsMd
		owner.Get("/agents/" + fx.Agent.ID.String() + "/agents-md").Expect(http.StatusOK).JSON(&md)
		return md
	}
	// Another member's default is not the owner's.
	env.AsUser(admin).Post("/prompts", map[string]any{"title": "Admin's", "content": "admin rules", "is_default": true}).
		Expect(http.StatusCreated)
	if md := agentsMd(); md.DefaultPrompt != nil || strings.Contains(md.Content, "## Instructions from your user") {
		t.Fatalf("another member's default used: %+v", md.DefaultPrompt)
	}
	content := "Work in **small steps**.\n\n- never brute-force the scoreboard"
	var p api.Prompt
	owner.Post("/prompts", map[string]any{"title": "House rules", "content": content, "is_default": true}).Expect(http.StatusCreated).JSON(&p)
	md := agentsMd()
	if md.DefaultPrompt == nil || md.DefaultPrompt.ID != p.ID || md.DefaultPrompt.Title != "House rules" ||
		!strings.HasSuffix(md.Content, "\n## Instructions from your user\n\n"+content+"\n") || strings.Contains(md.Content, "admin rules") {
		t.Fatalf("GET agents-md: %+v\n%s", md.DefaultPrompt, md.Content)
	}
	var created api.AgentTokenCreated
	owner.Post("/agents/"+fx.Agent.ID.String()+"/tokens", nil).Expect(http.StatusCreated).JSON(&created)
	if created.DefaultPrompt == nil || created.DefaultPrompt.ID != p.ID || !strings.HasSuffix(created.AgentsMd, content+"\n") ||
		strings.Count(created.AgentsMd, created.Secret) != 1 {
		t.Fatalf("createAgentToken: %+v", created.DefaultPrompt)
	}
	owner.Delete("/prompts/" + p.ID.String()).Expect(http.StatusNoContent)
	if md := agentsMd(); md.DefaultPrompt != nil || strings.Contains(md.Content, "Instructions from your user") {
		t.Fatal("deleted default still appended")
	}
}
