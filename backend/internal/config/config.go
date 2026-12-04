// Package config loads server configuration from the environment.
//
// Every variable is documented on the docs site
// (docs/src/content/docs/server/configuration.md), and backend/.env.example
// lists them for development.
package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Version is the server version reported by GET /info. Override at build time:
// go build -ldflags "-X github.com/yorukot/centrum/backend/internal/config.Version=v1.2.3".
var Version = "dev"

// Environment names accepted by CENTRUM_ENV.
const (
	EnvDevelopment = "development"
	EnvProduction  = "production"
)

// Config is the fully parsed server configuration.
type Config struct {
	Env         string // CENTRUM_ENV: development (default) or production
	Addr        string // CENTRUM_ADDR
	DatabaseURL string // DATABASE_URL
	PublicURL   string // CENTRUM_PUBLIC_URL, without trailing slash

	// SecretKey is the 32-byte AES-256-GCM key (CENTRUM_SECRET_KEY).
	SecretKey []byte
	// SecretKeyEphemeral is true when no key was configured and a random one was
	// generated (development only): stored provider credentials will not survive a restart.
	SecretKeyEphemeral bool

	DataDir        string        // CENTRUM_DATA_DIR
	SyncInterval   time.Duration // CENTRUM_SYNC_INTERVAL (default provider polling interval)
	StaleAfter     time.Duration // CENTRUM_STALE_AFTER (freshness threshold)
	AllowSignup    bool          // CENTRUM_ALLOW_SIGNUP (default false: invite-only once the workspace exists)
	CookieSecure   bool          // CENTRUM_COOKIE_SECURE (default: true when CENTRUM_PUBLIC_URL is https)
	MaxUploadBytes int64         // CENTRUM_MAX_UPLOAD_BYTES
	SessionTTL     time.Duration // CENTRUM_SESSION_TTL

	// StallAfter (CENTRUM_STALL_AFTER, default 30m): a challenge without
	// meaningful activity for this long is no longer "active" (progress state).
	StallAfter time.Duration
	// UnansweredRequestAfter (CENTRUM_UNANSWERED_REQUEST_AFTER, default 10m):
	// age of the newest "request" message before it is an attention reason.
	UnansweredRequestAfter time.Duration

	LogLevel  slog.Level // CENTRUM_LOG_LEVEL: debug, info, warn, error
	LogFormat string     // CENTRUM_LOG_FORMAT: text or json

	// Gravatar (CENTRUM_GRAVATAR, default true) fills avatar_url on user
	// objects with a Gravatar URL; false serialises avatar_url as null.
	Gravatar bool
	// TrustedProxies (CENTRUM_TRUSTED_PROXIES) are the peers whose
	// X-Forwarded-For header is believed when recording client IP addresses.
	// Empty (the default) trusts nobody. See ParseTrustedProxies.
	TrustedProxies []netip.Prefix
	// WorkspaceName (CENTRUM_WORKSPACE_NAME, default "Centrum") names the
	// workspace (the installation's single team) created by the first
	// registration. Renaming it later is PATCH /teams/{teamId}.
	WorkspaceName string

	// ProviderAllowPrivate (CENTRUM_PROVIDER_ALLOW_PRIVATE, default false)
	// lets provider HTTP clients (CTFd) connect to loopback, private,
	// link-local and other reserved addresses. Off, only public addresses
	// and ProviderAllowedNetworks are reachable (SSRF guard).
	ProviderAllowPrivate bool
	// ProviderAllowedNetworks (CENTRUM_PROVIDER_ALLOWED_NETWORKS) are
	// networks reachable even though they are private or reserved, e.g. the
	// LAN of a self-hosted CTFd. Same syntax as CENTRUM_TRUSTED_PROXIES.
	ProviderAllowedNetworks []netip.Prefix

	// AuthRateLimitIP (CENTRUM_AUTH_RATE_LIMIT_IP, default 10) and
	// AuthRateLimitEmail (CENTRUM_AUTH_RATE_LIMIT_EMAIL, default 5) are the
	// login/registration attempts allowed per minute per client IP and per
	// email address (login); 0 disables that limit.
	AuthRateLimitIP    int
	AuthRateLimitEmail int

	// FlagRateLimit (CENTRUM_FLAG_RATE_LIMIT, default 10) is the number of
	// new flag proposals an agent may make per 10 minutes (a token bucket
	// refilled over 10 minutes; duplicates do not count); 0 disables it.
	FlagRateLimit int
}

