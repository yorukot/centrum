package agentapi_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/agentapi"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

const markdown = "text/markdown"

// md returns a client asking for Markdown.
func md(c *testutil.Client) *testutil.Client { return c.WithHeader("Accept", markdown) }

// raw returns a client sending raw bodies of contentType.
func raw(c *testutil.Client, contentType string) *testutil.Client {
	return c.WithHeader("Content-Type", contentType)
}

func checkin(t *testing.T, c *testutil.Client, query string) api.MyCheckin {
	t.Helper()
	var out api.MyCheckin
	c.Post("/me/checkin"+query, nil).Expect(http.StatusOK).JSON(&out)
	return out
}

func seqs(ms []api.MyMessage) string {
	var out []string
	for _, m := range ms {
		out = append(out, "#"+strconv.FormatInt(m.Seq, 10))
	}
	return strings.Join(out, ",")
}

type team struct {
	env      *testutil.Env
	fx       testutil.Fixture
	owner    *testutil.Client
	a, b     *testutil.Client // fx.Agent and "codex-web"
	aName    string
	bID      uuid.UUID
	lurkerID uuid.UUID
}

func newTeam(t *testing.T) team {
	env := testutil.New(t)
	fx := env.NewFixture()
	b := env.CreateAgent(fx.TeamID, fx.Owner, "codex-web")
	lurker := env.CreateAgent(fx.TeamID, fx.Owner, "lurker")
	return team{env: env, fx: fx, owner: env.AsUser(fx.Owner), a: env.AsAgent(fx.AgentToken),
		b: env.AsAgent(env.CreateAgentToken(b.ID)), aName: fx.Agent.Name, bID: b.ID, lurkerID: lurker.ID}
}

func (tm team) assign(t *testing.T, agentID, challengeID uuid.UUID) {
	t.Helper()
	tm.owner.Put("/agents/"+agentID.String()+"/assignment", map[string]any{"challenge_id": challengeID}).Expect(http.StatusOK)
}

func TestNoAssignment(t *testing.T) {
	tm := newTeam(t)
	for _, req := range []struct{ method, path string }{
		{"POST", "/me/checkin"}, {"GET", "/me/challenge"}, {"GET", "/me/messages"}, {"POST", "/me/messages"},
		{"POST", "/me/ack?seq=1"}, {"GET", "/me/files"}, {"POST", "/me/files?name=x"}, {"GET", "/me/files/F1"},
		{"GET", "/me/flags"}, {"POST", "/me/flags"},
	} {
		var body any
		if req.method == "POST" {
			body = "text"
		}
		p := raw(tm.a, "text/plain").Do(req.method, req.path, body).ExpectProblem(http.StatusConflict, httpapi.ProblemNoAssignment)
		if p.Detail != agentapi.NoAssignmentHint {
			t.Errorf("%s %s: detail %q", req.method, req.path, p.Detail)
		}
		// Humans: agent-only.
		tm.owner.Do(req.method, req.path, body).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentOnly)
	}
	// The hint also comes as a problem to Markdown clients.
	md(tm.a).Post("/me/checkin", nil).ExpectProblem(http.StatusConflict, httpapi.ProblemNoAssignment)
}

