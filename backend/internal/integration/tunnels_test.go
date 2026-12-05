package integration_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd/ctfdtest"
	compsync "github.com/yorukot/centrum/backend/internal/competition/sync"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
	"github.com/yorukot/centrum/backend/internal/tunnel/tunneltest"
)

const socksURL = "socks5://team:socks-secret@proxy.example:1080"

// tunnelsOf lists a competition's tunnels as a member sees them.
func tunnelsOf(t *testing.T, c *testutil.Client, compID uuid.UUID) (api.TunnelList, string) {
	t.Helper()
	res := c.Get("/competitions/" + compID.String() + "/tunnels").Expect(http.StatusOK)
	var l api.TunnelList
	res.JSON(&l)
	return l, string(res.Body)
}

func TestTunnelValidation(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	owner := env.AsUser(fx.Owner)
	path := "/competitions/" + fx.CompetitionID.String() + "/tunnels"
	peer := tunneltest.NewWireGuardPeer(t)
	for name, tc := range map[string]struct {
		body  map[string]any
		field string
	}{
		"a wg-quick hook": {map[string]any{"name": "vpn", "kind": "wireguard",
			"config": map[string]any{"conf": peer.ClientConf() + "PostUp = id\n"}}, "config.conf"},
		"an .ovpn file reference": {map[string]any{"name": "vpn", "kind": "openvpn",
			"config": map[string]any{"conf": "client\nremote vpn.example 1194\nca /etc/ca.pem\nauth-user-pass\n", "username": "u", "password": "p"}}, "config.conf"},
		"ssh without credentials": {map[string]any{"name": "jump", "kind": "ssh",
			"config": map[string]any{"url": "ssh://ctf@jump.example"}}, "config.private_key"},
		"a field of another kind": {map[string]any{"name": "proxy", "kind": "socks5",
			"config": map[string]any{"url": socksURL, "private_key": "x"}}, "config.private_key"},
		"an unknown kind": {map[string]any{"name": "x", "kind": "ipsec", "config": map[string]any{}}, "kind"},
		"no name":         {map[string]any{"name": " ", "kind": "socks5", "config": map[string]any{"url": socksURL}}, "name"},
		"a server tunnel of a manual competition": {map[string]any{"name": "proxy", "kind": "socks5", "for_server": true,
			"config": map[string]any{"url": socksURL}}, "for_server"},
	} {
		t.Run(name, func(t *testing.T) {
			p := owner.Post(path, tc.body).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
			if !fieldErrors(p)[tc.field] {
				t.Fatalf("want a %s error, got %+v", tc.field, p.Errors)
			}
		})
	}
}

func TestTunnelAccess(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	member, stranger := env.CreateUser("member"), env.CreateUser("stranger")
	env.AddMember(fx.TeamID, member, domain.RoleMember)
	env.CreateTeam(stranger, "Other")
	path := "/competitions/" + fx.CompetitionID.String() + "/tunnels"
	body := map[string]any{"name": "proxy", "kind": "socks5", "config": map[string]any{"url": socksURL}, "notes": "the pwn boxes"}

	env.AsUser(member).Post(path, body).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	var tun api.Tunnel
	env.AsUser(fx.Owner).Post(path, body).Expect(http.StatusCreated).JSON(&tun)
	if tun.Summary.Endpoint != "proxy.example:1080" || tun.Summary.Username == nil || *tun.Summary.Username != "team" ||
		tun.ForServer || tun.Supervisor != nil || tun.ServerState != nil || tun.CreatedBy == nil {
		t.Fatalf("created: %+v", tun)
	}

	// Members see the tunnels, never their secrets.
	l, raw := tunnelsOf(t, env.AsUser(member), fx.CompetitionID)
	if len(l.Items) != 1 || l.Items[0].Notes != "the pwn boxes" || strings.Contains(raw, "socks-secret") {
		t.Fatalf("list: %s", raw)
	}
	cfgPath := "/tunnels/" + tun.ID.String() + "/config"
	env.AsUser(member).Get(cfgPath).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	env.AsUser(stranger).Get(cfgPath).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	env.AsUser(stranger).Get(path).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	var cfg api.TunnelConfig
	env.AsUser(fx.Owner).Get(cfgPath).Expect(http.StatusOK).JSON(&cfg)
	if cfg.URL == nil || *cfg.URL != socksURL || cfg.Conf != nil {
		t.Fatalf("config: %+v", cfg)
	}

	// Edits are the admins' too; an omitted config field keeps its value.
	env.AsUser(member).Patch("/tunnels/"+tun.ID.String(), map[string]any{"notes": "x"}).
		ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	env.AsUser(fx.Owner).Patch("/tunnels/"+tun.ID.String(), map[string]any{"name": "proxy 2", "config": map[string]any{}}).
		Expect(http.StatusOK).JSON(&tun)
	env.AsUser(fx.Owner).Get(cfgPath).Expect(http.StatusOK).JSON(&cfg)
	if tun.Name != "proxy 2" || cfg.URL == nil || *cfg.URL != socksURL {
		t.Fatalf("after patch: %+v, %+v", tun, cfg)
	}
	env.AsUser(member).Delete("/tunnels/"+tun.ID.String()).ExpectProblem(http.StatusForbidden, httpapi.ProblemForbidden)
	env.AsUser(fx.Owner).Delete("/tunnels/" + tun.ID.String()).Expect(http.StatusNoContent)
	if l, _ := tunnelsOf(t, env.AsUser(member), fx.CompetitionID); len(l.Items) != 0 {
		t.Fatalf("after delete: %+v", l)
	}
}

