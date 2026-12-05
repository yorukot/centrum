package competition

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	compsync "github.com/yorukot/centrum/backend/internal/competition/sync"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/integration"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Bounds of sync_interval_seconds.
const (
	MinSyncInterval = 15
	MaxSyncInterval = 86400
)

// fullRow is the shape shared by CompetitionGetFullRow and CompetitionListForTeamRow.
type fullRow struct {
	c                                          store.Competition
	createdByName                              *string
	baseURL, authMode                          *string
	hasCredentials                             bool
	settings                                   json.RawMessage
	integrationUpdatedAt                       *time.Time
	challenges, officialSolved, internalSolved int64
}

func toAPI(r fullRow) api.Competition {
	c := r.c
	out := api.Competition{
		ID: c.ID, TeamID: c.TeamID, Name: c.Name, Description: c.Description,
		ProviderKind: domain.ProviderKind(c.ProviderKind), StartsAt: c.StartsAt, EndsAt: c.EndsAt,
		SyncEnabled: c.SyncEnabled, SyncIntervalSeconds: c.SyncIntervalSeconds,
		LastSyncStartedAt: c.LastSyncStartedAt, LastSyncFinishedAt: c.LastSyncFinishedAt,
		LastSyncError: c.LastSyncError, LastSuccessfulSyncAt: c.LastSuccessfulSyncAt, NextSyncAt: c.NextSyncAt,
		Score: c.Score, Rank: c.Rank, ProviderMetadata: c.ProviderMetadata,
		ChallengeCount: r.challenges, OfficialSolvedCount: r.officialSolved, InternalSolvedCount: r.internalSolved,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, ArchivedAt: c.ArchivedAt,
	}
	if len(out.ProviderMetadata) == 0 {
		out.ProviderMetadata = json.RawMessage(`{}`)
	}
	if c.LastSyncStatus != nil {
		s := domain.SyncRunStatus(*c.LastSyncStatus)
		out.LastSyncStatus = &s
	}
	if c.CreatedByUserID != nil {
		name := ""
		if r.createdByName != nil {
			name = *r.createdByName
		}
		out.CreatedBy = &api.UserRef{ID: *c.CreatedByUserID, DisplayName: name}
	}
	if r.baseURL != nil && r.authMode != nil && r.integrationUpdatedAt != nil {
		out.Integration = integration.ToAPI(*r.baseURL, *r.authMode, r.hasCredentials, r.settings, *r.integrationUpdatedAt)
		out.CanSubmitFlags = domain.CanSubmitFlags(domain.ProviderKind(c.ProviderKind), *r.authMode, r.hasCredentials)
	}
	return out
}

func (h *handler) loadFull(ctx context.Context, id uuid.UUID) (api.Competition, error) {
	r, err := h.d.Queries.CompetitionGetFull(ctx, id)
	if err != nil {
		return api.Competition{}, err
	}
	return toAPI(fullRow{
		c: r.Competition, createdByName: r.CreatedByName, baseURL: r.IntegrationBaseUrl, authMode: r.IntegrationAuthMode,
		hasCredentials: r.IntegrationHasCredentials, settings: r.IntegrationSettings, integrationUpdatedAt: r.IntegrationUpdatedAt,
		challenges: r.ChallengeCount, officialSolved: r.OfficialSolvedCount, internalSolved: r.InternalSolvedCount,
	}), nil
}

func (h *handler) writeCompetition(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) {
	c, err := h.loadFull(r.Context(), id)
	if db.IsNoRows(err) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, status, c)
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.d.Authz.ListingTeam(w, r)
	if !ok {
		return
	}
	includeArchived, ok := httpapi.QueryBool(w, r, "include_archived", false)
	if !ok {
		return
	}
	rows, err := h.d.Queries.CompetitionListForTeam(r.Context(), store.CompetitionListForTeamParams{
		TeamID: teamID, IncludeArchived: includeArchived,
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items := make([]api.Competition, 0, len(rows))
	for _, x := range rows {
		items = append(items, toAPI(fullRow{
			c: x.Competition, createdByName: x.CreatedByName, baseURL: x.IntegrationBaseUrl, authMode: x.IntegrationAuthMode,
			hasCredentials: x.IntegrationHasCredentials, settings: x.IntegrationSettings, integrationUpdatedAt: x.IntegrationUpdatedAt,
			challenges: x.ChallengeCount, officialSolved: x.OfficialSolvedCount, internalSolved: x.InternalSolvedCount,
		}))
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, nil))
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	h.writeCompetition(w, r, http.StatusOK, comp.ID)
}

