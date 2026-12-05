package integration

import (
	"context"
	"encoding/json"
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

// Register mounts the integration endpoints.
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Human.Put("/competitions/{competitionId}/integration", h.put)       // updateCompetitionIntegration (admin)
	rt.Human.Get("/competitions/{competitionId}/tunnels", h.listTunnels)   // listCompetitionTunnels
	rt.Human.Post("/competitions/{competitionId}/tunnels", h.createTunnel) // createCompetitionTunnel (admin)
	rt.Human.Patch("/tunnels/{tunnelId}", h.updateTunnel)                  // updateTunnel (admin)
	rt.Human.Delete("/tunnels/{tunnelId}", h.deleteTunnel)                 // deleteTunnel (admin)
	rt.Human.Get("/tunnels/{tunnelId}/config", h.getTunnelConfig)          // getTunnelConfig (admin)
}

type handler struct {
	d *app.Deps
}

func (h *handler) put(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	// Admins only: the stored credentials are the team's account on the
	// provider, and this decides where requests carrying them go.
	if !h.d.Authz.TeamRole(w, r, comp.TeamID, domain.RoleAdmin) {
		return
	}
	var req api.IntegrationInput
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	if domain.ProviderKind(comp.ProviderKind) == domain.ProviderManual {
		httpapi.Conflict(w, r, httpapi.ProblemNotSyncable, "Manual competitions have no provider integration.")
		return
	}
	ctx := r.Context()
	existing, err := h.d.Queries.IntegrationGetByCompetition(ctx, comp.ID)
	hasRow := err == nil
	if err != nil && !db.IsNoRows(err) {
		httpapi.Internal(w, r, err)
		return
	}
	var stored *provider.Credentials
	if hasRow && len(existing.EncryptedCredentials) > 0 {
		c, err := OpenCredentials(h.d.Secrets, comp.ID, existing.EncryptedCredentials)
		if err == nil {
			stored = &c
		} else if !req.Credentials.Set {
			httpapi.InvalidField(w, r, "credentials", ErrCredentialsUnreadable.Error())
			return
		}
	}
	var v httpapi.Validator
	// Stored credentials are only reused for the same origin and auth mode:
	// otherwise they would be sent to whatever host the new base_url names.
	if stored != nil && !req.Credentials.Set &&
		(!SameOrigin(existing.BaseUrl, strings.TrimSpace(req.BaseURL)) || existing.AuthMode != string(req.AuthMode)) {
		stored = nil
		if req.AuthMode != domain.AuthModeNone {
			v.Add("credentials", "must be sent again when the base URL's scheme, host or port or the auth mode changes")
		}
	}
	res := Validate(&v, "", req, stored)
	if v.Failed(w, r) {
		return
	}
	defer Lock(comp.ID)()
	t, err := h.d.Queries.TunnelForServer(ctx, comp.ID)
	if err != nil && !db.IsNoRows(err) {
		httpapi.Internal(w, r, err)
		return
	}
	var server *store.Tunnel
	if err == nil {
		server = &t
	}
	info, err := h.verifyIntegration(ctx, comp, ProviderConfig(res), server)
	if err != nil {
		writeProviderError(w, r, err)
		return
	}
	sealed, err := Seal(h.d.Secrets, comp.ID, res.Credentials)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	var row store.CompetitionIntegration
	err = h.d.InTx(ctx, func(q *store.Queries) error {
		var err error
		if hasRow {
			row, err = q.IntegrationUpdate(ctx, store.IntegrationUpdateParams{
				CompetitionID: comp.ID, BaseUrl: res.BaseURL, AuthMode: string(res.AuthMode),
				EncryptedCredentials: sealed, Settings: SettingsJSON(res.Settings), UpdatedAt: now,
			})
		} else {
			id, idErr := uuid.NewV7()
			if idErr != nil {
				return idErr
			}
			row, err = q.IntegrationCreate(ctx, store.IntegrationCreateParams{
				ID: id, CompetitionID: comp.ID, BaseUrl: res.BaseURL, AuthMode: string(res.AuthMode),
				EncryptedCredentials: sealed, Settings: SettingsJSON(res.Settings),
			})
		}
		if err != nil {
			return err
		}
		if err := StoreProviderInfo(ctx, q, comp.ID, info); err != nil {
			return err
		}
		// Synchronise with the new settings as soon as the scheduler ticks.
		return q.IntegrationScheduleSync(ctx, store.IntegrationScheduleSyncParams{ID: comp.ID, NextSyncAt: &now})
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	Forget(comp.ID)
	httpapi.WriteJSON(w, http.StatusOK, RowToAPI(row))
}

// verifyIntegration verifies cfg, through the competition's server tunnel t
// when it has one: its running connection closes first, and the check opens
// its own. The caller holds Lock.
func (h *handler) verifyIntegration(ctx context.Context, comp store.Competition, cfg provider.Config, t *store.Tunnel) (provider.CompetitionInfo, error) {
	kind := domain.ProviderKind(comp.ProviderKind)
	if t == nil {
		return Verify(ctx, h.d, kind, cfg)
	}
	tc, err := tunnel.OpenConfig(h.d.Secrets, t.ID, t.EncryptedConfig)
	if err != nil {
		return provider.CompetitionInfo{}, &provider.Error{Kind: provider.ErrAuth, Message: tunnel.ErrConfigUnreadable.Error(), Err: err}
	}
	Forget(comp.ID)
	return VerifyVia(ctx, h.d, kind, cfg, domain.TunnelKind(t.Kind), tc)
}

// StoreProviderInfo writes the provider-reported standing (NULL when not
// reported) and replaces the competition's provider metadata.
func StoreProviderInfo(ctx context.Context, q *store.Queries, competitionID uuid.UUID, info provider.CompetitionInfo) error {
	return q.CompetitionSetProviderInfo(ctx, store.CompetitionSetProviderInfoParams{
		ID: competitionID, Score: info.Score, Rank: info.Rank, ProviderMetadata: MetadataJSON(info),
	})
}

// MetadataJSON is the competitions.provider_metadata object of info.
func MetadataJSON(info provider.CompetitionInfo) json.RawMessage {
	m := map[string]any{}
	for k, v := range info.Metadata {
		m[k] = v
	}
	if info.Name != "" {
		m["competition_name"] = info.Name
	}
	if info.AccountMode != "" {
		m["account_mode"] = info.AccountMode
	}
	if info.AccountName != "" {
		m["account_name"] = info.AccountName
	}
	if info.AccountID != "" {
		m["account_id"] = info.AccountID
	}
	if info.UserName != "" {
		m["user_name"] = info.UserName
	}
	b, err := json.Marshal(m)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}
