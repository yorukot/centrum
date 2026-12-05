package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Header names.
const (
	HeaderRequestID = "X-Request-Id"
	HeaderClient    = "X-Centrum-Client"
	// ClientWeb is the required X-Centrum-Client value for cookie-authenticated writes.
	ClientWeb = "web"
	// SessionCookieName is the human session cookie.
	SessionCookieName = "centrum_session"
)

// RequestIDFrom returns the request ID set by RequestID.
func RequestIDFrom(ctx context.Context) string {
	s, _ := ctx.Value(requestIDKey).(string)
	return s
}

// LoggerFrom returns the request-scoped logger (slog.Default outside requests).
func LoggerFrom(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}

// RequestID accepts a sane incoming X-Request-Id or generates one, echoes it
// in the response and stores it in the context.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(HeaderRequestID)
		if !validRequestID(id) {
			var b [12]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set(HeaderRequestID, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

func validRequestID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

// Logger stores a request-scoped logger (with request_id) in the context and
// logs one line per request with the route pattern, status and duration.
func Logger(base *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			reqLogger := base.With("request_id", RequestIDFrom(r.Context()))
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			info := &requestInfo{}
			ctx := context.WithValue(r.Context(), loggerKey, reqLogger)
			r = r.WithContext(context.WithValue(ctx, requestInfoKey, info))
			defer func() {
				route := r.URL.Path
				if rctx := chi.RouteContext(r.Context()); rctx != nil && rctx.RoutePattern() != "" {
					route = rctx.RoutePattern()
				}
				attrs := []slog.Attr{
					slog.String("method", r.Method),
					slog.String("route", route),
					slog.Int("status", ww.Status()),
					slog.Int("bytes", ww.BytesWritten()),
					slog.Duration("duration", time.Since(start)),
				}
				if p := info.principal; p != nil {
					if p.IsAgent() {
						attrs = append(attrs, slog.String("agent_id", p.AgentID.String()))
					} else {
						attrs = append(attrs, slog.String("user_id", p.UserID.String()))
					}
				}
				level := slog.LevelInfo
				switch {
				case ww.Status() == http.StatusNotImplemented:
					level = slog.LevelWarn
				case ww.Status() >= 500:
					level = slog.LevelError
				case route == "/api/v1/health":
					level = slog.LevelDebug
				}
				reqLogger.LogAttrs(r.Context(), level, "http request", attrs...)
			}()
			next.ServeHTTP(ww, r)
		})
	}
}