func checkSchedule(v *httpapi.Validator, starts, ends *time.Time) {
	if starts != nil && ends != nil && ends.Before(*starts) {
		v.Add("ends_at", "must not be before starts_at")
	}
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	var req api.CreateCompetitionRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	httpapi.DefaultTeamID(r, &req.TeamID) // optional: the workspace
	var v httpapi.Validator
	v.Check(req.TeamID != uuid.Nil, "team_id", "is required")
	if v.Failed(w, r) {
		return
	}
	if !h.d.Authz.TeamRole(w, r, req.TeamID, domain.RoleMember) {
		return
	}
	name := strings.TrimSpace(req.Name)
	v.Length("name", name, 1, 200)
	description := ""
	if req.Description != nil {
		description = *req.Description
		v.Length("description", description, 0, 20000)
	}
	v.Check(req.ProviderKind.Valid(), "provider_kind", "must be one of ctfd, manual")
	checkSchedule(&v, req.StartsAt, req.EndsAt)
	interval := int32(h.d.Config.SyncInterval / time.Second)
	if req.SyncIntervalSeconds != nil {
		interval = *req.SyncIntervalSeconds
		v.Check(interval >= MinSyncInterval && interval <= MaxSyncInterval, "sync_interval_seconds", "must be between 15 and 86400")
	}
	interval = min(max(interval, MinSyncInterval), MaxSyncInterval)
	syncEnabled := req.SyncEnabled == nil || *req.SyncEnabled

	var res integration.Resolved
	switch req.ProviderKind {
	case domain.ProviderManual:
		v.Check(req.Integration == nil, "integration", "must be omitted for manual competitions")
		syncEnabled = false
	case domain.ProviderCTFd:
		if req.Integration == nil {
			v.Add("integration", "is required for provider_kind ctfd")
		} else {
			res = integration.Validate(&v, "integration.", *req.Integration, nil)
		}
	}
	var serverTunnel *integration.TunnelInput
	if req.Tunnel != nil {
		ti := integration.ValidateServerTunnel(&v, *req.Tunnel, req.ProviderKind)
		serverTunnel = &ti
	}
	if v.Failed(w, r) {
		return
	}
	ctx := r.Context()
	providerKind := req.ProviderKind
	// Provider-backed: verify reachability and credentials before creating
	// anything, through the server tunnel when there is one.
	var verified *provider.CompetitionInfo
	if providerKind != domain.ProviderManual {
		info, err := h.verify(ctx, providerKind, integration.ProviderConfig(res), serverTunnel)
		if err != nil {
			httpapi.WriteError(w, r, http.StatusUnprocessableEntity, httpapi.ProblemProviderError, integration.ProblemDetail(err))
			return
		}
		verified = &info
	}

	id, err := uuid.NewV7()
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	var nextSync *time.Time
	if syncEnabled && providerKind != domain.ProviderManual {
		nextSync = &now
	}
	err = h.d.InTx(ctx, func(q *store.Queries) error {
		if _, err := q.CompetitionCreate(ctx, store.CompetitionCreateParams{
			ID: id, TeamID: req.TeamID, Name: name, Description: description, ProviderKind: string(providerKind),
			StartsAt: req.StartsAt, EndsAt: req.EndsAt, SyncEnabled: syncEnabled, SyncIntervalSeconds: interval,
			NextSyncAt: nextSync, CreatedByUserID: &p.UserID,
		}); err != nil {
			return err
		}
		if verified == nil {
			return nil
		}
		sealed, err := integration.Seal(h.d.Secrets, id, res.Credentials)
		if err != nil {
			return err
		}
		integrationID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := q.IntegrationCreate(ctx, store.IntegrationCreateParams{
			ID: integrationID, CompetitionID: id, BaseUrl: res.BaseURL, AuthMode: string(res.AuthMode),
			EncryptedCredentials: sealed, Settings: integration.SettingsJSON(res.Settings),
		}); err != nil {
			return err
		}
		if serverTunnel != nil {
			tunnelID, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if err := integration.InsertTunnel(ctx, h.d, q, integration.NewTunnel{
				ID: tunnelID, TeamID: req.TeamID, CompetitionID: id, Input: *serverTunnel,
				ForServer: true, CreatedBy: &p.UserID,
			}); err != nil {
				return err
			}
		}
		return integration.StoreProviderInfo(ctx, q, id, *verified)
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if verified != nil {
		// The initial import runs in the background (it outlives the request).
		if _, err := h.engine.Start(context.WithoutCancel(ctx), id, domain.SyncTriggerInitial, &p.UserID); err != nil &&
			!errors.Is(err, compsync.ErrInProgress) && !errors.Is(err, compsync.ErrShuttingDown) {
			httpapi.LoggerFrom(ctx).Error("start initial synchronisation", slog.Any("competition_id", id), slog.Any("error", err))
		}
	}
	h.writeCompetition(w, r, http.StatusCreated, id)
}

// verify checks a new competition's integration, through its server tunnel
// t when there is one (opened for the check, then closed).
func (h *handler) verify(ctx context.Context, kind domain.ProviderKind, cfg provider.Config, t *integration.TunnelInput) (provider.CompetitionInfo, error) {
	if t == nil {
		return integration.Verify(ctx, h.d, kind, cfg)
	}
	if err := t.PinHostKey(ctx, h.d); err != nil {
		return provider.CompetitionInfo{}, err
	}
	return integration.VerifyVia(ctx, h.d, kind, cfg, t.Kind, t.Config)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	var req api.UpdateCompetitionRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	if req.Archived != nil && !h.d.Authz.TeamRole(w, r, comp.TeamID, domain.RoleAdmin) {
		return
	}
	var v httpapi.Validator
	v.Check(req.Name != nil || req.Description != nil || req.StartsAt.Set || req.EndsAt.Set ||
		req.SyncEnabled != nil || req.SyncIntervalSeconds != nil || req.Archived != nil,
		"name", "at least one field is required")
	if req.Name != nil {
		*req.Name = strings.TrimSpace(*req.Name)
		v.Length("name", *req.Name, 1, 200)
	}
	if req.Description != nil {
		v.Length("description", *req.Description, 0, 20000)
	}
	if req.SyncIntervalSeconds != nil {
		v.Check(*req.SyncIntervalSeconds >= MinSyncInterval && *req.SyncIntervalSeconds <= MaxSyncInterval,
			"sync_interval_seconds", "must be between 15 and 86400")
	}
	if v.Failed(w, r) {
		return
	}
	ctx := r.Context()
	err := h.d.InTx(ctx, func(q *store.Queries) error {
		c, err := q.CompetitionGetForUpdate(ctx, comp.ID)
		if err != nil {
			return err
		}
		now := h.d.Now()
		params := store.CompetitionUpdateParams{
			ID: c.ID, Name: c.Name, Description: c.Description, StartsAt: c.StartsAt, EndsAt: c.EndsAt,
			SyncEnabled: c.SyncEnabled, SyncIntervalSeconds: c.SyncIntervalSeconds, NextSyncAt: c.NextSyncAt,
			ArchivedAt: c.ArchivedAt, UpdatedAt: now,
		}
		if req.Name != nil {
			params.Name = *req.Name
		}
		if req.Description != nil {
			params.Description = *req.Description
		}
		if req.StartsAt.Set {
			params.StartsAt = req.StartsAt.Ptr()
		}
		if req.EndsAt.Set {
			params.EndsAt = req.EndsAt.Ptr()
		}
		var sv httpapi.Validator
		checkSchedule(&sv, params.StartsAt, params.EndsAt)
		if sv.HasErrors() {
			return validationError{sv.Errors()}
		}
		syncable := c.ProviderKind != string(domain.ProviderManual)
		if req.SyncEnabled != nil && syncable {
			params.SyncEnabled = *req.SyncEnabled
		}
		if req.SyncIntervalSeconds != nil {
			params.SyncIntervalSeconds = *req.SyncIntervalSeconds
		}
		if req.Archived != nil {
			switch {
			case *req.Archived && c.ArchivedAt == nil:
				params.ArchivedAt = &now
			case !*req.Archived:
				params.ArchivedAt = nil
			}
		}
		// Schedule: nothing for manual, archived or disabled competitions;
		// otherwise keep the pending time, pulled in to at most one interval.
		switch {
		case !syncable || !params.SyncEnabled || params.ArchivedAt != nil:
			params.NextSyncAt = nil
		case params.NextSyncAt == nil:
			params.NextSyncAt = &now
		default:
			latest := now.Add(time.Duration(params.SyncIntervalSeconds) * time.Second)
			if params.NextSyncAt.After(latest) {
				params.NextSyncAt = &latest
			}
		}
		return q.CompetitionUpdate(ctx, params)
	})
	var ve validationError
	if errors.As(err, &ve) {
		httpapi.ValidationFailed(w, r, ve.errs)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if req.Archived != nil && *req.Archived {
		integration.Forget(comp.ID) // closes the server tunnel
	}
	h.writeCompetition(w, r, http.StatusOK, comp.ID)
}

type validationError struct{ errs []httpapi.FieldError }

func (validationError) Error() string { return "validation failed" }

func (h *handler) archive(w http.ResponseWriter, r *http.Request) {
	comp, ok := h.d.Authz.Competition(w, r)
	if !ok {
		return
	}
	if !h.d.Authz.TeamRole(w, r, comp.TeamID, domain.RoleAdmin) {
		return
	}
	ctx := r.Context()
	err := h.d.InTx(ctx, func(q *store.Queries) error {
		c, err := q.CompetitionGetForUpdate(ctx, comp.ID)
		if err != nil {
			return err
		}
		if c.ArchivedAt != nil {
			return nil
		}
		now := h.d.Now()
		return q.CompetitionUpdate(ctx, store.CompetitionUpdateParams{
			ID: c.ID, Name: c.Name, Description: c.Description, StartsAt: c.StartsAt, EndsAt: c.EndsAt,
			SyncEnabled: c.SyncEnabled, SyncIntervalSeconds: c.SyncIntervalSeconds, NextSyncAt: nil,
			ArchivedAt: &now, UpdatedAt: now,
		})
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	integration.Forget(comp.ID) // closes the server tunnel
	httpapi.NoContent(w)
}
