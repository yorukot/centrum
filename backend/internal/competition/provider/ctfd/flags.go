package ctfd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/domain"
)

var _ provider.FlagSubmitter = (*Adapter)(nil)

// maxAttemptBytes bounds the attempt response and the page scraped for the
// CSRF nonce.
const maxAttemptBytes = 1 << 20

type attemptJSON struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// SubmitFlag implements provider.FlagSubmitter with
// POST /api/v1/challenges/attempt {"challenge_id": <int>, "submission": value}.
//
// Token mode authenticates with "Authorization: Token" (CTFd skips its CSRF
// check then). Session and password modes need the session's CSRF nonce in
// the CSRF-Token header: it is scraped from a page first (with one fresh
// login in password mode when the session expired). The attempt itself is
// sent once and never followed through redirects or retried.
//
// data.status is mapped as CTFd 3.x answers: correct, incorrect and
// already_solved are verdicts; "incorrect" with 403 (no tries left) was not
// judged and is an ErrForbidden; paused is ErrForbidden; ratelimited (or a
// bare 429) is ErrRateLimited.
func (a *Adapter) SubmitFlag(ctx context.Context, externalID, value string) (provider.SubmitResult, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(externalID), 10, 64)
	if err != nil || id <= 0 {
		return provider.SubmitResult{}, provider.Errorf(provider.ErrBadResponse, "the challenge has no numeric CTFd ID")
	}
	if a.cfg.AuthMode == domain.AuthModeNone {
		return provider.SubmitResult{}, provider.Errorf(provider.ErrUnsupported, "submitting flags needs a CTFd account (token, session cookie or password)")
	}
	nonce := ""
	if a.cfg.AuthMode == domain.AuthModeSession || a.cfg.AuthMode == domain.AuthModePassword {
		if nonce, err = a.csrfNonce(ctx); err != nil {
			return provider.SubmitResult{}, err
		}
	}
	return a.attempt(ctx, id, value, nonce)
}

// csrfNonce returns the session's CSRF nonce, logging in again once in
// password mode when the session is gone.
func (a *Adapter) csrfNonce(ctx context.Context) (string, error) {
	if err := a.ensureLogin(ctx); err != nil {
		return "", err
	}
	nonce, err := a.scrapePageNonce(ctx)
	if pe := provider.AsError(err); pe != nil && pe.Kind == provider.ErrAuth && a.cfg.AuthMode == domain.AuthModePassword {
		a.resetLogin()
		if err := a.ensureLogin(ctx); err != nil {
			return "", err
		}
		nonce, err = a.scrapePageNonce(ctx)
	}
	return nonce, err
}

// scrapePageNonce GETs /challenges (any themed page carries the nonce in
// its init script) without following redirects.
func (a *Adapter) scrapePageNonce(ctx context.Context) (string, error) {
	if err := a.limiter.Wait(ctx); err != nil {
		return "", err
	}
	rctx, cancel := context.WithTimeout(ctx, timeoutOf(a.cfg))
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, a.url("/challenges"), nil)
	if err != nil {
		return "", &provider.Error{Kind: provider.ErrBadResponse, Message: "invalid URL", Err: err}
	}
	req.Header.Set("User-Agent", a.userAgent)
	req.Header.Set("Accept", "text/html")
	resp, err := a.noRedirect.Do(req)
	if err != nil {
		return "", transportError(ctx, err)
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, maxAttemptBytes))
	resp.Body.Close()
	if err != nil {
		return "", transportError(ctx, err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", a.statusError(resp, nil)
	}
	nonce := scrapeNonce(page)
	if nonce == "" {
		// A themed page without the init script: the session is not one CTFd
		// knows (logged out pages carry a nonce too) or the theme is custom.
		return "", provider.Errorf(provider.ErrBadResponse, "could not find the CSRF nonce needed to submit flags; use a token instead")
	}
	return nonce, nil
}

func (a *Adapter) attempt(ctx context.Context, challengeID int64, value, nonce string) (provider.SubmitResult, error) {
	body, err := json.Marshal(map[string]any{"challenge_id": challengeID, "submission": value})
	if err != nil {
		return provider.SubmitResult{}, err
	}
	if err := a.limiter.Wait(ctx); err != nil {
		return provider.SubmitResult{}, err
	}
	rctx, cancel := context.WithTimeout(ctx, timeoutOf(a.cfg))
	defer cancel()
	path := "/api/v1/challenges/attempt"
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, a.url(path), bytes.NewReader(body))
	if err != nil {
		return provider.SubmitResult{}, &provider.Error{Kind: provider.ErrBadResponse, Message: "invalid URL", Err: err}
	}
	a.decorate(req, true)
	if nonce != "" {
		req.Header.Set("CSRF-Token", nonce)
	}
	resp, err := a.noRedirect.Do(req)
	if err != nil {
		return provider.SubmitResult{}, transportError(ctx, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAttemptBytes+1))
	if err != nil {
		return provider.SubmitResult{}, transportError(ctx, err)
	}
	if len(raw) > maxAttemptBytes {
		return provider.SubmitResult{}, provider.Errorf(provider.ErrBadResponse, "the attempt response is larger than %d bytes", maxAttemptBytes)
	}
	var data attemptJSON
	if isJSON(resp.Header.Get("Content-Type")) {
		var env envelope
		if json.Unmarshal(raw, &env) == nil && len(env.Data) > 0 {
			_ = json.Unmarshal(env.Data, &data)
		}
	}
	retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	switch data.Status {
	case "correct", "already_solved":
		if resp.StatusCode == http.StatusOK {
			return provider.SubmitResult{Status: provider.SubmitStatus(data.Status), Message: data.Message}, nil
		}
	case "incorrect":
		if resp.StatusCode == http.StatusOK {
			return provider.SubmitResult{Status: provider.SubmitIncorrect, Message: data.Message}, nil
		}
		// 403: no tries left; the value was not judged.
		a.logDetail("ctfd: attempt refused", slog.Int("status", resp.StatusCode), slog.String("detail", data.Message))
		return provider.SubmitResult{}, &provider.Error{Kind: provider.ErrForbidden, Status: resp.StatusCode,
			Message: "the CTF refused the attempt without judging it (no attempts left for this challenge?)", Detail: data.Message}
	case "paused":
		return provider.SubmitResult{}, &provider.Error{Kind: provider.ErrForbidden, Status: resp.StatusCode,
			Message: "the CTF is paused", Detail: data.Message}
	case "ratelimited":
		return provider.SubmitResult{}, &provider.Error{Kind: provider.ErrRateLimited, Status: resp.StatusCode,
			RetryAfter: retryAfter, Message: "the CTF asks to slow down flag submissions", Detail: data.Message}
	}
	if perr := a.statusError(resp, raw); perr != nil {
		return provider.SubmitResult{}, perr
	}
	if !isJSON(resp.Header.Get("Content-Type")) {
		return provider.SubmitResult{}, &provider.Error{Kind: provider.ErrBadResponse, Status: resp.StatusCode,
			Message: "expected JSON from the attempt endpoint but got " + contentTypeLabel(resp)}
	}
	if data.Status != "" {
		a.logDetail("ctfd: unknown attempt status", slog.String("status", data.Status), slog.String("detail", data.Message))
	}
	return provider.SubmitResult{}, &provider.Error{Kind: provider.ErrBadResponse, Status: resp.StatusCode,
		Message: "the CTF answered the attempt with an unknown status", Detail: data.Status}
}
