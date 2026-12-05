package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/tunnel"
)

// Tunnels reach a competition's network through a VPN, an SSH jump host or
// a proxy, for the server or for one supervisor's machine
// (docs/src/content/docs/server/tunnels.md). Every change is the admins':
// a tunnel decides where traffic goes, and its config is a secret.

// TunnelInput is a validated tunnel, ready to be verified and stored.
type TunnelInput struct {
	Name, Notes string
	Kind        domain.TunnelKind
	Config      tunnel.Config
	Summary     api.TunnelSummary
}

// checkUse validates who uses a tunnel: the server, one supervisor, or
// nobody yet.
func checkUse(v *httpapi.Validator, prefix string, comp store.Competition, kind domain.TunnelKind, forServer, hasSupervisor bool) {
	if !forServer {
		return
	}
	switch {
	case hasSupervisor:
		v.Add(prefix+"supervisor_id", "must be null for a tunnel the server uses: a config works in one place at a time")
	case comp.ProviderKind == string(domain.ProviderManual):
		v.Add(prefix+"for_server", "is not available: a manual competition has no provider for the server to reach")
	}
}

// ValidateServerTunnel checks the tunnel of a new competition (prefix
// "tunnel."), which the server uses.
func ValidateServerTunnel(v *httpapi.Validator, in api.ServerTunnelInput, providerKind domain.ProviderKind) TunnelInput {
	ti := TunnelInput{Name: strings.TrimSpace(in.Name), Notes: in.Notes, Kind: in.Kind}
	if providerKind == domain.ProviderManual {
		v.Add("tunnel", "must be omitted for manual competitions: there is no provider for the server to reach")
		return ti
	}
	v.Length("tunnel.name", ti.Name, 1, 100)
	v.Length("tunnel.notes", ti.Notes, 0, 4000)
	if !tunnel.Valid(in.Kind) {
		v.Add("tunnel.kind", "must be one of "+tunnel.Kinds)
		return ti
	}
	ti.Config, ti.Summary = tunnel.Check(v, "tunnel.config.", in.Kind, tunnel.Config{}, in.Config)
	checkUse(v, "tunnel.", store.Competition{ProviderKind: string(providerKind)}, in.Kind, true, false)
	return ti
}

// PinHostKey reads and pins an SSH host's key when the config has none.
func (ti *TunnelInput) PinHostKey(ctx context.Context, d *app.Deps) error {
	if ti.Kind != domain.TunnelSSH || ti.Config.HostKey != "" {
		return nil
	}
	key, err := tunnel.ReadHostKey(ctx, ti.Config.URL, Network(d.Config))
	if err != nil {
		return err
	}
	ti.Config.HostKey = key
	ti.Summary = tunnel.Summarize(ti.Kind, ti.Config)
	return nil
}

// NewTunnel is a tunnel row to insert.
type NewTunnel struct {
	ID, TeamID, CompetitionID uuid.UUID
	Input                     TunnelInput
	ForServer                 bool
	SupervisorID, CreatedBy   *uuid.UUID
}

// InsertTunnel seals the config and inserts the tunnel. A unique violation
// of tunnels_server_key or tunnels_supervisor_key is the caller's 409.
func InsertTunnel(ctx context.Context, d *app.Deps, q *store.Queries, t NewTunnel) error {
	sealed, err := tunnel.Seal(d.Secrets, t.ID, t.Input.Config)
	if err != nil {
		return err
	}
	_, err = q.TunnelCreate(ctx, store.TunnelCreateParams{
		ID: t.ID, TeamID: t.TeamID, CompetitionID: t.CompetitionID, Name: t.Input.Name, Kind: string(t.Input.Kind),
		EncryptedConfig: sealed, Summary: summaryJSON(t.Input.Summary), Notes: t.Input.Notes,
		ForServer: t.ForServer, SupervisorID: t.SupervisorID, CreatedByUserID: t.CreatedBy,
	})
	return err
}

func summaryJSON(s api.TunnelSummary) json.RawMessage {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err) // plain strings and slices
	}
	return b
}

const serverTaken = "The competition already has a tunnel the server uses."