func TestCheckinMessagesAndAck(t *testing.T) {
	tm := newTeam(t)
	env, fx := tm.env, tm.fx
	ch := fx.ChallengeID
	tm.assign(t, fx.Agent.ID, ch)
	tm.assign(t, tm.bID, ch)

	// First check-in: joins with the given status and objective.
	c := checkin(t, tm.a, "?status=working&objective="+url.QueryEscape("map the attack surface"))
	if c.Agent != tm.aName || c.Challenge.ID != ch || c.Challenge.Name != "warmup" || c.Challenge.CompetitionName != "Practice CTF" ||
		c.PreviousCheckinAt != nil || c.You.Status != domain.StatusWorking || c.You.Objective == nil ||
		*c.You.Objective != "map the attack surface" || !c.You.You || len(c.Messages) != 0 || len(c.Events) != 0 {
		t.Fatalf("first check-in = %+v", c)
	}
	var parts api.List[api.Participant]
	tm.owner.Get("/challenges/" + ch.String() + "/participants?kind=agent").Expect(http.StatusOK).JSON(&parts)
	if len(parts.Items) != 1 || parts.Items[0].Agent.ID != fx.Agent.ID || parts.Items[0].Status != domain.StatusWorking {
		t.Fatalf("participants = %+v", parts.Items)
	}
	checkin(t, tm.b, "") // codex-web joins (working)

	// A human request and a finding addressed to A; B posts raw Markdown by name, replying.
	var hm api.Message
	tm.owner.Post("/challenges/"+ch.String()+"/messages", map[string]any{"content": "who looks at the login?", "kind": "request"}).
		Expect(http.StatusCreated).JSON(&hm)
	res := md(raw(tm.b, "text/markdown")).Post("/me/messages?kind=finding&reply=1&to="+strings.ToUpper(tm.aName),
		"The login is injectable:\n\n```\nuser=admin'--\n```").Expect(http.StatusCreated)
	if got := string(res.Body); got != "posted #2 finding → "+tm.aName+" · re #1\n" {
		t.Fatalf("posted markdown = %q", got)
	}
	// B's own messages are not news for B; the broadcast from the human is.
	var bc api.MyCheckin
	tm.b.Post("/me/checkin", nil).Expect(http.StatusOK).JSON(&bc)
	if seqs(bc.Messages) != "#1" {
		t.Fatalf("B's check-in messages = %s", seqs(bc.Messages))
	}

	// A's check-in (Markdown): the request, the finding "→ you", B joined.
	var lpBefore any
	_ = env.Pool.QueryRow(context.Background(), `SELECT last_progress_at FROM challenges WHERE id = $1`, ch).Scan(&lpBefore)
	body := string(md(tm.a).Post("/me/checkin", nil).Expect(http.StatusOK).Body)
	for _, want := range []string{
		"# Check-in: warmup\n", "## New messages (2)\n", "#1 request · owner (human) · ", "> who looks at the login?\n",
		"#2 finding · codex-web · ", " · → you · re #1\n", "> ```\n> user=admin'--\n", "## Team\n", "- codex-web: working · joined ",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("check-in digest lacks %q:\n%s", want, body)
		}
	}
	var lpAfter any
	_ = env.Pool.QueryRow(context.Background(), `SELECT last_progress_at FROM challenges WHERE id = $1`, ch).Scan(&lpAfter)
	if lpBefore != lpAfter {
		t.Errorf("a check-in without changes is not progress: %v -> %v", lpBefore, lpAfter)
	}
	// Receipts and cursor: the next check-in has nothing new.
	var receipts int
	_ = env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM message_receipts WHERE agent_id = $1 AND retrieved_at IS NOT NULL`, fx.Agent.ID).Scan(&receipts)
	if receipts != 2 {
		t.Fatalf("receipts = %d", receipts)
	}
	c = checkin(t, tm.a, "")
	if len(c.Messages) != 0 || c.PreviousCheckinAt == nil || len(c.Team) != 0 || c.LatestSeq != 2 {
		t.Fatalf("second check-in = %+v", c)
	}
	if body := string(md(tm.a).Post("/me/checkin", nil).Expect(http.StatusOK).Body); !strings.Contains(body, "Nothing new since the previous check-in.") {
		t.Fatalf("quiet digest:\n%s", body)
	}

	// Recipients must have joined: 422 names the bad ones and lists the valid names.
	p := raw(tm.a, "text/plain").Post("/me/messages?to=codex-web,nobody,lurker", "hi").ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	if !strings.Contains(p.Detail, "Unknown recipients: nobody, lurker.") || !strings.Contains(p.Detail, "Valid recipients: ") ||
		!strings.Contains(p.Detail, "codex-web") || len(p.Errors) != 2 || !strings.Contains(p.Errors[1].Message, "has not joined") {
		t.Fatalf("problem = %+v", p)
	}
	raw(tm.a, "text/plain").Post("/me/messages?reply=99", "hi").ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	raw(tm.a, "text/plain").Post("/me/messages?kind=gossip", "hi").ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	raw(tm.a, "text/plain").Post("/me/messages", "").ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)

	// JSON bodies work too; Idempotency-Key replays.
	var m3 api.MyMessage
	keyed := tm.a.WithHeader("Idempotency-Key", "k-1")
	keyed.Post("/me/messages", map[string]any{"content": "dumping users", "kind": "progress", "to": []string{"codex-web"}}).
		Expect(http.StatusCreated).JSON(&m3)
	if m3.Seq != 3 || !m3.Own || m3.Kind != domain.MessageProgress || len(m3.To) != 1 || m3.To[0] != "codex-web" || m3.From != tm.aName {
		t.Fatalf("json post = %+v", m3)
	}
	var again api.MyMessage
	keyed.Post("/me/messages", map[string]any{"content": "dumping users", "kind": "progress", "to": []string{"codex-web"}}).
		Expect(http.StatusOK).JSON(&again)
	if again.Seq != 3 {
		t.Fatalf("replay = %+v", again)
	}

	// Ack: inbox messages only; all or nothing.
	p = tm.a.Post("/me/ack?seq=1,%233,99", nil).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	if len(p.Errors) != 2 || !strings.Contains(p.Errors[0].Message, "#3 is your own message") || !strings.Contains(p.Errors[1].Message, "#99") {
		t.Fatalf("ack problem = %+v", p)
	}
	var acked api.MyAckResult
	tm.a.Post("/me/ack?seq=%231,2", nil).Expect(http.StatusOK).JSON(&acked)
	if len(acked.Acknowledged) != 2 || acked.Acknowledged[0] != 1 || acked.Acknowledged[1] != 2 {
		t.Fatalf("acked = %+v", acked)
	}
	tm.a.Post("/me/ack", map[string]any{"seq": []int64{2}}).Expect(http.StatusOK) // idempotent, JSON body
	if got := string(md(tm.a).Post("/me/ack?seq=1", nil).Expect(http.StatusOK).Body); got != "acknowledged #1\n" {
		t.Fatalf("ack markdown = %q", got)
	}
	var acks int
	_ = env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM message_receipts WHERE agent_id = $1 AND acknowledged_at IS NOT NULL`, fx.Agent.ID).Scan(&acks)
	if acks != 2 {
		t.Fatalf("acknowledged receipts = %d", acks)
	}
	tm.b.Post("/me/ack?seq=3", nil).Expect(http.StatusOK) // addressed to B
	tm.owner.Post("/challenges/"+ch.String()+"/messages", map[string]any{"content": "only for A", "recipients": map[string]any{"type": "agents", "agent_ids": []uuid.UUID{fx.Agent.ID}}}).
		Expect(http.StatusCreated)
	p = tm.b.Post("/me/ack?seq=4", nil).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	if !strings.Contains(p.Errors[0].Message, "addressed to other agents") {
		t.Fatalf("ack of another agent's message: %+v", p)
	}

	// History: newest first page by default, forward from after; B does not see #4.
	var page api.MyMessagePage
	tm.b.Get("/me/messages").Expect(http.StatusOK).JSON(&page)
	if seqs(page.Items) != "#1,#2,#3" || page.LatestSeq != 4 || page.HasMore {
		t.Fatalf("B's history = %s %+v", seqs(page.Items), page)
	}
	tm.a.Get("/me/messages?after=2&limit=1").Expect(http.StatusOK).JSON(&page)
	if seqs(page.Items) != "#3" || !page.HasMore || page.NextAfter != 3 || !page.Items[0].Own {
		t.Fatalf("A's page = %s %+v", seqs(page.Items), page)
	}
	if body := string(md(tm.a).Get("/me/messages?after=3").Expect(http.StatusOK).Body); !strings.HasPrefix(body, "# Messages #4-#4 (latest #4)\n") ||
		!strings.Contains(body, "#4 discussion · owner (human)") || !strings.Contains(body, "→ you") {
		t.Fatalf("markdown history:\n%s", body)
	}
	tm.a.Get("/me/messages?limit=0").ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)

	// The challenge view.
	var mc api.MyChallenge
	tm.a.Get("/me/challenge").Expect(http.StatusOK).JSON(&mc)
	if mc.Challenge.ID != ch || mc.ProgressState != domain.ProgressActive || len(mc.Participants) != 3 ||
		len(mc.RecentFindings) != 1 || mc.RecentFindings[0].Seq != 2 || mc.LatestSeq != 4 {
		t.Fatalf("challenge = %+v", mc)
	}
	body = string(md(tm.a).Get("/me/challenge").Expect(http.StatusOK).Body)
	for _, want := range []string{"# warmup\n", "## Participants (3)\n", "- you: working · objective: map the attack surface", "## Recent findings (1)\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("challenge markdown lacks %q:\n%s", want, body)
		}
	}
}

