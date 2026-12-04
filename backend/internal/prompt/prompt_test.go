package prompt_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/avatar"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/prompt"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

func TestPromptCRUD(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	bob := env.CreateUser("bob")
	env.AddMember(fx.TeamID, bob, domain.RoleMember)
	sub := env.Deps.Broker.Subscribe(fx.TeamID)
	defer sub.Close()
	owner, member := env.AsUser(fx.Owner), env.AsUser(bob)

	// Create (title trimmed, content kept verbatim).
	content := "# Pwn helper\n\nYou are a careful **exploit developer**.\n\n  - step one\n"
	var created api.Prompt
	owner.Post("/prompts", map[string]any{"team_id": fx.TeamID, "title": "  Pwn helper  ", "content": content}).
		Expect(http.StatusCreated).JSON(&created)
	if created.Title != "Pwn helper" || created.Content != content || created.TeamID != fx.TeamID {
		t.Fatalf("created = %+v", created)
	}
	if created.CreatedBy == nil || created.CreatedBy.ID != fx.Owner.ID || created.CreatedBy.DisplayName != "owner" ||
		created.UpdatedBy == nil || created.UpdatedBy.ID != fx.Owner.ID || !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("authorship = %+v / %+v", created.CreatedBy, created.UpdatedBy)
	}
	if created.CreatedBy.AvatarURL == nil || *created.CreatedBy.AvatarURL != avatar.GravatarURL(fx.Owner.Email) {
		t.Fatalf("created_by.avatar_url = %v", created.CreatedBy.AvatarURL)
	}
	expectEvent(t, sub, created.ID)

	// Read.
	var got api.Prompt
	member.Get("/prompts/" + created.ID.String()).Expect(http.StatusOK).JSON(&got)
	if got.Content != content || got.Title != "Pwn helper" {
		t.Fatalf("get = %+v", got)
	}

	// Any member edits; updated_by follows the editor, created_by stays.
	var edited api.Prompt
	member.Patch("/prompts/"+created.ID.String(), map[string]any{"content": "New body"}).Expect(http.StatusOK).JSON(&edited)
	if edited.Content != "New body" || edited.Title != "Pwn helper" || edited.CreatedBy.ID != fx.Owner.ID ||
		edited.UpdatedBy == nil || edited.UpdatedBy.ID != bob.ID || !edited.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("edited = %+v (updated_by %+v)", edited, edited.UpdatedBy)
	}
	expectEvent(t, sub, created.ID)
	member.Patch("/prompts/"+created.ID.String(), map[string]any{"title": "Renamed"}).Expect(http.StatusOK).JSON(&edited)
	if edited.Title != "Renamed" || edited.Content != "New body" {
		t.Fatalf("rename = %+v", edited)
	}
	expectEvent(t, sub, created.ID)

	// List shows the excerpt and authorship.
	var list api.List[api.PromptSummary]
	owner.Get("/prompts?team_id=" + fx.TeamID.String()).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 || list.NextCursor != nil {
		t.Fatalf("list = %+v", list)
	}
	if it := list.Items[0]; it.ID != created.ID || it.Title != "Renamed" || it.Excerpt != "New body" ||
		it.CreatedBy.ID != fx.Owner.ID || it.UpdatedBy.ID != bob.ID ||
		it.UpdatedBy.AvatarURL == nil || *it.UpdatedBy.AvatarURL != avatar.GravatarURL(bob.Email) {
		t.Fatalf("item = %+v", it)
	}
	// team_id may be omitted by a member of a single team.
	member.Get("/prompts").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 {
		t.Fatalf("list without team_id = %+v", list)
	}

	// Soft delete: gone everywhere, the row stays archived.
	member.Delete("/prompts/" + created.ID.String()).Expect(http.StatusNoContent)
	expectEvent(t, sub, created.ID)
	owner.Get("/prompts/"+created.ID.String()).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	owner.Patch("/prompts/"+created.ID.String(), map[string]any{"title": "x"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	owner.Delete("/prompts/"+created.ID.String()).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	owner.Get("/prompts?team_id=" + fx.TeamID.String()).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 0 {
		t.Fatalf("deleted prompt still listed: %+v", list)
	}
	var archived bool
	if err := env.Pool.QueryRow(t.Context(), `SELECT archived_at IS NOT NULL FROM prompts WHERE id = $1`, created.ID).Scan(&archived); err != nil || !archived {
		t.Fatalf("row archived = %v, %v", archived, err)
	}
}

func expectEvent(t *testing.T, sub *realtime.Subscription, promptID uuid.UUID) {
	t.Helper()
	select {
	case ev := <-sub.Events():
		data, ok := ev.Data.(api.PromptEventData)
		if ev.Type != realtime.TypePromptUpdated || !ok || data.PromptID != promptID || ev.ChallengeID != nil || ev.CompetitionID != nil {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no prompt.updated event")
	}
}

func TestPromptPermissionsAndIsolation(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	eve := env.CreateUser("eve")
	otherTeam := env.CreateTeam(eve, "Other")
	owner, outsider := env.AsUser(fx.Owner), env.AsUser(eve)

	var p api.Prompt
	owner.Post("/prompts", map[string]any{"team_id": fx.TeamID, "title": "Secret", "content": "x"}).Expect(http.StatusCreated).JSON(&p)
	path := "/prompts/" + p.ID.String()

	// Another team's member: 404 everywhere, never 403.
	outsider.Get(path).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	outsider.Patch(path, map[string]any{"title": "pwned"}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	outsider.Patch(path, map[string]any{"title": ""}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound) // 404 before 422
	outsider.Delete(path).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	outsider.Get("/prompts?team_id="+fx.TeamID.String()).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	outsider.Post("/prompts", map[string]any{"team_id": fx.TeamID, "title": "x", "content": ""}).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	var list api.List[api.PromptSummary]
	outsider.Get("/prompts?team_id=" + otherTeam.String()).Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 0 {
		t.Fatalf("other team sees %+v", list.Items)
	}
	owner.Get(path).Expect(http.StatusOK) // untouched
	owner.Get("/prompts/not-a-uuid").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	owner.Get("/prompts/"+uuid.NewString()).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)

	// A human in several teams defaults to the workspace (the oldest team).
	env.AddMember(otherTeam, fx.Owner, domain.RoleMember)
	env.AsUser(fx.Owner).Get("/prompts").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].ID != p.ID {
		t.Fatalf("default listing: %+v", list.Items)
	}

	// Agents: 403 agent-forbidden on every operation, even for their own team.
	ag := env.AsAgent(fx.AgentToken)
	ag.Get("/prompts").ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Post("/prompts", map[string]any{"team_id": fx.TeamID, "title": "x", "content": "y"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Get(path).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Patch(path, map[string]any{"title": "x"}).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	ag.Delete(path).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)

	// Anonymous: 401. Cookie writes without the CSRF header: 403 csrf.
	env.Anonymous().Get("/prompts").ExpectProblem(http.StatusUnauthorized, httpapi.ProblemUnauthenticated)
	env.AsUser(fx.Owner).WithoutCSRFHeader().Delete(path).ExpectProblem(http.StatusForbidden, httpapi.ProblemCSRF)
	owner.Get(path).Expect(http.StatusOK)
}

func TestPromptValidationAndLimits(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	c := env.AsUser(fx.Owner)
	create := func(body map[string]any) *testutil.Response { return c.Post("/prompts", body) }
	team := fx.TeamID

	// Boundaries: 200-character titles (counted in characters), 64 KiB content (bytes), empty content.
	var p api.Prompt
	create(map[string]any{"team_id": team, "title": strings.Repeat("é", 200), "content": strings.Repeat("a", prompt.MaxContentBytes)}).
		Expect(http.StatusCreated).JSON(&p)
	if len(p.Content) != 65536 {
		t.Fatalf("content length %d", len(p.Content))
	}
	create(map[string]any{"team_id": team, "title": "empty", "content": ""}).Expect(http.StatusCreated)

	fieldErr := func(res *testutil.Response, field string) {
		t.Helper()
		pr := res.ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
		for _, e := range pr.Errors {
			if e.Field == field {
				return
			}
		}
		t.Fatalf("no error for %s: %+v", field, pr.Errors)
	}
	fieldErr(create(map[string]any{"team_id": team, "title": strings.Repeat("x", 201), "content": ""}), "title")
	fieldErr(create(map[string]any{"team_id": team, "title": "   ", "content": ""}), "title")
	fieldErr(create(map[string]any{"team_id": team, "content": "no title"}), "title")
	fieldErr(create(map[string]any{"team_id": team, "title": "big", "content": strings.Repeat("a", prompt.MaxContentBytes+1)}), "content")
	// 65535 ASCII bytes + one 2-byte character = 65537 bytes but 65536 characters.
	fieldErr(create(map[string]any{"team_id": team, "title": "bytes", "content": strings.Repeat("a", prompt.MaxContentBytes-1) + "é"}), "content")
	fieldErr(create(map[string]any{"team_id": team, "title": "nul", "content": "a\x00b"}), "content")
	// team_id is optional (the workspace).
	var noTeam api.Prompt
	create(map[string]any{"title": "no team", "content": ""}).Expect(http.StatusCreated).JSON(&noTeam)
	if noTeam.TeamID != team {
		t.Fatalf("team_id defaulted to %s, want %s", noTeam.TeamID, team)
	}
	create(map[string]any{"team_id": team, "title": "x", "content": "", "extra": 1}).ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
	// Bodies over the 1 MiB JSON limit are refused before validation.
	create(map[string]any{"team_id": team, "title": "huge", "content": strings.Repeat("a", 2<<20)}).
		ExpectProblem(http.StatusRequestEntityTooLarge, httpapi.ProblemPayloadTooLarge)

	path := "/prompts/" + p.ID.String()
	fieldErr(c.Patch(path, map[string]any{}), "title")
	fieldErr(c.Patch(path, map[string]any{"title": ""}), "title")
	fieldErr(c.Patch(path, map[string]any{"content": strings.Repeat("a", prompt.MaxContentBytes+1)}), "content")
	var same api.Prompt
	c.Get(path).Expect(http.StatusOK).JSON(&same)
	if !same.UpdatedAt.Equal(p.UpdatedAt) || same.Title != p.Title {
		t.Fatal("a rejected PATCH changed the prompt")
	}
}

func TestPromptListPagination(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	c := env.AsUser(fx.Owner)
	var ids []uuid.UUID
	for i := range 5 {
		var p api.Prompt
		c.Post("/prompts", map[string]any{"team_id": fx.TeamID, "title": "p" + string(rune('a'+i)), "content": strings.Repeat("word ", 100)}).
			Expect(http.StatusCreated).JSON(&p)
		ids = append(ids, p.ID)
	}
	// Editing the oldest moves it to the front.
	c.Patch("/prompts/"+ids[0].String(), map[string]any{"content": "fresh"}).Expect(http.StatusOK)
	want := []uuid.UUID{ids[0], ids[4], ids[3], ids[2], ids[1]}

	var got []uuid.UUID
	url := "/prompts?limit=2&team_id=" + fx.TeamID.String()
	for pages := 0; ; pages++ {
		if pages > 5 {
			t.Fatal("pagination does not end")
		}
		var page api.List[api.PromptSummary]
		c.Get(url).Expect(http.StatusOK).JSON(&page)
		for _, it := range page.Items {
			got = append(got, it.ID)
			if it.ID != ids[0] && (len([]rune(it.Excerpt)) != 200 || !strings.HasSuffix(it.Excerpt, "…")) {
				t.Fatalf("excerpt %q", it.Excerpt)
			}
		}
		if page.NextCursor == nil {
			break
		}
		url = "/prompts?limit=2&team_id=" + fx.TeamID.String() + "&cursor=" + *page.NextCursor
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
	c.Get("/prompts?cursor=garbage").ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
	c.Get("/prompts?limit=0").ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
}

func TestExcerpt(t *testing.T) {
	cases := map[string]string{
		"":                         "",
		"  # Title\n\n  body\t ":   "# Title body",
		strings.Repeat("ab ", 100): strings.Repeat("ab ", 66) + "a…",
		strings.Repeat("é", 200):   strings.Repeat("é", 200),
		strings.Repeat("é", 201):   strings.Repeat("é", 199) + "…",
	}
	for in, want := range cases {
		if got := prompt.Excerpt(in); got != want {
			t.Errorf("Excerpt(%q) = %q, want %q", in, got, want)
		}
	}
}
