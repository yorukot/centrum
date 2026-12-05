// Package provider defines the normalised competition-provider interface, the
// compile-time adapter registry and the typed provider errors. Adapters (ctfd,
// manual, future ones) live in sub-packages and call Register from init().
// Provider-specific data that does not fit the normalised types goes into the
// Metadata maps (stored as JSONB).
//
// Nothing outside the competition packages depends on provider-specific
// types: the sync engine (competition/sync) only sees the types below, and
// Fetch implements the common "list, then fetch details with bounded
// concurrency, then solves" flow on top of any adapter.
package provider

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/yorukot/centrum/backend/internal/domain"
)

// CompetitionProvider is implemented by every adapter. Implementations must be
// safe for concurrent use (Fetch calls GetChallenge from several goroutines).
type CompetitionProvider interface {
	// GetCompetition returns competition-level information and the team's
	// standing. It doubles as the connectivity/credential check used when an
	// integration is created or changed.
	GetCompetition(ctx context.Context) (CompetitionInfo, error)
	// ListChallenges returns every challenge the account can see, including
	// locked placeholders (Locked = true) so callers can count them.
	ListChallenges(ctx context.Context) ([]ChallengeInfo, error)
	// GetChallenge returns the full details of one challenge.
	GetChallenge(ctx context.Context, externalID string) (ChallengeDetails, error)
	// ListSolvedChallenges returns the team's official solves. Adapters that
	// cannot know them (e.g. anonymous access) return an *Error of kind
	// ErrUnsupported, and official solve status stays "unknown".
	ListSolvedChallenges(ctx context.Context) ([]SolveInfo, error)
	// OpenFile streams a provider attachment (GET /attachments/{id}/download).
	// The caller closes the reader.
	OpenFile(ctx context.Context, ref FileRef) (io.ReadCloser, FileMeta, error)
}

// Config is what an adapter needs to talk to its provider. Credentials are
// the decrypted competition_integrations.encrypted_credentials.
type Config struct {
	BaseURL     string
	AuthMode    domain.IntegrationAuthMode
	Credentials Credentials
	// VerifyTLS is false only when the integration explicitly disables TLS
	// verification (self-signed practice instances).
	VerifyTLS bool
	// UserMode is the CTFd account mode: "auto" (detect), "teams" or "users".
	UserMode string
	// Network restricts the addresses the adapter may connect to (SSRF
	// guard); the zero value allows public addresses only.
	Network Network
	// Dial, when set, opens every connection instead of a guarded direct
	// dial: the competition's server tunnel, which applies Network itself to
	// what it dials outside the tunnel
	// (docs/src/content/docs/server/tunnels.md).
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// HTTPClient overrides the adapter's client (tests). Adapters that need a
	// cookie jar or a redirect policy copy its Transport, which then replaces
	// the Network check.
	HTTPClient *http.Client
	// RequestTimeout bounds one API request (default 30s). File downloads are
	// bounded by the caller's context only.
	RequestTimeout time.Duration
	// RequestsPerSecond is the client-side rate limit (default 10).
	RequestsPerSecond float64
	// UserAgent is sent with every request.
	UserAgent string
	Logger    *slog.Logger
}

// Credentials is the plaintext of competition_integrations.encrypted_credentials
// (JSON, sealed with secret.Box using the competition ID as associated data).
type Credentials struct {
	Token         string `json:"token,omitempty"`
	SessionCookie string `json:"session_cookie,omitempty"`
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
}

// Empty reports whether no credential is set.
func (c Credentials) Empty() bool {
	return c.Token == "" && c.SessionCookie == "" && c.Username == "" && c.Password == ""
}

// CompetitionInfo is competition-level data and the team's standing.
type CompetitionInfo struct {
	// Name is the competition name when the provider exposes it ("" otherwise).
	Name string
	// AccountMode is how the provider scores this account: "teams", "users" or "" (unknown).
	AccountMode string
	// AccountID and AccountName identify the scored account (team or user).
	AccountID   string
	AccountName string
	// UserName is the authenticated participant ("" when anonymous).
	UserName string
	// Score and Rank are the account's standing (nil when unknown/hidden).
	Score *int32
	Rank  *int32
	// Metadata is merged into competitions.provider_metadata.
	Metadata map[string]any
}

// ChallengeInfo is a challenge list entry.
type ChallengeInfo struct {
	ExternalID string
	Name       string
	Category   string // adapters map an empty category to "uncategorized"
	Points     int32
	// Tags as listed (nil when the listing does not include them).
	Tags []string
	// Solved is the team's solve state when the listing reports it.
	Solved *bool
	// SolveCount is the number of solves when visible.
	SolveCount *int
	// Locked marks placeholders for challenges whose prerequisites are not
	// met (CTFd "hidden" type). They are skipped by synchronisation.
	Locked   bool
	Metadata map[string]any
}

// ChallengeDetails is a full challenge.
type ChallengeDetails struct {
	ChallengeInfo
	Description    string
	ConnectionInfo string
	Files          []FileRef
	// Partial is set by Fetch when the detail request failed and only the list
	// entry is known: description, connection info and files must be kept.
	Partial bool
}

// FileRef identifies a provider file. ExternalID must be stable across syncs
// and change when the file content is replaced (CTFd: the file path without
// its signed query string; the path contains a per-upload random directory).
type FileRef struct {
	ExternalID string
	Name       string
	// URL is the absolute download URL (may carry short-lived tokens).
	URL string
	// Size in bytes, -1 when unknown.
	Size int64
	// SHA256 hex digest when the provider reports it ("" otherwise).
	SHA256 string
}

// FileMeta describes a streamed file.
type FileMeta struct {
	Size        int64 // -1 when unknown
	ContentType string
}

// SolveInfo is one official solve.
type SolveInfo struct {
	ExternalID string
	SolvedAt   *time.Time
}

// Factory builds an adapter for one competition.
type Factory func(cfg Config) (CompetitionProvider, error)

var (
	mu        sync.RWMutex
	factories = map[domain.ProviderKind]Factory{}
)

// Register makes an adapter available; call it from the adapter's init().
func Register(kind domain.ProviderKind, f Factory) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := factories[kind]; dup {
		panic("provider: duplicate registration for " + string(kind))
	}
	factories[kind] = f
}

// New builds the adapter registered for kind.
func New(kind domain.ProviderKind, cfg Config) (CompetitionProvider, error) {
	mu.RLock()
	f, ok := factories[kind]
	mu.RUnlock()
	if !ok {
		return nil, Errorf(ErrUnsupported, "no adapter is registered for provider %q", kind)
	}
	return f(cfg)
}

// Kinds lists the registered adapter kinds.
func Kinds() []domain.ProviderKind {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]domain.ProviderKind, 0, len(factories))
	for k := range factories {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// DefaultCategory replaces empty categories.
const DefaultCategory = "uncategorized"

// Describe returns err as a sentence suitable for users (sync errors, 422/502
// problem details). Non-provider errors are summarised generically.
func Describe(err error) string {
	if err == nil {
		return ""
	}
	if pe := AsError(err); pe != nil {
		return pe.Error()
	}
	return fmt.Sprintf("Synchronisation failed: %v", err)
}
