package ctfd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/domain"
)

const (
	maxJSONBytes       = 32 << 20 // API responses
	maxHTMLBytes       = 2 << 20  // login page
	defaultTimeout     = 30 * time.Second
	maxInlineRetryWait = 10 * time.Second // 429 Retry-After honoured inline up to this
	maxAttempts        = 3
)

// newHTTPClients builds the API client (redirects to /login and /setup are not
// followed so they can be reported) and a client that never follows redirects
// (form login). Both share the transport and the cookie jar.
//
// Credentials stay on the provider's origin (base): the jar only returns
// cookies for it, and a redirect elsewhere (S3-backed file storage) drops the
// Authorization header. Every connection, redirects included, goes through
// cfg.Network's address check.
func newHTTPClients(cfg provider.Config, base *url.URL) (api, noRedirect *http.Client, jar http.CookieJar, err error) {
	inner, err := cookiejar.New(nil)
	if err != nil {
		return nil, nil, nil, err
	}
	jar = originJar{CookieJar: inner, base: base}
	var transport http.RoundTripper
	if cfg.HTTPClient != nil && cfg.HTTPClient.Transport != nil {
		transport = cfg.HTTPClient.Transport
	} else {
		transport = cfg.Network.Transport(cfg.VerifyTLS, timeoutOf(cfg), cfg.Dial)
	}
	api = &http.Client{
		Transport: transport,
		Jar:       jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if !sameOrigin(req.URL, base) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
				return nil
			}
			if isLoginPath(req.URL.Path) || isSetupPath(req.URL.Path) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	noRedirect = &http.Client{
		Transport:     transport,
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return api, noRedirect, jar, nil
}

// originJar is a cookie jar that only sends cookies to the provider's origin.
type originJar struct {
	http.CookieJar
	base *url.URL
}

func (j originJar) Cookies(u *url.URL) []*http.Cookie {
	if !sameOrigin(u, j.base) {
		return nil
	}
	return j.CookieJar.Cookies(u)
}

// sameOrigin compares scheme, host name and port (default ports filled in).
func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Hostname(), b.Hostname()) && portOf(a) == portOf(b)
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// logDetail records provider-supplied text that is kept out of user-visible
// error messages.
func (a *Adapter) logDetail(msg string, args ...any) {
	l := a.cfg.Logger
	if l == nil {
		l = slog.Default()
	}
	l.Warn(msg, append([]any{slog.String("provider", a.base.Redacted())}, args...)...)
}

func timeoutOf(cfg provider.Config) time.Duration {
	if cfg.RequestTimeout > 0 {
		return cfg.RequestTimeout
	}
	return defaultTimeout
}

func isLoginPath(p string) bool { return strings.HasSuffix(strings.TrimRight(p, "/"), "/login") }
func isSetupPath(p string) bool { return strings.HasSuffix(strings.TrimRight(p, "/"), "/setup") }

// envelope is CTFd's API response wrapper.
type envelope struct {
	Success *bool           `json:"success"`
	Data    json.RawMessage `json:"data"`
	Errors  json.RawMessage `json:"errors"`
	Message string          `json:"message"`
}

// url resolves an API path ("/api/v1/...") against the base URL, keeping any
// base path prefix (CTFd served under /ctf/).
func (a *Adapter) url(path string) string {
	u := *a.base
	u.Path = strings.TrimRight(a.base.Path, "/") + path
	u.RawQuery = ""
	return u.String()
}

// sameHost reports whether u points at the provider itself (its origin;
// credentials are only ever sent there).
func (a *Adapter) sameHost(u *url.URL) bool { return sameOrigin(u, a.base) }

func (a *Adapter) decorate(req *http.Request, jsonAPI bool) {
	req.Header.Set("User-Agent", a.userAgent)
	if !a.sameHost(req.URL) {
		return
	}
	if jsonAPI {
		req.Header.Set("Accept", "application/json")
	}
	// CTFd only honours "Authorization: Token" (and answers 403 instead of
	// redirecting to /login) when the request claims a JSON body.
	req.Header.Set("Content-Type", "application/json")
	if a.cfg.AuthMode == domain.AuthModeToken && a.cfg.Credentials.Token != "" {
		req.Header.Set("Authorization", "Token "+a.cfg.Credentials.Token)
	}
}