func TestCheckinCapsMessages(t *testing.T) {
	tm := newTeam(t)
	ch := tm.fx.ChallengeID
	tm.assign(t, tm.fx.Agent.ID, ch)
	tm.assign(t, tm.bID, ch)
	checkin(t, tm.b, "")
	post := func(n int) {
		for i := 0; i < n; i++ {
			raw(tm.b, "text/plain").Post("/me/messages", "m"+strconv.Itoa(i)).Expect(http.StatusCreated)
		}
	}
	post(agentapi.CheckinMessageLimit + 2)
	// First check-in: the newest 30, the 2 older ones counted.
	c := checkin(t, tm.a, "")
	if len(c.Messages) != agentapi.CheckinMessageLimit || c.Messages[0].Seq != 3 || c.OlderMessages != 2 || c.MoreMessages {
		t.Fatalf("first check-in: %d messages from #%d, older %d, more %v", len(c.Messages), c.Messages[0].Seq, c.OlderMessages, c.MoreMessages)
	}
	// Later: 30 at a time, oldest first, more_messages until drained.
	post(agentapi.CheckinMessageLimit + 5)
	c = checkin(t, tm.a, "")
	if len(c.Messages) != agentapi.CheckinMessageLimit || c.Messages[0].Seq != 33 || !c.MoreMessages {
		t.Fatalf("second check-in: %d messages from #%d, more %v", len(c.Messages), c.Messages[0].Seq, c.MoreMessages)
	}
	c = checkin(t, tm.a, "")
	if seqs(c.Messages) != "#63,#64,#65,#66,#67" || c.MoreMessages {
		t.Fatalf("third check-in: %s, more %v", seqs(c.Messages), c.MoreMessages)
	}
}