func TestTunnelSupervisor(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	sup, other := env.CreateSupervisor(fx.TeamID, fx.Owner, "overseer"), env.CreateSupervisor(fx.TeamID, fx.Owner, "other")
	worker := env.AddWorker(sup, "claude-1", &fx.ChallengeID)
	supC, otherC := env.AsAgent(env.CreateAgentToken(sup.ID)), env.AsAgent(env.CreateAgentToken(other.ID))
	workerC := env.AsAgent(env.CreateAgentToken(worker.ID))
	owner := env.AsUser(fx.Owner)
	path := "/competitions/" + fx.CompetitionID.String() + "/tunnels"

	checkin := func() api.MyFleetCheckin {
		t.Helper()
		var c api.MyFleetCheckin
		supC.Post("/me/fleet/checkin", nil).Expect(http.StatusOK).JSON(&c)
		return c
	}
	changed := func(c api.MyFleetCheckin, text string) {
		t.Helper()
		for _, e := range c.Events {
			if e.Type == api.FleetTunnelChanged && strings.Contains(e.Message, text) && e.Worker == nil {
				return
			}
		}
		t.Fatalf("no tunnel_changed event with %q: %+v", text, c.Events)
	}
	checkin() // the first check-in reports no events

	var behind api.MyChallenge
	workerC.Get("/me/challenge").Expect(http.StatusOK).JSON(&behind)
	if behind.BehindTunnel {
		t.Fatal("behind_tunnel without tunnels")
	}

	// A supervisor and the server can't share a config.
	owner.Post(path, map[string]any{"name": "proxy", "kind": "socks5", "config": map[string]any{"url": socksURL},
		"for_server": true, "supervisor_id": sup.ID}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	// Only an active supervisor of the team.
	p := owner.Post(path, map[string]any{"name": "proxy", "kind": "socks5", "config": map[string]any{"url": socksURL},
		"supervisor_id": worker.ID}).ExpectProblem(http.StatusUnprocessableEntity, httpapi.ProblemValidation)
	if !fieldErrors(p)["supervisor_id"] {
		t.Fatalf("errors: %+v", p.Errors)
	}

	var tun api.Tunnel
	owner.Post(path, map[string]any{"name": "proxy", "kind": "socks5", "config": map[string]any{"url": socksURL},
		"supervisor_id": sup.ID}).Expect(http.StatusCreated).JSON(&tun)
	if tun.Supervisor == nil || tun.Supervisor.ID != sup.ID || tun.Supervisor.Owner.ID != fx.Owner.ID {
		t.Fatalf("supervisor: %+v", tun.Supervisor)
	}
	// One tunnel per supervisor and competition.
	owner.Post(path, map[string]any{"name": "proxy 2", "kind": "socks5", "config": map[string]any{"url": socksURL},
		"supervisor_id": sup.ID}).ExpectProblem(http.StatusConflict, httpapi.ProblemConflict)
	changed(checkin(), "was assigned to you")
	workerC.Get("/me/challenge").Expect(http.StatusOK).JSON(&behind)
	if !behind.BehindTunnel {
		t.Fatal("behind_tunnel is false with a tunnel")
	}

	// The snapshot lists it without secrets; the config is for its supervisor only.
	res := supC.Get("/me/fleet").Expect(http.StatusOK)
	var f api.Fleet
	res.JSON(&f)
	if len(f.Tunnels) != 1 || f.Tunnels[0].ID != tun.ID || strings.Contains(string(res.Body), "socks-secret") {
		t.Fatalf("fleet tunnels: %s", res.Body)
	}
	cfgPath := "/me/fleet/tunnels/" + tun.ID.String()
	var cfg api.FleetTunnelConfig
	supC.Get(cfgPath).Expect(http.StatusOK).JSON(&cfg)
	if cfg.ID != tun.ID || cfg.Config.URL == nil || *cfg.Config.URL != socksURL || cfg.CompetitionName != "Practice CTF" {
		t.Fatalf("config: %+v", cfg)
	}
	otherC.Get(cfgPath).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	workerC.Get(cfgPath).ExpectProblem(http.StatusForbidden, httpapi.ProblemSupervisorOnly)

	owner.Patch("/tunnels/"+tun.ID.String(), map[string]any{"notes": "now with notes"}).Expect(http.StatusOK)
	changed(checkin(), "changed")
	owner.Patch("/tunnels/"+tun.ID.String(), map[string]any{"supervisor_id": other.ID}).Expect(http.StatusOK)
	changed(checkin(), "no longer yours")
	supC.Get(cfgPath).ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
	otherC.Get(cfgPath).Expect(http.StatusOK)
	if c := checkin(); len(c.Events) != 0 {
		t.Fatalf("events without changes: %+v", c.Events)
	}
}

// TestServerTunnel creates a competition whose CTFd is reachable only
// through a WireGuard tunnel: the fake CTFd listens on the peer's userspace
// network, which no host route reaches.
func TestServerTunnel(t *testing.T) {
	env := testutil.New(t)
	engine := compsync.For(env.Deps)
	t.Cleanup(engine.Wait)
	fake := ctfdtest.New()
	t.Cleanup(fake.Close)
	fake.SeedDefault()
	peer := tunneltest.NewWireGuardPeer(t)
	ctfdURL := peer.Serve(t, 80, fake.Config.Handler)
	owner := env.CreateUser("owner")
	teamID := env.CreateTeam(owner, "Team")
	c := env.AsUser(owner)

	body := map[string]any{"team_id": teamID, "name": "Tunnelled CTF", "provider_kind": "ctfd",
		"integration": map[string]any{"base_url": ctfdURL, "auth_mode": "token", "credentials": map[string]any{"token": "test-token"}},
		"tunnel":      map[string]any{"name": "organizer vpn", "kind": "wireguard", "config": map[string]any{"conf": peer.ClientConf()}},
	}
	var comp api.Competition
	c.Post("/competitions", body).Expect(http.StatusCreated).JSON(&comp)
	engine.Wait()
	var n int
	if err := env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM challenges WHERE competition_id = $1`, comp.ID).Scan(&n); err != nil || n == 0 {
		t.Fatalf("challenges imported through the tunnel: %d (%v)", n, err)
	}

	l, raw := tunnelsOf(t, c, comp.ID)
	if len(l.Items) != 1 || !l.Items[0].ForServer || l.Items[0].ServerState == nil || l.Items[0].ServerState.State != api.TunnelUp ||
		strings.Contains(raw, "PrivateKey") {
		t.Fatalf("tunnels: %s", raw)
	}
	tun := l.Items[0]
	// One server tunnel per competition.
	c.Post("/competitions/"+comp.ID.String()+"/tunnels", map[string]any{"name": "proxy", "kind": "socks5",
		"config": map[string]any{"url": socksURL}, "for_server": true}).ExpectProblem(http.StatusConflict, httpapi.ProblemConflict)
	// Changing the integration verifies it through the tunnel.
	c.Put("/competitions/"+comp.ID.String()+"/integration", map[string]any{"base_url": ctfdURL, "auth_mode": "token"}).
		Expect(http.StatusOK)
	// Handing the tunnel to nobody closes the server's connection.
	var updated api.Tunnel
	c.Patch("/tunnels/"+tun.ID.String(), map[string]any{"for_server": false}).Expect(http.StatusOK).JSON(&updated)
	if updated.ForServer || updated.ServerState != nil {
		t.Fatalf("after for_server false: %+v", updated)
	}
	// Given back to the server, it is verified again, and connects at the next sync.
	c.Patch("/tunnels/"+tun.ID.String(), map[string]any{"for_server": true}).Expect(http.StatusOK).JSON(&updated)
	if updated.ServerState == nil || updated.ServerState.State != api.TunnelIdle {
		t.Fatalf("after for_server true: %+v", updated.ServerState)
	}
}