// getJSON GETs an API path and decodes the envelope's data into dst.
func (a *Adapter) getJSON(ctx context.Context, path string, dst any) error {
	if err := a.ensureLogin(ctx); err != nil {
		return err
	}
	relogged := false
	for attempt := 1; ; attempt++ {
		env, err := a.doJSON(ctx, path)
		if err == nil {
			if dst != nil && len(env.Data) > 0 && !bytes.Equal(env.Data, []byte("null")) {
				if err := json.Unmarshal(env.Data, dst); err != nil {
					return &provider.Error{Kind: provider.ErrBadResponse, Message: fmt.Sprintf("cannot decode %s: %v", path, err), Err: err}
				}
			}
			return nil
		}
		pe := provider.AsError(err)
		// Password mode: an expired session gets one fresh login.
		if pe != nil && pe.Kind == provider.ErrAuth && a.cfg.AuthMode == domain.AuthModePassword && !relogged {
			relogged = true
			a.resetLogin()
			if lerr := a.ensureLogin(ctx); lerr != nil {
				return lerr
			}
			continue
		}
		if attempt >= maxAttempts || pe == nil {
			return err
		}
		wait, retry := retryDelay(pe, attempt)
		if !retry {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// retryDelay decides whether a failed request is retried inline.
func retryDelay(pe *provider.Error, attempt int) (time.Duration, bool) {
	switch pe.Kind {
	case provider.ErrRateLimited:
		if pe.RetryAfter > maxInlineRetryWait {
			return 0, false
		}
		if pe.RetryAfter > 0 {
			return pe.RetryAfter, true
		}
		return time.Duration(attempt) * time.Second, true
	case provider.ErrUnreachable:
		if errors.Is(pe, provider.ErrBlockedAddress) {
			return 0, false
		}
		return time.Duration(attempt) * 500 * time.Millisecond, true
	}
	return 0, false
}

func (a *Adapter) doJSON(ctx context.Context, path string) (envelope, error) {
	if err := a.limiter.Wait(ctx); err != nil {
		return envelope{}, err
	}
	rctx, cancel := context.WithTimeout(ctx, timeoutOf(a.cfg))
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, a.url(path), nil)
	if err != nil {
		return envelope{}, &provider.Error{Kind: provider.ErrBadResponse, Message: "invalid URL", Err: err}
	}
	a.decorate(req, true)
	resp, err := a.api.Do(req)
	if err != nil {
		return envelope{}, transportError(ctx, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBytes+1))
	if err != nil {
		return envelope{}, transportError(ctx, err)
	}
	if len(body) > maxJSONBytes {
		return envelope{}, provider.Errorf(provider.ErrBadResponse, "response of %s is larger than %d bytes", path, maxJSONBytes)
	}
	if perr := a.statusError(resp, body); perr != nil {
		return envelope{}, perr
	}
	if !isJSON(resp.Header.Get("Content-Type")) {
		return envelope{}, &provider.Error{Kind: provider.ErrBadResponse, Status: resp.StatusCode,
			Message: fmt.Sprintf("expected JSON from %s but got %s; is the base URL a CTFd instance?", path, contentTypeLabel(resp))}
	}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return envelope{}, &provider.Error{Kind: provider.ErrBadResponse, Status: resp.StatusCode, Message: fmt.Sprintf("invalid JSON from %s", path), Err: err}
	}
	if env.Success != nil && !*env.Success {
		detail := errorText(env, body)
		a.logDetail("ctfd: request not successful", slog.String("path", path), slog.String("detail", detail))
		return envelope{}, &provider.Error{Kind: provider.ErrBadResponse, Status: resp.StatusCode, Message: "the request was not successful", Detail: detail}
	}
	return env, nil
}

// statusError maps non-2xx responses (and redirects that were not followed) to
// typed errors.
func (a *Adapter) statusError(resp *http.Response, body []byte) *provider.Error {
	code := resp.StatusCode
	if code >= 200 && code < 300 {
		return nil
	}
	// The provider's own message goes to the logs only (Detail), never into
	// Message, which members see.
	detail := ""
	if isJSON(resp.Header.Get("Content-Type")) {
		var env envelope
		if json.Unmarshal(body, &env) == nil {
			detail = errorText(env, nil)
		}
	}
	if detail != "" {
		a.logDetail("ctfd: error response", slog.Int("status", code), slog.String("path", resp.Request.URL.Path), slog.String("detail", detail))
	}
	perr := a.statusErrorKind(resp, code, detail)
	perr.Detail = detail
	return perr
}

func (a *Adapter) statusErrorKind(resp *http.Response, code int, detail string) *provider.Error {
	switch {
	case code >= 300 && code < 400:
		loc := resp.Header.Get("Location")
		lu, _ := resp.Request.URL.Parse(loc)
		switch {
		case lu != nil && isLoginPath(lu.Path):
			return &provider.Error{Kind: provider.ErrAuth, Status: code, Message: "the provider redirected to its login page; the credentials are missing, invalid or expired"}
		case lu != nil && isSetupPath(lu.Path):
			return &provider.Error{Kind: provider.ErrBadResponse, Status: code, Message: "the CTFd instance has not been set up yet"}
		}
		a.logDetail("ctfd: unexpected redirect", slog.Int("status", code), slog.String("location", loc))
		return &provider.Error{Kind: provider.ErrBadResponse, Status: code, Message: "unexpected redirect"}
	case code == http.StatusUnauthorized:
		return &provider.Error{Kind: provider.ErrAuth, Status: code, Message: "the credentials were rejected"}
	case code == http.StatusForbidden:
		msg := a.forbiddenHint()
		if a.cfg.AuthMode == domain.AuthModeNone && detail != "" && !strings.HasPrefix(detail, "You don't have the permission") {
			// CTFd's own message ("has not started yet", ...): the instance
			// answers, it is just not running.
			msg = "access denied (the CTF may not be running yet)"
		}
		return &provider.Error{Kind: provider.ErrForbidden, Status: code, Message: msg}
	case code == http.StatusNotFound:
		msg := "the requested resource does not exist"
		if a.sameHost(resp.Request.URL) {
			msg += " (" + resp.Request.URL.Path + ")"
		}
		return &provider.Error{Kind: provider.ErrNotFound, Status: code, Message: msg}
	case code == http.StatusTooManyRequests:
		return &provider.Error{Kind: provider.ErrRateLimited, Status: code, RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())}
	case code >= 500:
		return &provider.Error{Kind: provider.ErrUnreachable, Status: code, Message: "server error"}
	}
	return &provider.Error{Kind: provider.ErrBadResponse, Status: code, Message: strings.ToLower(http.StatusText(code))}
}

