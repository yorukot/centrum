package integration

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/tunnel"
)

// Adapters are cached per competition, integration version and server
// tunnel version, so a password-mode session (or detected account mode) is
// reused across runs and downloads, and the server tunnel stays open
// between them. Changing the integration or the tunnel bumps an updated_at
// and thus the key. The cache owns the tunnels: dropping an entry closes
// its tunnel (docs/src/content/docs/server/tunnels.md, "Lifecycle").
type cacheKey struct {
	competitionID   uuid.UUID
	updatedAt       time.Time
	tunnelID        uuid.UUID // uuid.Nil without a server tunnel
	tunnelUpdatedAt time.Time
}

type cached struct {
	p        provider.CompetitionProvider
	tun      tunnel.Tunnel // nil without a server tunnel
	tunnelID uuid.UUID
}

var (
	cacheMu sync.Mutex
	cache   = map[cacheKey]cached{}
	// locks serialise opening, verifying and changing a competition's
	// server tunnel, so one config never runs twice.
	locks = map[uuid.UUID]*sync.Mutex{}
	// states are the server tunnels' connections, by tunnel ID (none: idle).
	states = map[uuid.UUID]api.TunnelServerState{}
)

const maxCached = 256

// Lock takes the competition's tunnel lock and returns its unlock. Hold it
// across closing the server's tunnel, verifying through a new one and
// committing the change, so no synchronisation opens the old config
// meanwhile.
func Lock(competitionID uuid.UUID) (unlock func()) {
	cacheMu.Lock()
	m := locks[competitionID]
	if m == nil {
		m = new(sync.Mutex)
		locks[competitionID] = m
	}
	cacheMu.Unlock()
	m.Lock()
	return m.Unlock
}

// Open returns the (cached) provider adapter of a provider-backed
// competition, connected through its server tunnel when it has one.
func Open(ctx context.Context, d *app.Deps, comp store.Competition) (provider.CompetitionProvider, error) {
	kind := domain.ProviderKind(comp.ProviderKind)
	if kind == domain.ProviderManual {
		return nil, ErrNoIntegration
	}
	defer Lock(comp.ID)()
	row, cfg, err := Config(ctx, d, d.Queries, comp)
	if err != nil {
		return nil, err
	}
	key := cacheKey{competitionID: comp.ID, updatedAt: row.UpdatedAt}
	t, err := d.Queries.TunnelForServer(ctx, comp.ID)
	hasTunnel := err == nil
	if err != nil && !db.IsNoRows(err) {
		return nil, err
	}
	if hasTunnel {
		key.tunnelID, key.tunnelUpdatedAt = t.ID, t.UpdatedAt
	}
	cacheMu.Lock()
	c, ok := cache[key]
	cacheMu.Unlock()
	if ok && (c.tun == nil || !tunnel.Down(c.tun)) {
		return c.p, nil
	}
	Forget(comp.ID) // an older version's tunnel closes before the new one opens
	c = cached{tunnelID: key.tunnelID}
	if hasTunnel {
		if c.tun, err = openServerTunnel(ctx, d, t); err != nil {
			return nil, err
		}
		cfg.Dial = c.tun.DialContext
	}
	if c.p, err = provider.New(kind, cfg); err != nil {
		closeEntries([]cached{c})
		return nil, err
	}
	cacheMu.Lock()
	var evicted []cached
	for k, e := range cache {
		if len(cache) < maxCached {
			break
		}
		delete(cache, k)
		evicted = append(evicted, e)
	}
	cache[key] = c
	cacheMu.Unlock()
	closeEntries(evicted)
	return c.p, nil
}

// openServerTunnel connects the server through t, recording its state.
func openServerTunnel(ctx context.Context, d *app.Deps, t store.Tunnel) (tunnel.Tunnel, error) {
	cfg, err := tunnel.OpenConfig(d.Secrets, t.ID, t.EncryptedConfig)
	if err != nil {
		pe := &provider.Error{Kind: provider.ErrAuth, Message: tunnel.ErrConfigUnreadable.Error(), Err: err}
		setState(d, t.ID, api.TunnelFailed, pe.Message)
		return nil, pe
	}
	setState(d, t.ID, api.TunnelConnecting, "")
	tun, err := tunnel.Open(ctx, domain.TunnelKind(t.Kind), cfg, Network(d.Config))
	if err != nil {
		msg := err.Error()
		if pe := provider.AsError(err); pe != nil {
			msg = pe.Message
		}
		setState(d, t.ID, api.TunnelFailed, msg)
		return nil, err
	}
	setState(d, t.ID, api.TunnelUp, "")
	return tun, nil
}

func setState(d *app.Deps, tunnelID uuid.UUID, state, msg string) {
	s := api.TunnelServerState{State: state, Since: new(d.Now())}
	if msg != "" {
		s.Error = &msg
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	states[tunnelID] = s
}

// ServerState is the server's connection through t; nil unless t is the
// server's.
func ServerState(t store.Tunnel) *api.TunnelServerState {
	if !t.ForServer {
		return nil
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if s, ok := states[t.ID]; ok {
		return &s
	}
	return &api.TunnelServerState{State: api.TunnelIdle}
}

// Forget drops the cached adapter of a competition and closes its tunnel.
func Forget(competitionID uuid.UUID) {
	cacheMu.Lock()
	var dropped []cached
	for k, e := range cache {
		if k.competitionID == competitionID {
			delete(cache, k)
			dropped = append(dropped, e)
		}
	}
	cacheMu.Unlock()
	closeEntries(dropped)
}

// CloseAll closes every tunnel, at shutdown.
func CloseAll() {
	cacheMu.Lock()
	var all []cached
	for k, e := range cache {
		delete(cache, k)
		all = append(all, e)
	}
	cacheMu.Unlock()
	closeEntries(all)
}

// closeEntries closes the entries' tunnels; their state goes back to idle.
func closeEntries(entries []cached) {
	for _, e := range entries {
		if e.tun == nil {
			continue
		}
		_ = e.tun.Close()
		cacheMu.Lock()
		delete(states, e.tunnelID)
		cacheMu.Unlock()
	}
}

// VerifyVia is Verify through a server tunnel opened for the check and
// closed after it. The caller holds Lock and has closed the competition's
// running tunnel (Forget): a VPN often takes one connection per config.
func VerifyVia(ctx context.Context, d *app.Deps, kind domain.ProviderKind, cfg provider.Config,
	tunnelKind domain.TunnelKind, tc tunnel.Config) (provider.CompetitionInfo, error) {
	tun, err := tunnel.Open(ctx, tunnelKind, tc, Network(d.Config))
	if err != nil {
		return provider.CompetitionInfo{}, err
	}
	defer tun.Close()
	cfg.Dial = tun.DialContext
	return Verify(ctx, d, kind, cfg)
}
