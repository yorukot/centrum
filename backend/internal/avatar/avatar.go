// Package avatar computes user avatar URLs and fills the avatar_url field of
// every user object in API responses and realtime events.
//
// The URL is a Gravatar URL derived from the user's email
// (GravatarURL). It is computed on the server because browsers on plain-HTTP
// origins have no crypto.subtle, and because clients never need other users'
// emails: only the hash leaves the server. CENTRUM_GRAVATAR=false turns it off
// (avatar_url is null).
//
// Handlers do not deal with avatars. The /api/v1 router passes every
// httpapi.WriteJSON value through Resolver.Fill (httpapi.FillJSON), and the
// realtime broker passes every event's data through it, so a user object
// anywhere in a response (api.User, api.UserRef, or any future struct with
// `id` uuid and `avatar_url` *string fields) gets its URL. Fill never modifies
// its argument: it returns a copy in which the user objects are replaced.
package avatar

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/store"
)

// GravatarURL returns the Gravatar URL of email:
// https://gravatar.com/avatar/<sha256(lower(trim(email)))>?s=80&d=404
// (d=404: no default image, so clients fall back to initials).
func GravatarURL(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "https://gravatar.com/avatar/" + hex.EncodeToString(sum[:]) + "?s=80&d=404"
}

// Lookup returns the emails of the given users; unknown IDs are omitted.
type Lookup func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)

// maxCached bounds the user ID -> URL cache (it is cleared when full).
const maxCached = 10000

// Resolver fills avatar URLs. Safe for concurrent use.
type Resolver struct {
	enabled bool
	lookup  Lookup
	logger  *slog.Logger

	mu    sync.Mutex
	cache map[uuid.UUID]string // emails never change, so neither do the URLs
}

// NewResolver returns a resolver; enabled is CENTRUM_GRAVATAR.
func NewResolver(enabled bool, lookup Lookup, logger *slog.Logger) *Resolver {
	if logger == nil {
		logger = slog.Default()
	}
	return &Resolver{enabled: enabled, lookup: lookup, logger: logger, cache: map[uuid.UUID]string{}}
}

// Enabled reports whether avatar URLs are produced at all.
func (r *Resolver) Enabled() bool { return r != nil && r.enabled }

// URL returns the avatar URL for email, or nil when avatars are disabled.
func (r *Resolver) URL(email string) *string {
	if !r.Enabled() || strings.TrimSpace(email) == "" {
		return nil
	}
	u := GravatarURL(email)
	return &u
}

// Fill returns v with avatar_url set on every user object it contains (a copy
// where needed; v itself is never modified). Objects with an `email` field use
// it; the others are resolved by ID with one query (and a cache). Unknown
// users and lookup failures leave avatar_url null.
func (r *Resolver) Fill(ctx context.Context, v any) any {
	if !r.Enabled() || v == nil {
		return v
	}
	rv := reflectValue(v)
	var c collector
	c.collect(rv, 0)
	if c.users == 0 {
		return v
	}
	urls := r.urlsFor(ctx, c.ids)
	return rebuild(rv, func(id uuid.UUID, email string) *string {
		if email != "" {
			u := GravatarURL(email)
			return &u
		}
		if u, ok := urls[id]; ok {
			return &u
		}
		return nil
	}, 0).Interface()
}

// urlsFor resolves IDs to URLs through the cache and one lookup.
func (r *Resolver) urlsFor(ctx context.Context, ids map[uuid.UUID]struct{}) map[uuid.UUID]string {
	out := make(map[uuid.UUID]string, len(ids))
	var missing []uuid.UUID
	r.mu.Lock()
	for id := range ids {
		if u, ok := r.cache[id]; ok {
			out[id] = u
		} else {
			missing = append(missing, id)
		}
	}
	r.mu.Unlock()
	if len(missing) == 0 || r.lookup == nil {
		return out
	}
	emails, err := r.lookup(ctx, missing)
	if err != nil {
		r.logger.WarnContext(ctx, "avatar: look up user emails", slog.Any("error", err))
		return out
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.cache)+len(emails) > maxCached {
		r.cache = map[uuid.UUID]string{}
	}
	for id, email := range emails {
		u := GravatarURL(email)
		out[id] = u
		r.cache[id] = u
	}
	return out
}

// StoreLookup is the Lookup backed by the users table.
func StoreLookup(q *store.Queries) Lookup {
	return func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
		rows, err := q.AvatarUserEmails(ctx, ids)
		if err != nil {
			return nil, err
		}
		out := make(map[uuid.UUID]string, len(rows))
		for _, row := range rows {
			out[row.ID] = row.Email
		}
		return out, nil
	}
}

// eventTimeout bounds the lookup made while publishing a realtime event.
const eventTimeout = 2 * time.Second

// FillEvent is Fill for realtime event data (no request context).
func (r *Resolver) FillEvent(data any) any {
	ctx, cancel := context.WithTimeout(context.Background(), eventTimeout)
	defer cancel()
	return r.Fill(ctx, data)
}
