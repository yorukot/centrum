// Package integration manages provider connections (competition_integrations):
// base URL, auth mode, settings and AES-256-GCM encrypted, write-only
// credentials (d.Secrets, associated data = competition ID bytes). It also
// builds (and caches) the provider adapter of a competition for the sync
// engine and for provider file downloads, so credentials never leave the
// backend.
package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/secret"
	"github.com/yorukot/centrum/backend/internal/store"

	// Adapters register themselves with provider.Register in init().
	_ "github.com/yorukot/centrum/backend/internal/competition/provider/ctfd"
	_ "github.com/yorukot/centrum/backend/internal/competition/provider/manual"
)

// User modes accepted in IntegrationSettings.user_mode.
const (
	UserModeAuto  = "auto"
	UserModeTeams = "teams"
	UserModeUsers = "users"
)

// VerifyTimeout bounds the connectivity check on create/update.
const VerifyTimeout = 20 * time.Second

// Resolved is a validated integration ready to be verified and stored.
type Resolved struct {
	BaseURL     string
	AuthMode    domain.IntegrationAuthMode
	Credentials provider.Credentials
	Settings    api.IntegrationSettings // defaults filled in
}

// NormalizeSettings fills the documented defaults (verify_tls true, user_mode auto).
func NormalizeSettings(s *api.IntegrationSettings) api.IntegrationSettings {
	out := api.IntegrationSettings{UserMode: UserModeAuto}
	t := true
	out.VerifyTLS = &t
	if s != nil {
		if s.VerifyTLS != nil {
			v := *s.VerifyTLS
			out.VerifyTLS = &v
		}
		if s.UserMode != "" {
			out.UserMode = s.UserMode
		}
	}
	return out
}

// Validate checks an IntegrationInput. prefix is the JSON path of the input
// ("integration." on create, "" on PUT). stored are the currently stored
// credentials (nil when none): omitted credentials keep them, null clears them.
func Validate(v *httpapi.Validator, prefix string, in api.IntegrationInput, stored *provider.Credentials) Resolved {
	r := Resolved{AuthMode: in.AuthMode, Settings: NormalizeSettings(in.Settings)}
	raw := strings.TrimSpace(in.BaseURL)
	switch u, err := url.Parse(raw); {
	case raw == "":
		v.Add(prefix+"base_url", "is required")
	case utf8.RuneCountInString(raw) > 2048:
		v.Add(prefix+"base_url", "is too long")
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		v.Add(prefix+"base_url", "must be an absolute http or https URL")
	case u.User != nil:
		v.Add(prefix+"base_url", "must not contain credentials")
	default:
		u.RawQuery, u.Fragment, u.RawFragment = "", "", ""
		u.Path = strings.TrimRight(u.Path, "/")
		u.RawPath = ""
		r.BaseURL = u.String()
	}
	if !in.AuthMode.Valid() {
		v.Add(prefix+"auth_mode", "must be one of none, token, session, password")
	}
	switch r.Settings.UserMode {
	case UserModeAuto, UserModeTeams, UserModeUsers:
	default:
		v.Add(prefix+"settings.user_mode", "must be one of auto, teams, users")
	}

	var creds provider.Credentials
	switch {
	case in.Credentials.Set && !in.Credentials.Null:
		c := in.Credentials.Value
		creds = provider.Credentials{
			Token:         strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(c.Token), "Token ")),
			SessionCookie: strings.TrimSpace(c.SessionCookie),
			Username:      strings.TrimSpace(c.Username),
			Password:      c.Password,
		}
		v.Check(utf8.RuneCountInString(c.Token) <= 1024, prefix+"credentials.token", "is too long")
		v.Check(utf8.RuneCountInString(c.SessionCookie) <= 4096, prefix+"credentials.session_cookie", "is too long")
		v.Check(utf8.RuneCountInString(c.Username) <= 255, prefix+"credentials.username", "is too long")
		v.Check(utf8.RuneCountInString(c.Password) <= 1024, prefix+"credentials.password", "is too long")
	case !in.Credentials.Set && stored != nil:
		creds = *stored
	}
	// Keep only what the auth mode uses.
	switch in.AuthMode {
	case domain.AuthModeNone:
		if in.Credentials.Set && !in.Credentials.Null && !creds.Empty() {
			v.Add(prefix+"credentials", "must be omitted or null for auth_mode none")
		}
		creds = provider.Credentials{}
	case domain.AuthModeToken:
		creds = provider.Credentials{Token: creds.Token}
		v.Check(creds.Token != "", prefix+"credentials.token", "is required for auth_mode token")
	case domain.AuthModeSession:
		creds = provider.Credentials{SessionCookie: creds.SessionCookie}
		v.Check(creds.SessionCookie != "", prefix+"credentials.session_cookie", "is required for auth_mode session")
	case domain.AuthModePassword:
		creds = provider.Credentials{Username: creds.Username, Password: creds.Password}
		v.Check(creds.Username != "", prefix+"credentials.username", "is required for auth_mode password")
		v.Check(creds.Password != "", prefix+"credentials.password", "is required for auth_mode password")
	}
	r.Credentials = creds
	return r
}

