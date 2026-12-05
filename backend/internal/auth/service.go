package auth

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Write throttles for "last used" style timestamps.
const (
	sessionRefreshEvery  = time.Hour
	tokenTouchEvery      = time.Minute
	agentSeenTouchEvery  = 15 * time.Second
	sessionCleanupPeriod = time.Hour
)

// Service resolves credentials and manages sessions. It implements httpapi.Authenticator.
type Service struct {
	d *app.Deps
	// Login/registration attempt limits (nil: disabled).
	perIP, perEmail *keyedLimiter
}

var _ httpapi.Authenticator = (*Service)(nil)

// NewService returns a Service using d.
func NewService(d *app.Deps) *Service {
	return &Service{d: d, perIP: newKeyedLimiter(d.Config.AuthRateLimitIP), perEmail: newKeyedLimiter(d.Config.AuthRateLimitEmail)}
}

// throttleIP applies the per-client-IP attempt limit; false means 429 has
// been written.
func (s *Service) throttleIP(w http.ResponseWriter, r *http.Request) bool {
	if d := s.perIP.wait(clientIP(r, s.d.Config.TrustedProxies), time.Now()); d > 0 {
		rateLimited(w, r, d)
		return false
	}
	return true
}

// throttleEmail applies the per-email login attempt limit.
func (s *Service) throttleEmail(w http.ResponseWriter, r *http.Request, email string) bool {
	if d := s.perEmail.wait(email, time.Now()); d > 0 {
		rateLimited(w, r, d)
		return false
	}
	return true
}

func (s *Service) now() time.Time { return s.d.Now() }

// AuthenticateSession resolves a session cookie value to a human principal.
// Sessions slide: an active session is extended to now+SessionTTL at most
// once per hour; the principal's SessionExtendedTo then carries the new
// expiry so the cookie is re-issued with it.
func (s *Service) AuthenticateSession(ctx context.Context, token string) (*httpapi.Principal, error) {
	now := s.now()
	row, err := s.d.Queries.AuthGetSession(ctx, store.AuthGetSessionParams{TokenHash: HashToken(token), Now: now})
	if db.IsNoRows(err) {
		return nil, httpapi.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	var extended time.Time
	if now.Sub(row.LastSeenAt) >= sessionRefreshEvery {
		extended = now.Add(s.d.Config.SessionTTL)
		if err := s.d.Queries.AuthTouchSession(ctx, store.AuthTouchSessionParams{
			ID: row.SessionID, Now: now, ExpiresAt: extended,
		}); err != nil {
			return nil, err
		}
	}
	memberships, err := s.d.Queries.AuthListMemberships(ctx, row.UserID)
	if err != nil {
		return nil, err
	}
	p := &httpapi.Principal{
		Kind:        httpapi.PrincipalHuman,
		UserID:      row.UserID,
		Email:       row.Email,
		DisplayName: row.DisplayName,
		SessionID:   row.SessionID,
		Memberships: make(map[uuid.UUID]domain.TeamRole, len(memberships)),
		// The cookie must slide with the row (Authenticate re-issues it).
		SessionExtendedTo: extended,
	}
	for _, m := range memberships {
		p.Memberships[m.TeamID] = domain.TeamRole(m.Role)
	}
	if len(memberships) > 0 {
		p.WorkspaceID = memberships[0].TeamID // oldest team first
	}
	return p, nil
}

// AuthenticateAgentToken resolves a bearer token to an agent principal. Revoked,
// expired and archived-agent tokens, and tokens whose owner left the team, are rejected.
func (s *Service) AuthenticateAgentToken(ctx context.Context, token string) (*httpapi.Principal, error) {
	if !strings.HasPrefix(token, AgentTokenPrefix) {
		return nil, httpapi.ErrUnauthenticated
	}
	row, err := s.d.Queries.AuthGetAgentToken(ctx, HashToken(token))
	if db.IsNoRows(err) {
		return nil, httpapi.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if row.RevokedAt != nil || row.ArchivedAt != nil || (row.ExpiresAt != nil && !now.Before(*row.ExpiresAt)) {
		return nil, httpapi.ErrUnauthenticated
	}
	if row.LastUsedAt == nil || now.Sub(*row.LastUsedAt) >= tokenTouchEvery {
		if err := s.d.Queries.AuthTouchAgentToken(ctx, store.AuthTouchAgentTokenParams{ID: row.TokenID, At: now}); err != nil {
			return nil, err
		}
	}
	if row.AgentLastSeenAt == nil || now.Sub(*row.AgentLastSeenAt) >= agentSeenTouchEvery {
		if err := s.d.Queries.AuthTouchAgent(ctx, store.AuthTouchAgentParams{ID: row.AgentID, At: now}); err != nil {
			return nil, err
		}
	}
	return &httpapi.Principal{
		Kind:         httpapi.PrincipalAgent,
		AgentID:      row.AgentID,
		AgentName:    row.AgentName,
		AgentTeamID:  row.TeamID,
		AgentOwnerID: row.OwnerUserID,
		TokenID:      row.TokenID,
		AgentKind:    domain.AgentKind(row.AgentKind),
	}, nil
}

// createSession inserts a session (inside the caller's transaction when q is
// tx-bound) and returns the cookie value and expiry.
func (s *Service) createSession(ctx context.Context, q *store.Queries, userID uuid.UUID, r *http.Request) (string, time.Time, error) {
	token, hash, err := newSessionToken()
	if err != nil {
		return "", time.Time{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", time.Time{}, err
	}
	expires := s.now().Add(s.d.Config.SessionTTL)
	ua := truncate(r.UserAgent(), 512)
	ip := clientIP(r, s.d.Config.TrustedProxies)
	if err := q.AuthCreateSession(ctx, store.AuthCreateSessionParams{
		ID: id, UserID: userID, TokenHash: hash, UserAgent: &ua, Ip: &ip, ExpiresAt: expires,
	}); err != nil {
		return "", time.Time{}, fmt.Errorf("create session: %w", err)
	}
	return token, expires, nil
}

// cleanupSessions deletes expired sessions periodically (background service).
func (s *Service) cleanupSessions(ctx context.Context) error {
	ticker := time.NewTicker(sessionCleanupPeriod)
	defer ticker.Stop()
	for {
		if n, err := s.d.Queries.AuthDeleteExpiredSessions(ctx, s.now()); err != nil {
			s.d.Logger.Warn("delete expired sessions", "error", err)
		} else if n > 0 {
			s.d.Logger.Info("deleted expired sessions", "count", n)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