func (a *Adapter) forbiddenHint() string {
	switch {
	case a.cfg.AuthMode == domain.AuthModeNone:
		return "this CTFd requires an account; configure a token, session cookie or username and password"
	case a.noTeam.Load():
		return "the CTFd account has not joined a team (the CTF runs in teams mode)"
	}
	return "access denied (the CTF may not be running, or the account lacks permission)"
}

func errorText(env envelope, body []byte) string {
	if env.Message != "" {
		return env.Message
	}
	if len(env.Errors) > 0 && !bytes.Equal(env.Errors, []byte("null")) {
		// CTFd errors: {"field": ["message", ...]} or ["message"].
		var byField map[string][]string
		if json.Unmarshal(env.Errors, &byField) == nil {
			var parts []string
			for k, v := range byField {
				for _, m := range v {
					if k != "" {
						m = k + ": " + m
					}
					parts = append(parts, m)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "; ")
			}
		}
		var list []string
		if json.Unmarshal(env.Errors, &list) == nil && len(list) > 0 {
			return strings.Join(list, "; ")
		}
		return string(env.Errors)
	}
	if body != nil {
		s := strings.TrimSpace(string(body))
		if len(s) > 200 {
			s = s[:200] + "…"
		}
		return s
	}
	return ""
}

func isJSON(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	return err == nil && (mt == "application/json" || strings.HasSuffix(mt, "+json"))
}

func contentTypeLabel(resp *http.Response) string {
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		return "a response without Content-Type"
	}
	if mt, _, err := mime.ParseMediaType(ct); err == nil && len(mt) <= 100 {
		return mt
	}
	return "an unrecognised Content-Type"
}

// transportError classifies network failures.
func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, provider.ErrBlockedAddress) {
		return &provider.Error{Kind: provider.ErrUnreachable, Message: provider.ErrBlockedAddress.Error(), Err: err}
	}
	var ne net.Error
	msg := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) {
		msg = ue.Err.Error()
	}
	if errors.As(err, &ne) && ne.Timeout() {
		msg = "request timed out"
	}
	return &provider.Error{Kind: provider.ErrUnreachable, Message: msg, Err: err}
}

// parseRetryAfter parses delay-seconds or an HTTP date (0 when absent/invalid).
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n < 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}

// --- password mode ------------------------------------------------------------