// ProviderConfig builds the adapter configuration.
func ProviderConfig(r Resolved) provider.Config {
	return provider.Config{
		BaseURL:     r.BaseURL,
		AuthMode:    r.AuthMode,
		Credentials: r.Credentials,
		VerifyTLS:   r.Settings.VerifyTLS == nil || *r.Settings.VerifyTLS,
		UserMode:    r.Settings.UserMode,
		UserAgent:   "Centrum/" + config.Version + " (+competition sync)",
	}
}

// Network is the provider address policy configured by
// CENTRUM_PROVIDER_ALLOW_PRIVATE and CENTRUM_PROVIDER_ALLOWED_NETWORKS.
func Network(c config.Config) provider.Network {
	return provider.Network{AllowPrivate: c.ProviderAllowPrivate, Allowed: c.ProviderAllowedNetworks}
}

// Verify builds the adapter and fetches the competition information, which
// checks reachability and credentials. The configured network policy and
// logger apply.
func Verify(ctx context.Context, d *app.Deps, kind domain.ProviderKind, cfg provider.Config) (provider.CompetitionInfo, error) {
	cfg.Network = Network(d.Config)
	cfg.Logger = d.Logger
	p, err := provider.New(kind, cfg)
	if err != nil {
		return provider.CompetitionInfo{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, VerifyTimeout)
	defer cancel()
	info, err := p.GetCompetition(ctx)
	if err != nil && errors.Is(err, context.DeadlineExceeded) {
		return info, provider.Errorf(provider.ErrUnreachable, "no answer within %s", VerifyTimeout)
	}
	return info, err
}

// Seal encrypts credentials bound to the competition (nil when empty).
func Seal(box *secret.Box, competitionID uuid.UUID, c provider.Credentials) ([]byte, error) {
	if c.Empty() {
		return nil, nil
	}
	return box.SealJSON(c, competitionID[:])
}

// OpenCredentials decrypts stored credentials (zero value when none).
func OpenCredentials(box *secret.Box, competitionID uuid.UUID, sealed []byte) (provider.Credentials, error) {
	var c provider.Credentials
	if len(sealed) == 0 {
		return c, nil
	}
	if err := box.OpenJSON(sealed, competitionID[:], &c); err != nil {
		return c, err
	}
	return c, nil
}

// SettingsJSON marshals normalised settings for the settings column.
func SettingsJSON(s api.IntegrationSettings) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

// ParseSettings reads the settings column (defaults filled in).
func ParseSettings(raw json.RawMessage) api.IntegrationSettings {
	var s api.IntegrationSettings
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &s)
	}
	return NormalizeSettings(&s)
}

// ToAPI builds the wire Integration (never with credentials).
func ToAPI(baseURL, authMode string, hasCredentials bool, settings json.RawMessage, updatedAt time.Time) *api.Integration {
	return &api.Integration{
		BaseURL:        baseURL,
		AuthMode:       domain.IntegrationAuthMode(authMode),
		HasCredentials: hasCredentials,
		Settings:       ParseSettings(settings),
		UpdatedAt:      updatedAt,
	}
}

// RowToAPI is ToAPI for a stored row.
func RowToAPI(row store.CompetitionIntegration) *api.Integration {
	return ToAPI(row.BaseUrl, row.AuthMode, len(row.EncryptedCredentials) > 0, row.Settings, row.UpdatedAt)
}

