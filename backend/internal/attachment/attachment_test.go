package attachment_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/attachment"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd/ctfdtest"
	compsync "github.com/yorukot/centrum/backend/internal/competition/sync"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// upload posts a multipart form (fields first, then the file part).
func upload(c *testutil.Client, path, fileName, contentType string, content []byte, fields map[string]string) *testutil.Response {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="`+fileName+`"`)
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	part, _ := mw.CreatePart(h)
	_, _ = part.Write(content)
	_ = mw.Close()
	return c.WithHeader("Content-Type", mw.FormDataContentType()).Post(path, buf.Bytes())
}

func TestArtifactUploadAndDownload(t *testing.T) {
	env := testutil.New(t, testutil.WithConfig(func(c *config.Config) { c.MaxUploadBytes = 1024 }))
	fx := env.NewFixture()
	path := "/challenges/" + fx.ChallengeID.String() + "/attachments"
	agent := env.AsAgent(fx.AgentToken)
	human := env.AsUser(fx.Owner)
	content := []byte("#!/usr/bin/env python3\nprint('pwn')\n")

	// Wrong media type, too large, invalid message.
	human.Post(path, map[string]any{"file": "x"}).ExpectProblem(415, "unsupported-media-type")
	upload(human, path, "big.bin", "", bytes.Repeat([]byte("A"), 2048), nil).ExpectProblem(413, "payload-too-large")
	upload(human, path, "x.py", "", content, map[string]string{"message_id": uuid.NewString()}).ExpectProblem(422, "validation")
	upload(human, path, "x.py", "", content, map[string]string{"message_id": "nope"}).ExpectProblem(422, "validation")
	var noFile bytes.Buffer
	mw := multipart.NewWriter(&noFile)
	_ = mw.WriteField("name", "x")
	_ = mw.Close()
	human.WithHeader("Content-Type", mw.FormDataContentType()).Post(path, noFile.Bytes()).ExpectProblem(422, "validation")

	// Agent upload with a path-like file name.
	var a api.Attachment
	upload(agent, path, "../../etc/exploit.py", "application/octet-stream", content, map[string]string{"description": "PoC"}).Expect(201).JSON(&a)
	sum := sha256.Sum256(content)
	if a.Kind != domain.AttachmentArtifact || a.Name != "exploit.py" || a.Description != "PoC" || a.Size == nil || *a.Size != int64(len(content)) ||
		a.SHA256 == nil || *a.SHA256 != hex.EncodeToString(sum[:]) || a.UploadedBy.Kind != domain.ActorAgent ||
		a.UploadedBy.Agent == nil || a.UploadedBy.Agent.Owner.ID != fx.Owner.ID || a.DownloadURL != "/api/v1/attachments/"+a.ID.String()+"/download" {
		t.Fatalf("uploaded = %+v", a)
	}
	stored := filepath.Join(env.Deps.DataDir(), "artifacts", (*a.SHA256)[:2], *a.SHA256)
	if b, err := os.ReadFile(stored); err != nil || !bytes.Equal(b, content) {
		t.Fatalf("stored file: %v", err)
	}
	// Meaningful agent activity.
	var kind, actor string
	var lastAgent *time.Time
	_ = env.Pool.QueryRow(context.Background(), `SELECT kind, actor_kind FROM activities WHERE challenge_id = $1 ORDER BY id DESC LIMIT 1`, fx.ChallengeID).Scan(&kind, &actor)
	_ = env.Pool.QueryRow(context.Background(), `SELECT last_agent_activity_at FROM challenges WHERE id = $1`, fx.ChallengeID).Scan(&lastAgent)
	if kind != "attachment.uploaded" || actor != "agent" || lastAgent == nil {
		t.Fatalf("activity = %s/%s, last_agent_activity_at = %v", kind, actor, lastAgent)
	}

	// An HTML upload is served as an opaque download.
	var html api.Attachment
	upload(human, path, "page.html", "text/html", []byte("<script>alert(1)</script>"), map[string]string{"name": "naïve \"page\".html"}).Expect(201).JSON(&html)
	if html.UploadedBy.Kind != domain.ActorHuman || html.Name != `naïve "page".html` {
		t.Fatalf("html = %+v", html)
	}
	// Short file numbers (F1, F2) are stable per workspace.
	if a.FileNumber == nil || *a.FileNumber != 1 || html.FileNumber == nil || *html.FileNumber != 2 {
		t.Fatalf("file numbers: %v, %v", a.FileNumber, html.FileNumber)
	}
	// A human upload auto-joins the human (humans never join by hand) and is meaningful progress.
	var humans api.List[api.Participant]
	human.Get("/challenges/" + fx.ChallengeID.String() + "/participants?kind=human").Expect(200).JSON(&humans)
	if len(humans.Items) != 1 || humans.Items[0].User.ID != fx.Owner.ID || humans.Items[0].Status != domain.StatusWorking {
		t.Fatalf("human not auto-joined by the upload: %+v", humans.Items)
	}
	var progress *time.Time
	_ = env.Pool.QueryRow(context.Background(), `SELECT last_progress_at FROM challenges WHERE id = $1`, fx.ChallengeID).Scan(&progress)
	if progress == nil || time.Since(*progress) > time.Minute {
		t.Fatalf("last_progress_at = %v", progress)
	}

	var list api.List[api.Attachment]
	human.Get(path).Expect(200).JSON(&list)
	if len(list.Items) != 2 || list.Items[0].ID != a.ID {
		t.Fatalf("list = %+v", list.Items)
	}
	human.Get(path + "?kind=provider").Expect(200).JSON(&list)
	if len(list.Items) != 0 {
		t.Fatal("kind filter")
	}

	res := agent.Get("/attachments/" + a.ID.String() + "/download").Expect(200)
	if !bytes.Equal(res.Body, content) || res.Header.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(res.Header.Get("Content-Disposition"), `attachment; filename="exploit.py"`) ||
		!strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download headers = %v", res.Header)
	}
	res = human.Get("/attachments/" + html.ID.String() + "/download").Expect(200)
	if ct := res.Header.Get("Content-Type"); ct != "application/octet-stream" {
		t.Fatalf("html served as %q", ct)
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.Contains(cd, `filename="na_ve _page_.html"`) ||
		!strings.Contains(cd, "filename*=UTF-8''na%C3%AFve%20%22page%22.html") {
		t.Fatalf("content-disposition = %q", cd)
	}

	// Cross-team.
	other := env.CreateUser("other")
	env.CreateTeam(other, "Other")
	env.AsUser(other).Get("/attachments/"+a.ID.String()+"/download").ExpectProblem(404, "not-found")
	env.AsUser(other).Get(path).ExpectProblem(404, "not-found")
	upload(env.AsUser(other), path, "x", "", content, nil).ExpectProblem(404, "not-found")
	env.AsUser(fx.Owner).Get("/attachments/"+uuid.NewString()+"/download").ExpectProblem(404, "not-found")

	// A corrupted storage path never escapes the data directory.
	if _, err := env.Pool.Exec(context.Background(), `UPDATE attachments SET storage_path = '../../../../etc/passwd' WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if res := human.Get("/attachments/" + a.ID.String() + "/download"); res.Status != 500 || bytes.Contains(res.Body, []byte("root:")) {
		t.Fatalf("traversal: status %d", res.Status)
	}
}

