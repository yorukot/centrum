// Package httpapi holds the HTTP plumbing shared by every domain package:
// the request principal, RFC 9457 problems, JSON decoding, validation, query
// parameters, cursors, middleware, the route groups (Routers) and the
// team-scoped Authorizer. It does not import any domain package.
package httpapi

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
)

// PrincipalKind is "human" (web session) or "agent" (bearer token).
type PrincipalKind string

const (
	PrincipalHuman PrincipalKind = "human"
	PrincipalAgent PrincipalKind = "agent"
)

// Principal is the authenticated caller. Identity used for senders and actors
// must always come from here, never from request bodies.
type Principal struct {
	Kind PrincipalKind

	// Human fields (Kind == PrincipalHuman).
	UserID      uuid.UUID
	Email       string
	DisplayName string
	SessionID   uuid.UUID
	// SessionExtendedTo is the session's new expiry when this request slid
	// it (zero otherwise); Authenticate then re-issues the cookie with it.
	SessionExtendedTo time.Time
	// Memberships maps team ID to the user's role, loaded per request.
	Memberships map[uuid.UUID]domain.TeamRole
	// WorkspaceID is the oldest team the user belongs to (uuid.Nil if none).
	// An installation has one team, the workspace; use Workspace().
	WorkspaceID uuid.UUID

	// Agent fields (Kind == PrincipalAgent).
	AgentID      uuid.UUID
	AgentName    string
	AgentTeamID  uuid.UUID
	AgentOwnerID uuid.UUID
	TokenID      uuid.UUID
	// AgentKind is worker or supervisor.
	AgentKind domain.AgentKind
}

func (p *Principal) IsHuman() bool { return p != nil && p.Kind == PrincipalHuman }
func (p *Principal) IsAgent() bool { return p != nil && p.Kind == PrincipalAgent }

// IsSupervisor: an agent token of a supervisor.
func (p *Principal) IsSupervisor() bool { return p.IsAgent() && p.AgentKind == domain.AgentSupervisor }

// InTeam reports whether the principal may access resources of teamID.
func (p *Principal) InTeam(teamID uuid.UUID) bool {
	switch {
	case p.IsHuman():
		_, ok := p.Memberships[teamID]
		return ok
	case p.IsAgent():
		return p.AgentTeamID == teamID
	}
	return false
}

// Workspace returns the principal's default team: the agent's team, or the
// human's workspace (uuid.Nil for a human without a team). Optional team_id
// parameters default to it.
func (p *Principal) Workspace() uuid.UUID {
	switch {
	case p.IsAgent():
		return p.AgentTeamID
	case p.IsHuman():
		return p.WorkspaceID
	}
	return uuid.Nil
}

// Role returns the human's role in teamID. Agents have no role.
func (p *Principal) Role(teamID uuid.UUID) (domain.TeamRole, bool) {
	if !p.IsHuman() {
		return "", false
	}
	r, ok := p.Memberships[teamID]
	return r, ok
}

// HasRole reports whether the principal is a human with at least min in teamID.
func (p *Principal) HasRole(teamID uuid.UUID, min domain.TeamRole) bool {
	r, ok := p.Role(teamID)
	return ok && r.AtLeast(min)
}

// TeamIDs returns the accessible team IDs in a stable order.
func (p *Principal) TeamIDs() []uuid.UUID {
	if p.IsAgent() {
		return []uuid.UUID{p.AgentTeamID}
	}
	if !p.IsHuman() {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(p.Memberships))
	for id := range p.Memberships {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids
}

// ActorKind is the activity/message actor kind of this principal.
func (p *Principal) ActorKind() domain.ActorKind {
	if p.IsAgent() {
		return domain.ActorAgent
	}
	return domain.ActorHuman
}

// UserIDPtr is the user ID for humans, nil for agents (handy for nullable columns).
func (p *Principal) UserIDPtr() *uuid.UUID {
	if !p.IsHuman() {
		return nil
	}
	id := p.UserID
	return &id
}

// AgentIDPtr is the agent ID for agents, nil for humans.
func (p *Principal) AgentIDPtr() *uuid.UUID {
	if !p.IsAgent() {
		return nil
	}
	id := p.AgentID
	return &id
}

// AuthMethod records how the request was authenticated.
type AuthMethod int

const (
	AuthNone AuthMethod = iota
	AuthCookie
	AuthBearer
)

type ctxKey int

const (
	principalKey ctxKey = iota
	authMethodKey
	requestIDKey
	loggerKey
	requestInfoKey
)

// requestInfo is a mutable per-request record created by Logger so that the
// access log line can include the principal resolved further down the chain.
type requestInfo struct {
	principal *Principal
}

// WithPrincipal returns ctx carrying p and the authentication method.
func WithPrincipal(ctx context.Context, p *Principal, method AuthMethod) context.Context {
	if ri, ok := ctx.Value(requestInfoKey).(*requestInfo); ok {
		ri.principal = p
	}
	ctx = context.WithValue(ctx, principalKey, p)
	return context.WithValue(ctx, authMethodKey, method)
}

// PrincipalFrom returns the principal or nil for anonymous requests.
func PrincipalFrom(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalKey).(*Principal)
	return p
}

// AuthMethodFrom returns how the request was authenticated.
func AuthMethodFrom(ctx context.Context) AuthMethod {
	m, _ := ctx.Value(authMethodKey).(AuthMethod)
	return m
}

// MustPrincipal returns the principal of a request routed through
// Routers.Any, Routers.Human or Routers.Agent (which guarantee one). It panics
// when called on an anonymous request, which indicates a routing bug.
func MustPrincipal(r *http.Request) *Principal {
	p := PrincipalFrom(r.Context())
	if p == nil {
		panic("httpapi.MustPrincipal: no principal; register the route on Routers.Any/Human/Agent")
	}
	return p
}