// serverTunnelFree answers 409 when the competition has a server tunnel
// already, before a new one is verified (tunnels_server_key catches races).
func (h *handler) serverTunnelFree(w http.ResponseWriter, r *http.Request, competitionID uuid.UUID) bool {
	_, err := h.d.Queries.TunnelForServer(r.Context(), competitionID)
	switch {
	case err == nil:
		httpapi.Conflict(w, r, httpapi.ProblemConflict, serverTaken)
	case db.IsNoRows(err):
		return true
	default:
		httpapi.Internal(w, r, err)
	}
	return false
}

// TunnelConflict writes the 409 of a unique violation on tunnels and
// reports whether err was one.
func TunnelConflict(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case db.IsUniqueViolation(err, "tunnels_server_key"):
		httpapi.Conflict(w, r, httpapi.ProblemConflict, serverTaken)
	case db.IsUniqueViolation(err, "tunnels_supervisor_key"):
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The supervisor already has a tunnel for this competition.")
	default:
		return false
	}
	return true
}

// errBadSupervisor: supervisor_id is not an active supervisor of the team.
var errBadSupervisor = errors.New("not an active supervisor of the team")

// checkSupervisor locks the agent and checks that it is an active supervisor
// of the team.
func checkSupervisor(ctx context.Context, q *store.Queries, teamID, id uuid.UUID) error {
	a, err := q.AgentLock(ctx, id)
	if db.IsNoRows(err) {
		return errBadSupervisor
	}
	if err != nil {
		return err
	}
	if a.TeamID != teamID || a.Kind != string(domain.AgentSupervisor) || a.ArchivedAt != nil {
		return errBadSupervisor
	}
	return nil
}

// writeProviderError writes the 422 of a failed verification or host key
// read.
func writeProviderError(w http.ResponseWriter, r *http.Request, err error) {
	httpapi.WriteError(w, r, http.StatusUnprocessableEntity, httpapi.ProblemProviderError, ProblemDetail(err))
}

// verifyServer checks that the server reaches the competition's provider
// through the tunnel, writing the 422 when it doesn't. The caller holds Lock
// and has closed the running tunnel.
func (h *handler) verifyServer(w http.ResponseWriter, r *http.Request, comp store.Competition, ti TunnelInput) bool {
	ctx := r.Context()
	_, cfg, err := Config(ctx, h.d, h.d.Queries, comp)
	if err == nil {
		_, err = VerifyVia(ctx, h.d, domain.ProviderKind(comp.ProviderKind), cfg, ti.Kind, ti.Config)
	}
	switch {
	case err == nil:
		return true
	case provider.AsError(err) != nil || errors.Is(err, ErrNoIntegration):
		writeProviderError(w, r, err)
	default:
		httpapi.Internal(w, r, err)
	}
	return false
}

func tunnelToAPI(row store.TunnelGetFullRow) api.Tunnel {
	t := row.Tunnel
	out := api.Tunnel{
		ID: t.ID, CompetitionID: t.CompetitionID, Name: t.Name, Kind: domain.TunnelKind(t.Kind),
		Summary: tunnel.ParseSummary(t.Summary), Notes: t.Notes, ForServer: t.ForServer,
		ServerState: ServerState(t), CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
	if t.SupervisorID != nil {
		out.Supervisor = &api.AgentRef{ID: *t.SupervisorID, Name: *row.SupervisorName,
			Owner: api.UserRef{ID: *row.SupervisorOwnerID, DisplayName: *row.SupervisorOwnerName}}
	}
	if t.CreatedByUserID != nil {
		out.CreatedBy = &api.UserRef{ID: *t.CreatedByUserID, DisplayName: *row.CreatedByName}
	}
	return out
}

func (h *handler) writeTunnel(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) {
	row, err := h.d.Queries.TunnelGetFull(r.Context(), id)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, status, tunnelToAPI(row))
}