func TestProviderFileDownload(t *testing.T) {
	env := testutil.New(t)
	t.Cleanup(compsync.For(env.Deps).Wait)
	fake := ctfdtest.New()
	t.Cleanup(fake.Close)
	fake.SeedDefault()
	owner := env.CreateUser("owner")
	teamID := env.CreateTeam(owner, "Team")
	c := env.AsUser(owner)
	var comp api.Competition
	c.Post("/competitions", map[string]any{"team_id": teamID, "name": "Fake", "provider_kind": "ctfd",
		"integration": map[string]any{"base_url": fake.URL, "auth_mode": "token", "credentials": map[string]any{"token": "test-token"}},
	}).Expect(201).JSON(&comp)
	compsync.For(env.Deps).Wait()

	var challenges api.List[api.ChallengeSummary]
	c.Get("/competitions/" + comp.ID.String() + "/challenges").Expect(200).JSON(&challenges)
	byName := map[string]uuid.UUID{}
	for _, ch := range challenges.Items {
		byName[ch.Name] = ch.ID
	}
	var list api.List[api.Attachment]
	c.Get("/challenges/" + byName["web-warmup"].String() + "/attachments").Expect(200).JSON(&list)
	if len(list.Items) != 1 || list.Items[0].Kind != domain.AttachmentProvider || list.Items[0].Name != "readme.txt" ||
		list.Items[0].UploadedBy.Kind != domain.ActorSystem {
		t.Fatalf("provider attachments = %+v", list.Items)
	}
	readme := list.Items[0]

	// A stale signed URL is refreshed from the challenge detail.
	if _, err := env.Pool.Exec(context.Background(), `UPDATE attachments SET provider_url = $2 WHERE id = $1`,
		readme.ID, fake.URL+"/files/0000000000000000/readme.txt?token=expired"); err != nil {
		t.Fatal(err)
	}
	res := c.Get("/attachments/" + readme.ID.String() + "/download").Expect(200)
	if string(res.Body) != "Read me first." || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download = %q %v", res.Body, res.Header)
	}
	// Cached: served even when the provider fails now.
	fake.Lock(func(s *ctfdtest.Server) { s.Fail["/files/d34deee0f98a0ecb/readme.txt"] = 500 })
	res = c.Get("/attachments/" + readme.ID.String() + "/download").Expect(200)
	if string(res.Body) != "Read me first." {
		t.Fatalf("cached download = %q", res.Body)
	}
	c.Get("/challenges/" + byName["web-warmup"].String() + "/attachments").Expect(200).JSON(&list)
	if list.Items[0].SHA256 == nil || list.Items[0].Size == nil || *list.Items[0].Size != int64(len("Read me first.")) {
		t.Fatalf("cache metadata = %+v", list.Items[0])
	}

	// Provider failure without cache: 502.
	fake.Lock(func(s *ctfdtest.Server) { s.Fail["/files/703e2ba7853efdc2/chall.bin"] = 500 })
	c.Get("/challenges/" + byName["heap-of-trouble"].String() + "/attachments").Expect(200).JSON(&list)
	c.Get("/attachments/"+list.Items[0].ID.String()+"/download").ExpectProblem(502, "provider-error")
}

func TestSanitizeName(t *testing.T) {
	cases := map[string]string{
		"../../etc/passwd":    "passwd",
		`C:\Users\x\evil.exe`: "evil.exe",
		"a\x00b\nc.txt":       "abc.txt",
		"..":                  "",
		"  spaced.txt  ":      "spaced.txt",
	}
	for in, want := range cases {
		if got := attachment.SanitizeName(in); got != want {
			t.Errorf("SanitizeName(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("x", 300) + ".tar.gz"
	if got := attachment.SanitizeName(long); len([]rune(got)) != 255 || !strings.HasSuffix(got, ".gz") {
		t.Errorf("long name = %q", got)
	}
}