var (
	nonceInputRe = regexp.MustCompile(`<input[^>]*name=["']nonce["'][^>]*>`)
	valueAttrRe  = regexp.MustCompile(`value=["']([^"']+)["']`)
	csrfNonceRe  = regexp.MustCompile(`csrfNonce['"]?\s*:\s*["']([0-9A-Za-z]+)["']`)
	loginErrorRe = regexp.MustCompile(`(?i)(username or password is incorrect|incorrect|invalid)`)
)

// scrapeNonce finds the CSRF nonce of a CTFd HTML page.
func scrapeNonce(html []byte) string {
	if tag := nonceInputRe.Find(html); tag != nil {
		if m := valueAttrRe.FindSubmatch(tag); m != nil {
			return string(m[1])
		}
	}
	if m := csrfNonceRe.FindSubmatch(html); m != nil {
		return string(m[1])
	}
	return ""
}

func (a *Adapter) resetLogin() {
	a.loginMu.Lock()
	a.loggedIn = false
	a.loginMu.Unlock()
}

// ensureLogin performs the form login once per adapter in password mode.
func (a *Adapter) ensureLogin(ctx context.Context) error {
	if a.cfg.AuthMode != domain.AuthModePassword {
		return nil
	}
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
	if a.loggedIn {
		return nil
	}
	if err := a.login(ctx); err != nil {
		return err
	}
	a.loggedIn = true
	return nil
}

func (a *Adapter) login(ctx context.Context) error {
	if err := a.limiter.Wait(ctx); err != nil {
		return err
	}
	rctx, cancel := context.WithTimeout(ctx, timeoutOf(a.cfg))
	defer cancel()
	loginURL := a.url("/login")
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, loginURL, nil)
	if err != nil {
		return &provider.Error{Kind: provider.ErrBadResponse, Message: "invalid URL", Err: err}
	}
	req.Header.Set("User-Agent", a.userAgent)
	req.Header.Set("Accept", "text/html")
	resp, err := a.noRedirect.Do(req)
	if err != nil {
		return transportError(ctx, err)
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, maxHTMLBytes))
	resp.Body.Close()
	if err != nil {
		return transportError(ctx, err)
	}
	if resp.StatusCode >= 500 {
		return &provider.Error{Kind: provider.ErrUnreachable, Status: resp.StatusCode, Message: "the login page failed"}
	}
	if resp.StatusCode != http.StatusOK {
		return &provider.Error{Kind: provider.ErrBadResponse, Status: resp.StatusCode, Message: "the login page is not available (SSO-only instance?); use a token or session cookie"}
	}
	nonce := scrapeNonce(page)
	if nonce == "" {
		return provider.Errorf(provider.ErrBadResponse, "could not find the login form's CSRF nonce; use a token or session cookie instead")
	}
	form := url.Values{
		"name":     {a.cfg.Credentials.Username},
		"password": {a.cfg.Credentials.Password},
		"nonce":    {nonce},
		"_submit":  {"Submit"},
	}
	if err := a.limiter.Wait(ctx); err != nil {
		return err
	}
	req, err = http.NewRequestWithContext(rctx, http.MethodPost, loginURL, strings.NewReader(form.Encode()))
	if err != nil {
		return &provider.Error{Kind: provider.ErrBadResponse, Message: "invalid URL", Err: err}
	}
	req.Header.Set("User-Agent", a.userAgent)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html")
	resp, err = a.noRedirect.Do(req)
	if err != nil {
		return transportError(ctx, err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxHTMLBytes))
	resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusSeeOther:
		if lu, err := resp.Request.URL.Parse(resp.Header.Get("Location")); err == nil && isLoginPath(lu.Path) {
			return &provider.Error{Kind: provider.ErrAuth, Status: resp.StatusCode, Message: "CTFd rejected the username or password"}
		}
		return nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return &provider.Error{Kind: provider.ErrRateLimited, Status: resp.StatusCode, RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()), Message: "too many login attempts"}
	case resp.StatusCode == http.StatusOK && loginErrorRe.Match(body):
		return &provider.Error{Kind: provider.ErrAuth, Status: resp.StatusCode, Message: "CTFd rejected the username or password"}
	case resp.StatusCode >= 500:
		return &provider.Error{Kind: provider.ErrUnreachable, Status: resp.StatusCode, Message: "the login request failed"}
	}
	return &provider.Error{Kind: provider.ErrAuth, Status: resp.StatusCode, Message: "the form login did not succeed (custom login page or SSO?); use a token or session cookie instead"}
}
