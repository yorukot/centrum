package provider

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrorKind classifies provider failures so synchronisation can record a clear
// message and decide when to retry.
type ErrorKind string

const (
	// ErrAuth: the provider rejected or requires credentials (401, redirect to
	// the login page, wrong password).
	ErrAuth ErrorKind = "auth"
	// ErrForbidden: authenticated but not allowed right now (403, e.g. the CTF
	// has not started, the account has no team, the account is banned).
	ErrForbidden ErrorKind = "forbidden"
	// ErrRateLimited: 429; RetryAfter says when to try again (0 when unknown).
	ErrRateLimited ErrorKind = "rate_limited"
	// ErrNotFound: 404 (challenge hidden or removed, wrong base path).
	ErrNotFound ErrorKind = "not_found"
	// ErrUnreachable: network, DNS, TLS, timeouts and 5xx responses.
	ErrUnreachable ErrorKind = "unreachable"
	// ErrBadResponse: the response is not what the adapter understands
	// (HTML error pages, custom plugins, a URL that is not a CTFd).
	ErrBadResponse ErrorKind = "bad_response"
	// ErrUnsupported: the operation is not available (manual competitions,
	// solves without an account).
	ErrUnsupported ErrorKind = "unsupported"
)

// Error is returned by adapters.
type Error struct {
	Kind ErrorKind
	// Status is the HTTP status when the failure came from a response (0 otherwise).
	Status int
	// RetryAfter is set for ErrRateLimited when the provider says when to retry.
	RetryAfter time.Duration
	// Message is a short explanation written by the adapter. It is shown to
	// users (problem details, sync runs), so it never contains text from the
	// provider's responses.
	Message string
	// Detail is provider-supplied text (error message, response body
	// excerpt, redirect target) for server logs only; Error() omits it.
	Detail string
	Err    error
}

func (e *Error) Error() string {
	var prefix string
	switch e.Kind {
	case ErrAuth:
		prefix = "authentication with the provider failed"
	case ErrForbidden:
		prefix = "the provider denied access"
	case ErrRateLimited:
		prefix = "the provider is rate limiting requests"
	case ErrNotFound:
		prefix = "not found at the provider"
	case ErrUnreachable:
		prefix = "the provider is unreachable"
	case ErrBadResponse:
		prefix = "unexpected response from the provider"
	case ErrUnsupported:
		prefix = "not supported"
	default:
		prefix = "provider error"
	}
	msg := e.Message
	if msg == "" && e.Err != nil {
		msg = e.Err.Error()
	}
	if msg != "" {
		prefix += ": " + msg
	}
	if e.Status != 0 {
		prefix += fmt.Sprintf(" (HTTP %d)", e.Status)
	}
	if e.Kind == ErrRateLimited && e.RetryAfter > 0 {
		prefix += fmt.Sprintf("; retry after %s", e.RetryAfter.Round(time.Second))
	}
	return prefix
}

func (e *Error) Unwrap() error { return e.Err }

// Errorf builds an *Error of kind with a formatted message.
func Errorf(kind ErrorKind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

// AsError returns err as *Error (nil when it is not a provider error).
func AsError(err error) *Error {
	var pe *Error
	if errors.As(err, &pe) {
		return pe
	}
	return nil
}

// KindOf returns the ErrorKind of err ("" when err is not a *Error).
func KindOf(err error) ErrorKind {
	if pe := AsError(err); pe != nil {
		return pe.Kind
	}
	return ""
}

// RetryAfterOf returns the provider's retry hint (0 when none).
func RetryAfterOf(err error) time.Duration {
	if pe := AsError(err); pe != nil {
		return pe.RetryAfter
	}
	return 0
}

// Fatal reports whether err must abort a whole synchronisation run (as
// opposed to a failure that concerns one challenge only).
func Fatal(err error) bool {
	switch KindOf(err) {
	case ErrAuth, ErrRateLimited, ErrUnreachable:
		return true
	}
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