// Defaults returns the configuration used when no variable is set (DatabaseURL empty).
func Defaults() Config {
	return Config{
		Env:            EnvDevelopment,
		Addr:           ":8080",
		PublicURL:      "http://localhost:5173",
		DataDir:        "./data",
		SyncInterval:   60 * time.Second,
		StaleAfter:     10 * time.Minute,
		AllowSignup:    false,
		CookieSecure:   false,
		MaxUploadBytes: 100 << 20,
		SessionTTL:     30 * 24 * time.Hour,
		LogLevel:       slog.LevelInfo,
		LogFormat:      "text",
		Gravatar:       true,
		WorkspaceName:  "Centrum",

		AuthRateLimitIP:    10,
		AuthRateLimitEmail: 5,
		FlagRateLimit:      10,

		StallAfter:             30 * time.Minute,
		UnansweredRequestAfter: 10 * time.Minute,
	}
}

// Load reads the configuration from the process environment.
func Load() (Config, error) {
	return FromLookup(os.LookupEnv)
}

// FromLookup reads the configuration using lookup (e.g. os.LookupEnv or a map in tests).
func FromLookup(lookup func(string) (string, bool)) (Config, error) {
	c := Defaults()
	var errs []error
	get := func(name string) (string, bool) {
		v, ok := lookup(name)
		v = strings.TrimSpace(v)
		return v, ok && v != ""
	}

	if v, ok := get("CENTRUM_ENV"); ok {
		if v != EnvDevelopment && v != EnvProduction {
			errs = append(errs, fmt.Errorf("CENTRUM_ENV: must be %q or %q", EnvDevelopment, EnvProduction))
		}
		c.Env = v
	}
	if v, ok := get("CENTRUM_ADDR"); ok {
		c.Addr = v
	}
	if v, ok := get("DATABASE_URL"); ok {
		c.DatabaseURL = v
	} else {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if v, ok := get("CENTRUM_PUBLIC_URL"); ok {
		c.PublicURL = v
	}
	c.PublicURL = strings.TrimRight(c.PublicURL, "/")
	if v, ok := get("CENTRUM_WORKSPACE_NAME"); ok {
		if utf8.RuneCountInString(v) > 100 {
			errs = append(errs, errors.New("CENTRUM_WORKSPACE_NAME: must be at most 100 characters"))
		} else {
			c.WorkspaceName = v
		}
	}
	if v, ok := get("CENTRUM_DATA_DIR"); ok {
		c.DataDir = v
	}
	durations := []struct {
		name string
		dst  *time.Duration
		min  time.Duration
	}{
		{"CENTRUM_SYNC_INTERVAL", &c.SyncInterval, 15 * time.Second},
		{"CENTRUM_STALE_AFTER", &c.StaleAfter, 10 * time.Second},
		{"CENTRUM_STALL_AFTER", &c.StallAfter, time.Minute},
		{"CENTRUM_UNANSWERED_REQUEST_AFTER", &c.UnansweredRequestAfter, time.Minute},
		{"CENTRUM_SESSION_TTL", &c.SessionTTL, time.Hour},
	}
	for _, d := range durations {
		if v, ok := get(d.name); ok {
			parsed, err := time.ParseDuration(v)
			switch {
			case err != nil:
				errs = append(errs, fmt.Errorf("%s: %w", d.name, err))
			case parsed < d.min:
				errs = append(errs, fmt.Errorf("%s: must be at least %s", d.name, d.min))
			default:
				*d.dst = parsed
			}
		}
	}
	bools := []struct {
		name string
		dst  *bool
	}{
		{"CENTRUM_ALLOW_SIGNUP", &c.AllowSignup},
		{"CENTRUM_COOKIE_SECURE", &c.CookieSecure},
		{"CENTRUM_GRAVATAR", &c.Gravatar},
	}
	for _, b := range bools {
		if v, ok := get(b.name); ok {
			parsed, err := strconv.ParseBool(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", b.name, err))
				continue
			}
			*b.dst = parsed
		}
	}
	// Unset CENTRUM_COOKIE_SECURE follows the public URL's scheme.
	if _, ok := get("CENTRUM_COOKIE_SECURE"); !ok {
		c.CookieSecure = strings.HasPrefix(strings.ToLower(c.PublicURL), "https://")
	}
	if v, ok := get("CENTRUM_PROVIDER_ALLOW_PRIVATE"); ok {
		parsed, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("CENTRUM_PROVIDER_ALLOW_PRIVATE: %w", err))
		}
		c.ProviderAllowPrivate = parsed
	}
	prefixLists := []struct {
		name string
		dst  *[]netip.Prefix
	}{
		{"CENTRUM_TRUSTED_PROXIES", &c.TrustedProxies},
		{"CENTRUM_PROVIDER_ALLOWED_NETWORKS", &c.ProviderAllowedNetworks},
	}
	for _, pl := range prefixLists {
		if v, ok := get(pl.name); ok {
			prefixes, err := ParseTrustedProxies(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", pl.name, err))
			}
			*pl.dst = prefixes
		}
	}
	ints := []struct {
		name string
		dst  *int
	}{
		{"CENTRUM_AUTH_RATE_LIMIT_IP", &c.AuthRateLimitIP},
		{"CENTRUM_AUTH_RATE_LIMIT_EMAIL", &c.AuthRateLimitEmail},
		{"CENTRUM_FLAG_RATE_LIMIT", &c.FlagRateLimit},
	}
	for _, in := range ints {
		if v, ok := get(in.name); ok {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 100000 {
				errs = append(errs, fmt.Errorf("%s: must be an integer between 0 and 100000", in.name))
				continue
			}
			*in.dst = n
		}
	}
	if v, ok := get("CENTRUM_MAX_UPLOAD_BYTES"); ok {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1024 {
			errs = append(errs, errors.New("CENTRUM_MAX_UPLOAD_BYTES: must be an integer >= 1024"))
		} else {
			c.MaxUploadBytes = n
		}
	}
	if v, ok := get("CENTRUM_LOG_LEVEL"); ok {
		if err := c.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Errorf("CENTRUM_LOG_LEVEL: %w", err))
		}
	}
	if v, ok := get("CENTRUM_LOG_FORMAT"); ok {
		if v != "text" && v != "json" {
			errs = append(errs, errors.New(`CENTRUM_LOG_FORMAT: must be "text" or "json"`))
		}
		c.LogFormat = v
	}
	if v, ok := get("CENTRUM_SECRET_KEY"); ok {
		key, err := ParseSecretKey(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("CENTRUM_SECRET_KEY: %w", err))
		}
		c.SecretKey = key
	} else if c.Env == EnvProduction {
		errs = append(errs, errors.New("CENTRUM_SECRET_KEY is required when CENTRUM_ENV=production"))
	} else {
		c.SecretKey = make([]byte, 32)
		if _, err := rand.Read(c.SecretKey); err != nil {
			errs = append(errs, fmt.Errorf("generate ephemeral secret key: %w", err))
		}
		c.SecretKeyEphemeral = true
	}
	return c, errors.Join(errs...)
}

// ParseSecretKey decodes a 32-byte key given as 64 hex characters or base64 (std or URL, padded or not).
func ParseSecretKey(s string) ([]byte, error) {
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil {
			return b, nil
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			if len(b) != 32 {
				return nil, fmt.Errorf("decoded key is %d bytes, want 32", len(b))
			}
			return b, nil
		}
	}
	return nil, errors.New("must be 32 bytes encoded as hex (64 chars) or base64")
}
