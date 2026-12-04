package compsync_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	compsync "github.com/yorukot/centrum/backend/internal/competition/sync"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// TestE2ERealCTFdSync runs the whole stack (API, sync engine, database,
// provider downloads) against the CTFd of scripts/dev-ctfd.sh. It needs
// CENTRUM_TEST_DATABASE_URL, CENTRUM_CTFD_E2E_URL and CENTRUM_CTFD_TOKEN;
// with CENTRUM_CTFD_ADMIN_TOKEN it also changes points (restored afterwards).
func TestE2ERealCTFdSync(t *testing.T) {
	base, token, admin := strings.TrimRight(os.Getenv("CENTRUM_CTFD_E2E_URL"), "/"), os.Getenv("CENTRUM_CTFD_TOKEN"), os.Getenv("CENTRUM_CTFD_ADMIN_TOKEN")
	if base == "" || token == "" {
		t.Skip("CENTRUM_CTFD_E2E_URL / CENTRUM_CTFD_TOKEN are not set; see scripts/dev-ctfd.sh")
	}
	env := testutil.New(t)
	engine := compsync.For(env.Deps)
	t.Cleanup(engine.Wait)
	owner := env.CreateUser("owner")
	teamID := env.CreateTeam(owner, "Team "+uuid.NewString()[:8])
	c := env.AsUser(owner)
	var comp api.Competition
	c.Post("/competitions", map[string]any{"team_id": teamID, "name": "Real CTFd", "provider_kind": "ctfd",
		"integration": map[string]any{"base_url": base, "auth_mode": "token", "credentials": map[string]any{"token": token}},
	}).Expect(201).JSON(&comp)
	engine.Wait()
	comp = getComp(t, c, comp.ID)
	if comp.LastSyncStatus == nil || *comp.LastSyncStatus != domain.SyncSucceeded {
		t.Fatalf("initial sync: %v %v", comp.LastSyncStatus, comp.LastSyncError)
	}

	var list api.List[api.ChallengeSummary]
	c.Get("/competitions/" + comp.ID.String() + "/challenges").Expect(200).JSON(&list)
	by := map[string]api.ChallengeSummary{}
	for _, ch := range list.Items {
		by[ch.Name] = ch
	}
	for _, name := range []string{"web-warmup", "heap-of-trouble", "rev-me"} {
		if _, ok := by[name]; !ok {
			t.Fatalf("%s not imported: %v", name, by)
		}
	}
	if _, ok := by["secret-crypto"]; ok {
		t.Fatal("hidden challenge imported")
	}
	web := by["web-warmup"]
	var atts api.List[api.Attachment]
	c.Get("/challenges/" + web.ID.String() + "/attachments").Expect(200).JSON(&atts)
	if len(atts.Items) != 1 || atts.Items[0].Name != "readme.txt" {
		t.Fatalf("attachments = %+v", atts.Items)
	}
	if body := c.Get("/attachments/" + atts.Items[0].ID.String() + "/download").Expect(200).Body; len(body) == 0 {
		t.Fatal("empty provider file")
	}

	if admin == "" {
		return
	}
	path := fmt.Sprintf("%s/api/v1/challenges/%s", base, *web.ExternalID)
	patch := func(value int32) {
		req, _ := http.NewRequest(http.MethodPatch, path, bytes.NewReader([]byte(fmt.Sprintf(`{"value": %d}`, value))))
		req.Header.Set("Authorization", "Token "+admin)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("patch value: %v %v", err, resp)
		}
		resp.Body.Close()
	}
	t.Cleanup(func() { patch(web.Points) })
	patch(web.Points + 25)
	run, err := engine.SyncNow(context.Background(), comp.ID, domain.SyncTriggerManual, &owner.ID)
	if err != nil || run.Status != string(domain.SyncSucceeded) {
		t.Fatalf("sync: %v %+v", err, run)
	}
	var ch api.Challenge
	c.Get("/challenges/" + web.ID.String()).Expect(200).JSON(&ch)
	if ch.Points != web.Points+25 {
		t.Fatalf("points = %d", ch.Points)
	}
	var n int
	_ = env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM activities WHERE challenge_id = $1 AND kind = 'challenge.points_changed'`, web.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("points_changed activities = %d", n)
	}
}

func getComp(t *testing.T, c *testutil.Client, id uuid.UUID) api.Competition {
	t.Helper()
	var comp api.Competition
	c.Get("/competitions/" + id.String()).Expect(200).JSON(&comp)
	return comp
}
