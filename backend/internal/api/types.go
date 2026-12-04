// Package api contains the JSON wire types of the HTTP API. Each type mirrors
// the components schema of the same name in /openapi.yaml; field order and
// names follow the contract. Handlers build these values and pass them to
// httpapi.WriteJSON.
//
// Rules (they keep the Go output identical to the contract):
//   - Every property listed under `required` is always serialised. Nullable
//     properties are pointers without `omitempty` (nil -> null).
//   - Arrays must never serialise as null: build slices with make or use the
//     NonNil helper. List responses use List[T] via NewList.
//   - Request types use Optional[T] where the contract distinguishes
//     "omitted" from "null".
//
// If you change a type here, change openapi.yaml in the same edit.
package api

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
)

// List is the shape of every list response: {"items": [...], "next_cursor": ...}.
type List[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// NewList returns a List with non-nil items.
func NewList[T any](items []T, nextCursor *string) List[T] {
	return List[T]{Items: NonNil(items), NextCursor: nextCursor}
}

// NonNil returns s, or an empty slice when s is nil.
func NonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// ---------------------------------------------------------------------------
// System
// ---------------------------------------------------------------------------

type Health struct {
	Status string `json:"status"`
}

type ServerInfo struct {
	Version                    string `json:"version"`
	PublicURL                  string `json:"public_url"`
	AllowSignup                bool   `json:"allow_signup"`
	StaleAfterSeconds          int    `json:"stale_after_seconds"`
	StallAfterSeconds          int    `json:"stall_after_seconds"`
	UnansweredRequestSeconds   int    `json:"unanswered_request_after_seconds"`
	DefaultSyncIntervalSeconds int    `json:"default_sync_interval_seconds"`
	MaxUploadBytes             int64  `json:"max_upload_bytes"`
	// SetupRequired: no workspace exists yet; the next registration creates it.
	SetupRequired bool `json:"setup_required"`
}

// ---------------------------------------------------------------------------
// Users, actors, auth
// ---------------------------------------------------------------------------

// User and UserRef carry avatar_url. Handlers leave it nil: internal/avatar
// fills it on every response (httpapi.WriteJSON) and realtime event, from
// the email (User) or by ID (UserRef). Never add an email to UserRef.
type User struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	AvatarURL   *string   `json:"avatar_url"`
	CreatedAt   time.Time `json:"created_at"`
}

type UserRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	AvatarURL   *string   `json:"avatar_url"`
}

type AgentRef struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Owner UserRef   `json:"owner"`
}

// Actor is who did something. Use HumanActor, AgentActor or SystemActor.
type Actor struct {
	Kind  domain.ActorKind `json:"kind"`
	User  *UserRef         `json:"user"`
	Agent *AgentRef        `json:"agent"`
}

func HumanActor(u UserRef) Actor    { return Actor{Kind: domain.ActorHuman, User: &u} }
func AgentActor(a AgentRef) Actor   { return Actor{Kind: domain.ActorAgent, Agent: &a} }
func SystemActor() Actor            { return Actor{Kind: domain.ActorSystem} }
func PtrUserRef(u UserRef) *UserRef { return &u }

// ActorFromColumns builds an Actor from the usual LEFT JOIN columns
// (actor kind, user id/name, agent id/name, agent owner id/name). Missing
// joined rows (e.g. a deleted user) degrade to empty names.
func ActorFromColumns(kind string, userID *uuid.UUID, userName *string,
	agentID *uuid.UUID, agentName *string, ownerID *uuid.UUID, ownerName *string,
) Actor {
	a := Actor{Kind: domain.ActorKind(kind)}
	if userID != nil {
		a.User = &UserRef{ID: *userID, DisplayName: deref(userName)}
	}
	if agentID != nil {
		ref := AgentRef{ID: *agentID, Name: deref(agentName)}
		if ownerID != nil {
			ref.Owner = UserRef{ID: *ownerID, DisplayName: deref(ownerName)}
		}
		a.Agent = &ref
	}
	return a
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type RegisterRequest struct {
	Email       string  `json:"email"`
	Password    string  `json:"password"`
	DisplayName string  `json:"display_name"`
	InviteCode  *string `json:"invite_code"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type Me struct {
	Kind  string   `json:"kind"` // "human" or "agent"
	User  *User    `json:"user"`
	Agent *Agent   `json:"agent"`
	Teams []MeTeam `json:"teams"`
	// Workspace is the installation's team (the oldest of Teams); nil only
	// for a human who belongs to no team.
	Workspace *MeWorkspace `json:"workspace"`
}

type MeWorkspace struct {
	ID   uuid.UUID        `json:"id"`
	Name string           `json:"name"`
	Role *domain.TeamRole `json:"role"`
}

type MeTeam struct {
	ID   uuid.UUID        `json:"id"`
	Name string           `json:"name"`
	Role *domain.TeamRole `json:"role"`
}

// ---------------------------------------------------------------------------
// Teams
// ---------------------------------------------------------------------------

type TeamRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type Team struct {
	ID          uuid.UUID       `json:"id"`
	Name        string          `json:"name"`
	Role        domain.TeamRole `json:"role"`
	MemberCount int64           `json:"member_count"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type UpdateTeamRequest struct {
	Name *string `json:"name"`
}

type Member struct {
	User     User            `json:"user"`
	Role     domain.TeamRole `json:"role"`
	JoinedAt time.Time       `json:"joined_at"`
}

type UpdateMemberRequest struct {
	Role domain.TeamRole `json:"role"`
}

type InviteStatus string

const (
	InviteValid   InviteStatus = "valid"
	InviteExpired InviteStatus = "expired"
	InviteUsed    InviteStatus = "used"
)

type Invite struct {
	ID        uuid.UUID       `json:"id"`
	Code      string          `json:"code"`
	URL       string          `json:"url"`
	TeamID    uuid.UUID       `json:"team_id"`
	Role      domain.TeamRole `json:"role"`
	Status    InviteStatus    `json:"status"`
	CreatedBy *UserRef        `json:"created_by"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
	UsedAt    *time.Time      `json:"used_at"`
	UsedBy    *UserRef        `json:"used_by"`
}

type CreateInviteRequest struct {
	Role           *domain.TeamRole `json:"role"`
	ExpiresInHours *int             `json:"expires_in_hours"`
}

type InvitePreview struct {
	Code      string          `json:"code"`
	Team      TeamRef         `json:"team"`
	Role      domain.TeamRole `json:"role"`
	Status    InviteStatus    `json:"status"`
	ExpiresAt time.Time       `json:"expires_at"`
}

// ---------------------------------------------------------------------------
// Activities
// ---------------------------------------------------------------------------

type Activity struct {
	ID            uuid.UUID           `json:"id"`
	TeamID        uuid.UUID           `json:"team_id"`
	CompetitionID *uuid.UUID          `json:"competition_id"`
	ChallengeID   *uuid.UUID          `json:"challenge_id"`
	Actor         Actor               `json:"actor"`
	Kind          domain.ActivityKind `json:"kind"`
	Data          json.RawMessage     `json:"data"`
	CreatedAt     time.Time           `json:"created_at"`
}