func (h *handler) listTunnels(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	rows, err := h.d.Queries.TunnelListForCompetition(r.Context(), comp.ID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items := make([]api.Tunnel, len(rows))
	for i, row := range rows {
		items[i] = tunnelToAPI(store.TunnelGetFullRow(row))
	}
	httpapi.WriteJSON(w, http.StatusOK, api.TunnelList{Items: items})
}

func (h *handler) createTunnel(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	if !h.d.Authz.TeamRole(w, r, comp.TeamID, domain.RoleAdmin) {
		return
	}
	var req api.CreateTunnelRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	var v httpapi.Validator
	ti := TunnelInput{Name: strings.TrimSpace(req.Name), Notes: req.Notes, Kind: req.Kind}
	v.Length("name", ti.Name, 1, 100)
	v.Length("notes", ti.Notes, 0, 4000)
	if tunnel.Valid(req.Kind) {
		ti.Config, ti.Summary = tunnel.Check(&v, "config.", req.Kind, tunnel.Config{}, req.Config)
	} else {
		v.Add("kind", "must be one of "+tunnel.Kinds)
	}
	checkUse(&v, "", comp, req.Kind, req.ForServer, req.SupervisorID != nil)
	if v.Failed(w, r) {
		return
	}
	ctx := r.Context()
	if err := ti.PinHostKey(ctx, h.d); err != nil {
		writeProviderError(w, r, err)
		return
	}
	if req.ForServer {
		defer Lock(comp.ID)()
		if !h.serverTunnelFree(w, r, comp.ID) || !h.verifyServer(w, r, comp, ti) {
			return
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	p := httpapi.MustPrincipal(r)
	err = h.d.InTx(ctx, func(q *store.Queries) error {
		if req.SupervisorID != nil {
			if err := checkSupervisor(ctx, q, comp.TeamID, *req.SupervisorID); err != nil {
				return err
			}
		}
		err := InsertTunnel(ctx, h.d, q, NewTunnel{
			ID: id, TeamID: comp.TeamID, CompetitionID: comp.ID, Input: ti,
			ForServer: req.ForServer, SupervisorID: req.SupervisorID, CreatedBy: &p.UserID,
		})
		if err != nil || !req.ForServer {
			return err
		}
		now := h.d.Now()
		return q.IntegrationScheduleSync(ctx, store.IntegrationScheduleSyncParams{ID: comp.ID, NextSyncAt: &now})
	})
	if !h.tunnelTxDone(w, r, err) {
		return
	}
	h.writeTunnel(w, r, http.StatusCreated, id)
}

// tunnelTxDone writes the response of a failed tunnel transaction and
// reports whether it succeeded.
func (h *handler) tunnelTxDone(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, errBadSupervisor):
		httpapi.InvalidField(w, r, "supervisor_id", "must be an active supervisor of the workspace")
	case db.IsNoRows(err):
		httpapi.NotFound(w, r)
	case TunnelConflict(w, r, err):
	default:
		httpapi.Internal(w, r, err)
	}
	return false
}

// loadTunnel loads the {tunnelId} path parameter and its competition for an
// admin of its team.
func (h *handler) loadTunnel(w http.ResponseWriter, r *http.Request) (store.Tunnel, store.Competition, bool) {
	id, ok := httpapi.PathUUID(w, r, "tunnelId")
	if !ok {
		return store.Tunnel{}, store.Competition{}, false
	}
	t, err := h.d.Queries.TunnelGet(r.Context(), id)
	if db.IsNoRows(err) {
		httpapi.NotFound(w, r)
		return t, store.Competition{}, false
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return t, store.Competition{}, false
	}
	comp, ok := h.d.Authz.CompetitionByID(w, r, t.CompetitionID)
	if !ok || !h.d.Authz.TeamRole(w, r, comp.TeamID, domain.RoleAdmin) {
		return t, comp, false
	}
	return t, comp, true
}

func (h *handler) updateTunnel(w http.ResponseWriter, r *http.Request) {
	t, comp, ok := h.loadTunnel(w, r)
	if !ok {
		return
	}
	var req api.UpdateTunnelRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	kind := domain.TunnelKind(t.Kind)
	stored, err := tunnel.OpenConfig(h.d.Secrets, t.ID, t.EncryptedConfig)
	if err != nil && req.Config == nil {
		httpapi.InvalidField(w, r, "config", tunnel.ErrConfigUnreadable.Error())
		return
	}
	ti := TunnelInput{Name: t.Name, Notes: t.Notes, Kind: kind, Config: stored, Summary: tunnel.ParseSummary(t.Summary)}
	forServer, supervisorID := t.ForServer, t.SupervisorID
	var v httpapi.Validator
	if req.Name != nil {
		ti.Name = strings.TrimSpace(*req.Name)
		v.Length("name", ti.Name, 1, 100)
	}
	if req.Notes != nil {
		ti.Notes = *req.Notes
		v.Length("notes", ti.Notes, 0, 4000)
	}
	if req.ForServer != nil {
		forServer = *req.ForServer
	}
	if req.SupervisorID.Set {
		supervisorID = req.SupervisorID.Ptr()
	}
	if req.Config != nil {
		before := ti.Summary.Endpoint
		ti.Config, ti.Summary = tunnel.Check(&v, "config.", kind, stored, *req.Config)
		// Another SSH host is pinned again, unless its key comes along.
		if kind == domain.TunnelSSH && !req.Config.HostKey.Set && ti.Summary.Endpoint != before {
			ti.Config.HostKey, ti.Summary.HostKeyFingerprint = "", nil
		}
	}
	checkUse(&v, "", comp, kind, forServer, supervisorID != nil)
	if v.Failed(w, r) {
		return
	}
	ctx := r.Context()
	if err := ti.PinHostKey(ctx, h.d); err != nil {
		writeProviderError(w, r, err)
		return
	}
	if t.ForServer || forServer {
		defer Lock(comp.ID)()
		if t.ForServer {
			Forget(comp.ID) // the server's connection closes before the config runs elsewhere
		} else if !h.serverTunnelFree(w, r, comp.ID) {
			return
		}
		if forServer && (req.Config != nil || !t.ForServer) && !h.verifyServer(w, r, comp, ti) {
			return
		}
	}
	sealed, err := tunnel.Seal(h.d.Secrets, t.ID, ti.Config)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	err = h.d.InTx(ctx, func(q *store.Queries) error {
		if _, err := q.TunnelLock(ctx, t.ID); err != nil {
			return err
		}
		if supervisorID != nil && req.SupervisorID.Set {
			if err := checkSupervisor(ctx, q, comp.TeamID, *supervisorID); err != nil {
				return err
			}
		}
		now := h.d.Now()
		if _, err := q.TunnelUpdate(ctx, store.TunnelUpdateParams{
			ID: t.ID, Name: ti.Name, EncryptedConfig: sealed, Summary: summaryJSON(ti.Summary), Notes: ti.Notes,
			ForServer: forServer, SupervisorID: supervisorID, UpdatedAt: now,
		}); err != nil {
			return err
		}
		if !forServer {
			return nil
		}
		return q.IntegrationScheduleSync(ctx, store.IntegrationScheduleSyncParams{ID: comp.ID, NextSyncAt: &now})
	})
	if !h.tunnelTxDone(w, r, err) {
		return
	}
	h.writeTunnel(w, r, http.StatusOK, t.ID)
}

func (h *handler) deleteTunnel(w http.ResponseWriter, r *http.Request) {
	t, comp, ok := h.loadTunnel(w, r)
	if !ok {
		return
	}
	if t.ForServer {
		defer Lock(comp.ID)()
		Forget(comp.ID)
	}
	if err := h.d.Queries.TunnelDelete(r.Context(), t.ID); err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.NoContent(w)
}

func (h *handler) getTunnelConfig(w http.ResponseWriter, r *http.Request) {
	t, _, ok := h.loadTunnel(w, r)
	if !ok {
		return
	}
	cfg, err := tunnel.OpenConfig(h.d.Secrets, t.ID, t.EncryptedConfig)
	if err != nil {
		httpapi.Conflict(w, r, httpapi.ProblemConflict, tunnel.ErrConfigUnreadable.Error())
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, tunnel.ToAPI(domain.TunnelKind(t.Kind), cfg))
}