// ErrNoIntegration is returned for competitions without a provider integration.
var ErrNoIntegration = errors.New("integration: competition has no provider integration")

// ErrCredentialsUnreadable means the stored credentials cannot be decrypted
// (CENTRUM_SECRET_KEY changed, e.g. the ephemeral development key).
var ErrCredentialsUnreadable = errors.New("the stored provider credentials cannot be decrypted (CENTRUM_SECRET_KEY changed); enter them again")

// Config loads the integration of a competition and returns the adapter
// configuration with decrypted credentials.
func Config(ctx context.Context, d *app.Deps, q *store.Queries, comp store.Competition) (store.CompetitionIntegration, provider.Config, error) {
	row, err := q.IntegrationGetByCompetition(ctx, comp.ID)
	if db.IsNoRows(err) {
		return row, provider.Config{}, ErrNoIntegration
	}
	if err != nil {
		return row, provider.Config{}, err
	}
	creds, err := OpenCredentials(d.Secrets, comp.ID, row.EncryptedCredentials)
	if err != nil {
		return row, provider.Config{}, &provider.Error{Kind: provider.ErrAuth, Message: ErrCredentialsUnreadable.Error(), Err: err}
	}
	cfg := ProviderConfig(Resolved{
		BaseURL: row.BaseUrl, AuthMode: domain.IntegrationAuthMode(row.AuthMode),
		Credentials: creds, Settings: ParseSettings(row.Settings),
	})
	cfg.Logger = d.Logger
	cfg.Network = Network(d.Config)
	return row, cfg, nil
}

// SameOrigin reports whether two base URLs share scheme, host and port
// (default ports filled in). Stored credentials are only reused on the same
// origin.
func SameOrigin(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	if errA != nil || errB != nil {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if strings.EqualFold(u.Scheme, "https") {
			return "443"
		}
		return "80"
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Hostname(), ub.Hostname()) && port(ua) == port(ub)
}

// --- adapter cache ------------------------------------------------------------------

// Adapters are cached per competition and integration version so a
// password-mode session (or detected account mode) is reused across runs and
// downloads. Changing the integration bumps updated_at and thus the key.
type cacheKey struct {
	competitionID uuid.UUID
	updatedAt     time.Time
}

var (
	cacheMu sync.Mutex
	cache   = map[cacheKey]provider.CompetitionProvider{}
)

const maxCached = 256

// Open returns the (cached) provider adapter of a provider-backed competition.
func Open(ctx context.Context, d *app.Deps, comp store.Competition) (provider.CompetitionProvider, error) {
	kind := domain.ProviderKind(comp.ProviderKind)
	if kind == domain.ProviderManual {
		return nil, ErrNoIntegration
	}
	row, cfg, err := Config(ctx, d, d.Queries, comp)
	if err != nil {
		return nil, err
	}
	key := cacheKey{competitionID: comp.ID, updatedAt: row.UpdatedAt}
	cacheMu.Lock()
	if p, ok := cache[key]; ok {
		cacheMu.Unlock()
		return p, nil
	}
	cacheMu.Unlock()
	p, err := provider.New(kind, cfg)
	if err != nil {
		return nil, err
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	for k := range cache {
		if k.competitionID == comp.ID || len(cache) >= maxCached {
			delete(cache, k)
		}
	}
	cache[key] = p
	return p, nil
}

// Forget drops the cached adapter of a competition.
func Forget(competitionID uuid.UUID) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	for k := range cache {
		if k.competitionID == competitionID {
			delete(cache, k)
		}
	}
}

// ProblemDetail formats a provider failure for a 422/502 problem detail.
func ProblemDetail(err error) string {
	if errors.Is(err, ErrNoIntegration) {
		return "The competition has no provider integration."
	}
	msg := provider.Describe(err)
	if msg == "" {
		return "The provider could not be reached."
	}
	return strings.ToUpper(msg[:1]) + msg[1:] + "."
}

// String helps logs.
func (r Resolved) String() string {
	return fmt.Sprintf("%s (%s)", r.BaseURL, r.AuthMode)
}