func TestFiles(t *testing.T) {
	tm := newTeam(t)
	env, fx := tm.env, tm.fx
	ch := fx.ChallengeID
	tm.assign(t, fx.Agent.ID, ch)
	tm.assign(t, tm.bID, ch)
	checkin(t, tm.a, "")

	// B uploads a raw body with a note (joins on the way).
	content := "#!/usr/bin/env python3\nprint('pwn')\n"
	var up api.MyUpload
	raw(tm.b, "application/octet-stream").Post("/me/files?name=exploit.py&description=PoC&kind=finding&note="+url.QueryEscape("working exploit"), content).
		Expect(http.StatusCreated).JSON(&up)
	if up.File.Ref != "F1" || up.File.Name != "exploit.py" || up.File.Size == nil || *up.File.Size != int64(len(content)) ||
		up.File.Description != "PoC" || !up.File.Own || up.File.Path != "/me/files/F1" || up.Message == nil ||
		up.Message.Kind != domain.MessageFinding || len(up.Message.Files) != 1 || up.Message.Files[0] != "F1" {
		t.Fatalf("upload = %+v / %+v", up.File, up.Message)
	}
	raw(tm.b, "application/octet-stream").Post("/me/files", "x").ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	res := md(raw(tm.b, "text/plain")).Post("/me/files?name=notes.txt", "notes").Expect(http.StatusCreated)
	if got := string(res.Body); got != "uploaded F2 notes.txt · 5 B\n" {
		t.Fatalf("upload markdown = %q", got)
	}

	// A sees both as new files, and the note as a message linking F1.
	c := checkin(t, tm.a, "")
	if len(c.Files) != 2 || c.Files[0].Ref != "F1" || c.Files[1].Ref != "F2" || c.Files[0].UploadedBy != "codex-web" ||
		len(c.Messages) != 1 || c.Messages[0].Files[0] != "F1" {
		t.Fatalf("check-in files %+v messages %+v", c.Files, c.Messages)
	}
	var list api.List[api.MyFile]
	tm.a.Get("/me/files").Expect(http.StatusOK).JSON(&list)
	if len(list.Items) != 2 {
		t.Fatalf("files = %+v", list.Items)
	}
	for _, ref := range []string{"F1", "f1", "1"} {
		res := tm.a.Get("/me/files/" + ref).Expect(http.StatusOK)
		if string(res.Body) != content || !strings.Contains(res.Header.Get("Content-Disposition"), `filename="exploit.py"`) {
			t.Fatalf("download %s: %q %v", ref, res.Body, res.Header)
		}
	}
	tm.a.Get("/me/files/F9").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	tm.a.Get("/me/files/exploit.py").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)

	// A merge renumbers the merged challenge's files into the workspace: F3 here.
	other := env.CreateChallenge(fx.CompetitionID, "other", "misc")
	tm.owner.Post("/challenges/"+other.String()+"/messages", map[string]any{"content": "seed"}).Expect(http.StatusCreated)
	env.Pool.Exec(context.Background(), `INSERT INTO attachments (id, challenge_id, kind, name, uploaded_by_kind, uploaded_by_user_id, storage_path)
	        VALUES ($1, $2, 'artifact', 'libc.so.6', 'human', $3, 'artifacts/aa/aa')`, uuid.Must(uuid.NewV7()), other, fx.Owner.ID)
	tm.owner.Post("/challenges/"+other.String()+"/merge", map[string]any{"into_challenge_id": ch}).Expect(http.StatusOK)
	c = checkin(t, tm.a, "")
	if len(c.Events) != 1 || c.Events[0].Type != api.MyEventMerged || !strings.Contains(c.Events[0].Message, "other merged into this challenge") ||
		len(c.Files) != 1 || c.Files[0].Ref != "F3" || c.Files[0].Name != "libc.so.6" || c.Challenge.MergedChallenges[0] != "other" {
		t.Fatalf("after merge: events %+v files %+v", c.Events, c.Files)
	}
}

