// Package tunnel reaches a competition's network through a VPN, an SSH jump
// host or a proxy: one driver per kind (domain.TunnelKind), each with a
// Validate, which checks a config and reads its non-secret facts, and an
// Open, which connects in userspace inside this process, without root and
// without touching the host's routes
// (docs/src/content/docs/server/tunnels.md).
//
// The guard rule: every address the server dials outside a tunnel, the
// tunnel's own endpoint included, goes through provider.Network, the SSRF
// guard. Addresses inside a tunnel skip it: they are the organizer's
// network, and a userspace stack can't reach Centrum's own.
package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/secret"
)

// Tunnel is an open tunnel. DialContext is safe for concurrent use; the
// connections it returns outlive ctx.
type Tunnel interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
	Close() error
}

// Config is the plaintext of tunnels.encrypted_config (JSON, sealed with the
// tunnel's ID as associated data). Each kind uses its own fields
// (Driver.Fields).
type Config struct {
	Conf       string `json:"conf,omitempty"`
	Username   string `json:"username,omitempty"`
	Password   string `json:"password,omitempty"`
	URL        string `json:"url,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`
	HostKey    string `json:"host_key,omitempty"`
}

// Driver is one kind of tunnel.
type Driver struct {
	// Fields are the Config fields the kind takes, by JSON name.
	Fields []string
	// Validate checks cfg, adding field errors under prefix, and returns
	// its non-secret facts.
	Validate func(v *httpapi.Validator, prefix string, cfg Config) api.TunnelSummary
	// Open connects. guard applies to every address dialled outside the
	// tunnel.
	Open func(ctx context.Context, cfg Config, guard provider.Network) (Tunnel, error)
}

var drivers = map[domain.TunnelKind]Driver{
	domain.TunnelWireGuard: {Fields: []string{"conf"}, Validate: validateWireGuard, Open: openWireGuard},
	domain.TunnelOpenVPN:   {Fields: []string{"conf", "username", "password"}, Validate: validateOpenVPN, Open: openOpenVPN},
	domain.TunnelSSH:       {Fields: []string{"url", "private_key", "password", "host_key"}, Validate: validateSSH, Open: openSSH},
	domain.TunnelSOCKS5:    {Fields: []string{"url"}, Validate: validateSOCKS5, Open: openSOCKS5},
	domain.TunnelHTTP:      {Fields: []string{"url"}, Validate: validateHTTP, Open: openHTTP},
}

// Kinds lists every kind, for error messages.
const Kinds = "wireguard, openvpn, ssh, socks5, http"

// Valid reports whether kind has a driver.
func Valid(kind domain.TunnelKind) bool {
	_, ok := drivers[kind]
	return ok
}

