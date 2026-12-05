// Wire types of competition tunnels (VPN, SSH, proxy); see
// (docs/src/content/docs/server/tunnels.md).

package api

import (
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
)

// TunnelSummary is the non-secret facts of a tunnel's config (the
// tunnels.summary column).
type TunnelSummary struct {
	Endpoint           string   `json:"endpoint"`
	Username           *string  `json:"username"`
	Addresses          []string `json:"addresses"`
	Routes             []string `json:"routes"`
	DNS                []string `json:"dns"`
	HostKeyFingerprint *string  `json:"host_key_fingerprint"`
	Ignored            []string `json:"ignored"`
}

// Server states of TunnelServerState.
const (
	TunnelIdle       = "idle"
	TunnelConnecting = "connecting"
	TunnelUp         = "up"
	TunnelFailed     = "failed"
)

// TunnelServerState is the server's connection through its tunnel (in memory).
type TunnelServerState struct {
	State string     `json:"state"`
	Error *string    `json:"error"`
	Since *time.Time `json:"since"`
}

// Tunnel is a competition's tunnel, without its config.
type Tunnel struct {
	ID            uuid.UUID          `json:"id"`
	CompetitionID uuid.UUID          `json:"competition_id"`
	Name          string             `json:"name"`
	Kind          domain.TunnelKind  `json:"kind"`
	Summary       TunnelSummary      `json:"summary"`
	Notes         string             `json:"notes"`
	ForServer     bool               `json:"for_server"`
	Supervisor    *AgentRef          `json:"supervisor"`
	ServerState   *TunnelServerState `json:"server_state"`
	CreatedBy     *UserRef           `json:"created_by"`
	CreatedAt     time.Time          `json:"created_at"`
	UpdatedAt     time.Time          `json:"updated_at"`
}

// TunnelList is the response of GET /competitions/{competitionId}/tunnels.
type TunnelList struct {
	Items      []Tunnel `json:"items"`
	NextCursor *string  `json:"next_cursor"`
}

// TunnelConfigInput is a write-only config: on update an omitted field keeps
// its stored value and null clears it.
type TunnelConfigInput struct {
	Conf       Optional[string] `json:"conf"`
	Username   Optional[string] `json:"username"`
	Password   Optional[string] `json:"password"`
	URL        Optional[string] `json:"url"`
	PrivateKey Optional[string] `json:"private_key"`
	HostKey    Optional[string] `json:"host_key"`
}

// TunnelConfig is a stored config with its secrets (null: not used by the kind).
type TunnelConfig struct {
	Conf       *string `json:"conf"`
	Username   *string `json:"username"`
	Password   *string `json:"password"`
	URL        *string `json:"url"`
	PrivateKey *string `json:"private_key"`
	HostKey    *string `json:"host_key"`
}

// CreateTunnelRequest is the body of POST /competitions/{competitionId}/tunnels.
type CreateTunnelRequest struct {
	Name         string            `json:"name"`
	Kind         domain.TunnelKind `json:"kind"`
	Config       TunnelConfigInput `json:"config"`
	Notes        string            `json:"notes"`
	ForServer    bool              `json:"for_server"`
	SupervisorID *uuid.UUID        `json:"supervisor_id"`
}

// UpdateTunnelRequest is the body of PATCH /tunnels/{tunnelId}.
type UpdateTunnelRequest struct {
	Name         *string             `json:"name"`
	Config       *TunnelConfigInput  `json:"config"`
	Notes        *string             `json:"notes"`
	ForServer    *bool               `json:"for_server"`
	SupervisorID Optional[uuid.UUID] `json:"supervisor_id"`
}

// ServerTunnelInput is CreateCompetitionRequest.tunnel.
type ServerTunnelInput struct {
	Name   string            `json:"name"`
	Kind   domain.TunnelKind `json:"kind"`
	Config TunnelConfigInput `json:"config"`
	Notes  string            `json:"notes"`
}

// FleetTunnel is a tunnel assigned to the calling supervisor.
type FleetTunnel struct {
	ID              uuid.UUID         `json:"id"`
	Name            string            `json:"name"`
	Kind            domain.TunnelKind `json:"kind"`
	CompetitionID   uuid.UUID         `json:"competition_id"`
	CompetitionName string            `json:"competition_name"`
	Summary         TunnelSummary     `json:"summary"`
	Notes           string            `json:"notes"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

// FleetTunnelConfig is the response of GET /me/fleet/tunnels/{tunnelId}.
type FleetTunnelConfig struct {
	FleetTunnel
	Config TunnelConfig `json:"config"`
}