func TestReassignmentAndEvents(t *testing.T) {
	tm := newTeam(t)
	env, fx := tm.env, tm.fx
	first := fx.ChallengeID
	second := env.CreateChallenge(fx.CompetitionID, "heap", "pwn")
	tm.assign(t, fx.Agent.ID, first)
	checkin(t, tm.a, "?objective=recon")

	// Changes reported as important events.
	tm.owner.Patch("/challenges/"+first.String(), map[string]any{"points": 300, "connection_info": "nc warmup 1337", "description": "new"}).
		Expect(http.StatusOK)
	c := checkin(t, tm.a, "")
	var types []string
	for _, e := range c.Events {
		types = append(types, string(e.Type))
	}
	if strings.Join(types, ",") != "points_changed,description_changed,connection_changed" ||
		!strings.Contains(c.Events[2].Message, "nc warmup 1337") {
		t.Fatalf("events = %+v", c.Events)
	}

	// Reassigned: the next check-in finishes the old participation and joins the new challenge.
	tm.assign(t, fx.Agent.ID, second)
	var me api.Me
	tm.a.Get("/me").Expect(http.StatusOK).JSON(&me)
	if me.Agent.Assignment == nil || me.Agent.Assignment.ChallengeID != second {
		t.Fatalf("me = %+v", me.Agent.Assignment)
	}
	body := string(md(tm.a).Post("/me/checkin", nil).Expect(http.StatusOK).Body)
	if !strings.Contains(body, "# Check-in: heap\n") ||
		!strings.Contains(body, "- You were reassigned from warmup to heap; your status on warmup is now finished. Work on heap now.") ||
		!strings.Contains(body, "first check-in on this challenge") {
		t.Fatalf("reassignment digest:\n%s", body)
	}
	status := func(challengeID uuid.UUID) string {
		var s string
		_ = env.Pool.QueryRow(context.Background(), `SELECT status FROM challenge_participants WHERE challenge_id = $1 AND agent_id = $2`,
			challengeID, fx.Agent.ID).Scan(&s)
		return s
	}
	if status(first) != "finished" || status(second) != "working" {
		t.Fatalf("participations: first %s, second %s", status(first), status(second))
	}
	c = checkin(t, tm.a, "")
	if len(c.Events) != 0 {
		t.Fatalf("reassignment reported twice: %+v", c.Events)
	}

	// Solved: reported until the agent finishes.
	tm.owner.Patch("/challenges/"+second.String(), map[string]any{"status": "solved"}).Expect(http.StatusOK)
	c = checkin(t, tm.a, "")
	if len(c.Events) != 1 || c.Events[0].Type != api.MyEventSolved || !strings.Contains(c.Events[0].Message, "check in with status=finished") {
		t.Fatalf("solved events = %+v", c.Events)
	}
	c = checkin(t, tm.a, "?status=finished")
	if c.You.Status != domain.StatusFinished {
		t.Fatalf("finished = %+v", c.You)
	}
	if c = checkin(t, tm.a, ""); len(c.Events) != 0 {
		t.Fatalf("solved reported after finishing: %+v", c.Events)
	}

	// Unassigned: 409 no-assignment; the participation stays as it is.
	tm.owner.Delete("/agents/" + fx.Agent.ID.String() + "/assignment").Expect(http.StatusNoContent)
	tm.a.Post("/me/checkin", nil).ExpectProblem(http.StatusConflict, httpapi.ProblemNoAssignment)
	tm.a.Post("/me/checkin?status=sleeping", nil).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
}