// Down reports whether t stopped by itself, as an OpenVPN session does when
// the server halts it or assigns other addresses: a new one must be opened.
func Down(t Tunnel) bool {
	p, ok := t.(*packetTunnel)
	if !ok {
		return false
	}
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// Check merges in over stored (an omitted field keeps its stored value, null
// clears it), then validates the result for kind, a valid kind. Field errors
// go to v under prefix ("config." or "tunnel.config.").
func Check(v *httpapi.Validator, prefix string, kind domain.TunnelKind, stored Config, in api.TunnelConfigInput) (Config, api.TunnelSummary) {
	d := drivers[kind]
	cfg := stored
	errs := len(v.Errors())
	for _, f := range []struct {
		name string
		in   api.Optional[string]
		dst  *string
		max  int
	}{
		{"conf", in.Conf, &cfg.Conf, 65536},
		{"username", in.Username, &cfg.Username, 255},
		{"password", in.Password, &cfg.Password, 1024},
		{"url", in.URL, &cfg.URL, 2048},
		{"private_key", in.PrivateKey, &cfg.PrivateKey, 16384},
		{"host_key", in.HostKey, &cfg.HostKey, 8192},
	} {
		if !f.in.Set {
			continue
		}
		if !f.in.Null && f.in.Value != "" && !slices.Contains(d.Fields, f.name) {
			v.Add(prefix+f.name, "is not used by kind "+string(kind))
			continue
		}
		v.Check(utf8.RuneCountInString(f.in.Value) <= f.max, prefix+f.name, "is too long")
		*f.dst = f.in.Value
	}
	if len(v.Errors()) > errs {
		return cfg, emptySummary()
	}
	return cfg, d.Validate(v, prefix, cfg)
}

// ParseSummary reads tunnels.summary, which Check or Summarize wrote.
func ParseSummary(raw json.RawMessage) api.TunnelSummary {
	var s api.TunnelSummary
	if err := json.Unmarshal(raw, &s); err != nil {
		panic(fmt.Sprintf("tunnel: stored summary: %v", err))
	}
	return s
}

// Summarize returns the non-secret facts of a valid config.
func Summarize(kind domain.TunnelKind, cfg Config) api.TunnelSummary {
	return drivers[kind].Validate(&httpapi.Validator{}, "", cfg)
}

// OpenTimeout bounds connecting a tunnel (the WireGuard handshake, the SSH
// login, the OpenVPN handshake up to the pushed addresses).
const OpenTimeout = 15 * time.Second

// Open connects through a tunnel of a valid kind.
func Open(ctx context.Context, kind domain.TunnelKind, cfg Config, guard provider.Network) (Tunnel, error) {
	ctx, cancel := context.WithTimeout(ctx, OpenTimeout)
	defer cancel()
	t, err := drivers[kind].Open(ctx, cfg, guard)
	if err != nil && provider.AsError(err) == nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, unreachable(err, "no connection within %s", OpenTimeout)
		}
		return nil, unreachable(err, "cannot connect")
	}
	return t, err
}

// unreachable is a tunnel failure as the provider error that the sync's
// last error and the 422 provider-error detail show. The message is ours;
// err, which may carry the far end's text, goes to the logs only (Detail).
func unreachable(err error, format string, args ...any) *provider.Error {
	pe := &provider.Error{Kind: provider.ErrUnreachable, Message: "tunnel: " + fmt.Sprintf(format, args...), Err: err}
	if err != nil {
		pe.Detail = err.Error()
	}
	return pe
}

// Seal encrypts a config bound to its tunnel.
func Seal(box *secret.Box, id uuid.UUID, cfg Config) ([]byte, error) {
	return box.SealJSON(cfg, id[:])
}

// OpenConfig decrypts a stored config.
func OpenConfig(box *secret.Box, id uuid.UUID, sealed []byte) (Config, error) {
	var cfg Config
	err := box.OpenJSON(sealed, id[:], &cfg)
	return cfg, err
}

// ErrConfigUnreadable means a stored config can't be decrypted
// (CENTRUM_SECRET_KEY changed, e.g. the ephemeral development key).
var ErrConfigUnreadable = errors.New("the stored tunnel config cannot be decrypted (CENTRUM_SECRET_KEY changed); enter it again")

// ToAPI is a config with its secrets for its admins and its supervisor:
// the fields of the kind, null when empty or not the kind's.
func ToAPI(kind domain.TunnelKind, cfg Config) api.TunnelConfig {
	d := drivers[kind]
	field := func(name, value string) *string {
		if value == "" || !slices.Contains(d.Fields, name) {
			return nil
		}
		return &value
	}
	return api.TunnelConfig{
		Conf: field("conf", cfg.Conf), Username: field("username", cfg.Username), Password: field("password", cfg.Password),
		URL: field("url", cfg.URL), PrivateKey: field("private_key", cfg.PrivateKey), HostKey: field("host_key", cfg.HostKey),
	}
}

func emptySummary() api.TunnelSummary {
	return api.TunnelSummary{Addresses: []string{}, Routes: []string{}, DNS: []string{}, Ignored: []string{}}
}

// hostPort checks a host:port (a port of 1-65535 and a host without spaces).
func hostPort(s string) (host, port string, ok bool) {
	host, port, err := net.SplitHostPort(s)
	if err != nil || host == "" || strings.ContainsAny(host, " \t/") {
		return "", "", false
	}
	n := 0
	for _, c := range port {
		if c < '0' || c > '9' {
			return "", "", false
		}
		n = n*10 + int(c-'0')
		if n > 65535 {
			return "", "", false
		}
	}
	return host, port, port != "" && n > 0
}
