package realtime_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

type sseFrame struct {
	id, event, data string
	comment         bool
}

func readFrame(t *testing.T, sc *bufio.Scanner) sseFrame {
	t.Helper()
	var f sseFrame
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if f.event != "" || f.data != "" || f.comment {
				return f
			}
		case strings.HasPrefix(line, ":"):
			f.comment = true
		case strings.HasPrefix(line, "id: "):
			f.id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			f.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			f.data = strings.TrimPrefix(line, "data: ")
		}
	}
	t.Fatalf("stream ended: %v", sc.Err())
	return f
}

func TestEventStream(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	srv := env.Server()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// No team_id: the stream defaults to the user's workspace.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
	req.AddCookie(&http.Cookie{Name: httpapi.SessionCookieName, Value: env.CreateSession(fx.Owner)})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("status %d, content-type %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	sc := bufio.NewScanner(res.Body)
	if f := readFrame(t, sc); !f.comment {
		t.Fatalf("expected the connected comment first, got %+v", f)
	}

	// Wait until the handler has subscribed, then publish.
	for env.Deps.Broker.SubscriberCount(fx.TeamID) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	other := uuid.New()
	env.Deps.Broker.Publish(realtime.ChallengeCreated(other, fx.CompetitionID, fx.ChallengeID)) // another team: not delivered
	env.Deps.Broker.Publish(realtime.ChallengeUpdated(fx.TeamID, fx.CompetitionID, fx.ChallengeID, "status", "points"))

	f := readFrame(t, sc)
	if f.event != "challenge.updated" || f.id == "" {
		t.Fatalf("unexpected frame %+v", f)
	}
	var ev struct {
		ID          string    `json:"id"`
		Type        string    `json:"type"`
		TeamID      uuid.UUID `json:"team_id"`
		ChallengeID uuid.UUID `json:"challenge_id"`
		Data        struct {
			Changed []string `json:"changed"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(f.data), &ev); err != nil {
		t.Fatal(err)
	}
	if ev.ID != f.id || ev.Type != "challenge.updated" || ev.TeamID != fx.TeamID || ev.ChallengeID != fx.ChallengeID || len(ev.Data.Changed) != 2 {
		t.Fatalf("unexpected event payload %s", f.data)
	}

	// Closing the client unsubscribes.
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for env.Deps.Broker.SubscriberCount(fx.TeamID) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("subscription not released after the client disconnected")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The periodic re-check ends the stream when the session is gone (logout),
// expired, or the user left the team.
func TestEventStreamHeartbeatAndRecheck(t *testing.T) {
	for name, revoke := range map[string]string{
		"membership removed": `DELETE FROM team_members WHERE user_id = $1`,
		"logged out":         `DELETE FROM sessions WHERE user_id = $1`,
		"session expired":    `UPDATE sessions SET expires_at = now() - interval '1 second' WHERE user_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			env := testutil.New(t)
			fx := env.NewFixture()
			member := env.CreateUser("member")
			env.AddMember(fx.TeamID, member, domain.RoleMember)
			env.CreateSession(member)
			var sessionID uuid.UUID
			if err := env.Pool.QueryRow(context.Background(), `SELECT id FROM sessions WHERE user_id = $1`, member.ID).Scan(&sessionID); err != nil {
				t.Fatal(err)
			}

			h := &realtime.Handler{Broker: env.Deps.Broker, Queries: env.Queries, Heartbeat: 20 * time.Millisecond}
			p := &httpapi.Principal{Kind: httpapi.PrincipalHuman, UserID: member.ID, SessionID: sessionID,
				Memberships: map[uuid.UUID]domain.TeamRole{fx.TeamID: domain.RoleMember}}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				h.ServeHTTP(w, r.WithContext(httpapi.WithPrincipal(r.Context(), p, httpapi.AuthCookie)))
			}))
			defer srv.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/?team_id="+fx.TeamID.String(), nil)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			sc := bufio.NewScanner(res.Body)
			readFrame(t, sc) // connected
			// Heartbeats keep coming while nothing changes.
			for range 3 {
				if f := readFrame(t, sc); !f.comment {
					t.Fatalf("expected a heartbeat comment, got %+v", f)
				}
			}

			if _, err := env.Pool.Exec(ctx, revoke, member.ID); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				for sc.Scan() {
				}
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("stream not closed")
			}
		})
	}
}

func TestEventStreamErrors(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	env.AsUser(env.CreateUser("teamless")).Get("/events").ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	owner.Get("/events?team_id=x").ExpectProblem(http.StatusBadRequest, httpapi.ProblemBadRequest)
	owner.Get("/events?team_id="+uuid.NewString()).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	env.AsAgent(fx.AgentToken).Get("/events?team_id="+fx.TeamID.String()).ExpectProblem(http.StatusForbidden, httpapi.ProblemAgentForbidden)
	env.Anonymous().Get("/events?team_id="+fx.TeamID.String()).ExpectProblem(http.StatusUnauthorized, httpapi.ProblemUnauthenticated)
}