// Recoverer turns panics into a logged 500 problem.
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			LoggerFrom(r.Context()).Error("panic", slog.Any("panic", rec), slog.String("stack", string(debug.Stack())))
			if r.Header.Get("Connection") != "Upgrade" {
				WriteError(w, r, http.StatusInternalServerError, ProblemInternal, "")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ErrUnauthenticated is returned by an Authenticator for unknown, expired or
// revoked credentials (any other error is treated as a server error).
var ErrUnauthenticated = errors.New("unauthenticated")

// Authenticator resolves credentials to principals (implemented by auth.Service).
type Authenticator interface {
	AuthenticateSession(ctx context.Context, token string) (*Principal, error)
	AuthenticateAgentToken(ctx context.Context, token string) (*Principal, error)
}

// Authenticate resolves the principal. A present Authorization header must be
// a valid "Bearer <agent token>" (401 otherwise; never falls back to the
// cookie). Otherwise a valid session cookie authenticates a human (when the
// session slid, the cookie is re-issued with the new expiry and the same
// attributes); an invalid cookie is cleared and the request continues
// anonymously.
func Authenticate(a Authenticator, cookieSecure bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if h := r.Header.Get("Authorization"); h != "" {
				scheme, token, ok := strings.Cut(h, " ")
				token = strings.TrimSpace(token)
				if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
					WriteError(w, r, http.StatusUnauthorized, ProblemInvalidToken, "Use 'Authorization: Bearer <agent token>'.")
					return
				}
				p, err := a.AuthenticateAgentToken(ctx, token)
				if errors.Is(err, ErrUnauthenticated) {
					WriteError(w, r, http.StatusUnauthorized, ProblemInvalidToken, "The token is unknown, expired or revoked.")
					return
				}
				if err != nil {
					Internal(w, r, fmt.Errorf("authenticate agent token: %w", err))
					return
				}
				next.ServeHTTP(w, r.WithContext(WithPrincipal(ctx, p, AuthBearer)))
				return
			}
			if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
				p, err := a.AuthenticateSession(ctx, c.Value)
				switch {
				case err == nil:
					if !p.SessionExtendedTo.IsZero() {
						SetSessionCookie(w, c.Value, p.SessionExtendedTo, cookieSecure)
					}
					next.ServeHTTP(w, r.WithContext(WithPrincipal(ctx, p, AuthCookie)))
					return
				case errors.Is(err, ErrUnauthenticated):
					ClearSessionCookie(w, cookieSecure)
				default:
					Internal(w, r, fmt.Errorf("authenticate session: %w", err))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SetSessionCookie sets the HttpOnly, SameSite=Lax session cookie.
func SetSessionCookie(w http.ResponseWriter, token string, expires time.Time, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookie expires the session cookie.
func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// CSRF enforces the CSRF rule for state-changing requests that are not
// bearer-authenticated (cookie sessions and anonymous requests such as login):
// the X-Centrum-Client: web header is required, and a request with a body must
// be application/json or multipart/form-data. Must run after Authenticate.
func CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if AuthMethodFrom(r.Context()) == AuthBearer {
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get(HeaderClient) != ClientWeb {
			WriteError(w, r, http.StatusForbidden, ProblemCSRF, "State-changing requests from the web client must send 'X-Centrum-Client: web'.")
			return
		}
		if hasBody(r) {
			mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if mt != "application/json" && mt != "multipart/form-data" {
				WriteError(w, r, http.StatusForbidden, ProblemCSRF, "Request bodies must be application/json or multipart/form-data.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func hasBody(r *http.Request) bool {
	return r.ContentLength > 0 || (r.ContentLength < 0 && r.Body != nil && r.Body != http.NoBody) || len(r.TransferEncoding) > 0
}

// RequireAuth answers 401 for anonymous requests and 403 agent-forbidden
// for supervisor tokens (see forbidSupervisor).
func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := PrincipalFrom(r.Context())
		switch {
		case p == nil:
			Unauthenticated(w, r)
		case forbidSupervisor(w, r, p):
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// RequireAnyKind answers 401 for anonymous requests only: humans, workers
// and supervisors may call (GET /me).
func RequireAnyKind(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if PrincipalFrom(r.Context()) == nil {
			Unauthenticated(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// forbidSupervisor answers 403 agent-forbidden and returns true for a
// supervisor token: a supervisor only calls GET /me and /me/fleet/...
// (x-centrum-agent-kind), never the operations workers use to read and
// work on challenges (docs/src/content/docs/agents/supervisor.md,
// "Security").
func forbidSupervisor(w http.ResponseWriter, r *http.Request, p *Principal) bool {
	if !p.IsSupervisor() {
		return false
	}
	WriteError(w, r, http.StatusForbidden, ProblemAgentForbidden,
		"Supervisor tokens can only call GET /me and the /me/fleet endpoints.")
	return true
}

// RequireHuman answers 401 for anonymous requests and 403 agent-forbidden for agent tokens.
func RequireHuman(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := PrincipalFrom(r.Context())
		switch {
		case p == nil:
			Unauthenticated(w, r)
		case p.IsAgent():
			WriteError(w, r, http.StatusForbidden, ProblemAgentForbidden, "This endpoint can only be used from a human web session.")
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// RequireAgent answers 401 for anonymous requests, 403 agent-only for humans
// and 403 agent-forbidden for supervisor tokens.
func RequireAgent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := PrincipalFrom(r.Context())
		switch {
		case p == nil:
			Unauthenticated(w, r)
		case !p.IsAgent():
			WriteError(w, r, http.StatusForbidden, ProblemAgentOnly, "This endpoint is only available to agent tokens.")
		case forbidSupervisor(w, r, p):
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// RequireSupervisor answers 401 for anonymous requests, 403 agent-only for
// humans and 403 supervisor-only for workers' tokens.
func RequireSupervisor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := PrincipalFrom(r.Context())
		switch {
		case p == nil:
			Unauthenticated(w, r)
		case !p.IsAgent():
			WriteError(w, r, http.StatusForbidden, ProblemAgentOnly, "This endpoint is only available to supervisor tokens.")
		case !p.IsSupervisor():
			WriteError(w, r, http.StatusForbidden, ProblemSupervisorOnly, "This endpoint is only available to supervisors, not to workers.")
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// RouteNotFound and MethodNotAllowed are problem-JSON fallbacks for the router.
func RouteNotFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotFound, ProblemNotFound, "No such endpoint.")
}

func MethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusMethodNotAllowed, ProblemMethodNotAllowed, "")
}

// SecurityHeaders sets the headers every response carries, whatever proxy is
// in front: no MIME sniffing, no framing, a referrer only within the origin,
// and HSTS when the server is reached over HTTPS (hsts).
func SecurityHeaders(hsts bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			if hsts {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
			next.ServeHTTP(w, r)
		})
	}
}
