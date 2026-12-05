// Wire types of supervisors: the human side (/supervisors/...) and the
// supervisor layer (/me/fleet/...); see
// (docs/src/content/docs/agents/supervisor.md).

package api

import (
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
)

// CreateSupervisorRequest is the body of POST /supervisors.
type CreateSupervisorRequest struct {
	TeamID           uuid.UUID                  `json:"team_id"`
	Name             string                     `json:"name"`
	Harness          *string                    `json:"harness"`
	Model            *string                    `json:"model"`
	Description      *string                    `json:"description"`
	WorkerHarness    *string                    `json:"worker_harness"`
	WorkerModel      *string                    `json:"worker_model"`
	WorkerNamePrefix string                     `json:"worker_name_prefix"`
	Challenges       []SupervisorChallengeCount `json:"challenges"`
}

// SupervisorChallengeCount is how many workers one challenge gets.
type SupervisorChallengeCount struct {
	ChallengeID uuid.UUID `json:"challenge_id"`
	Count       int       `json:"count"`
}

// SupervisorCreated is the response of POST /supervisors.
type SupervisorCreated struct {
	Supervisor Agent             `json:"supervisor"`
	Token      AgentTokenCreated `json:"token"`
	Workers    []Agent           `json:"workers"`
}

// AddWorkersRequest adds workers to one challenge (POST
// /supervisors/{agentId}/workers and POST /me/fleet/workers). Absent
// harness, model and name_prefix take the defaults; Set tells an absent
// harness or model from an explicit null.
type AddWorkersRequest struct {
	ChallengeID uuid.UUID        `json:"challenge_id"`
	Count       *int             `json:"count"`
	Harness     Optional[string] `json:"harness"`
	Model       Optional[string] `json:"model"`
	NamePrefix  *string          `json:"name_prefix"`
}

// SetWorkerHealthRequest is the body of PUT /me/fleet/workers/{workerRef}/health.
type SetWorkerHealthRequest struct {
	State domain.HealthState `json:"state"`
	Note  *string            `json:"note"`
}

// SupervisorMessage is an instruction (sender_kind human) or a report
// (sender_kind supervisor) in a supervisor's thread.
type SupervisorMessage struct {
	ID           uuid.UUID `json:"id"`
	SupervisorID uuid.UUID `json:"supervisor_id"`
	Seq          int64     `json:"seq"`
	SenderKind   string    `json:"sender_kind"`
	Sender       *UserRef  `json:"sender"`
	Content      string    `json:"content"`
	CreatedAt    time.Time `json:"created_at"`
}

// Sender kinds of SupervisorMessage.
const (
	SupervisorSenderHuman      = "human"
	SupervisorSenderSupervisor = "supervisor"
)

// SupervisorMessagePage is a page of a supervisor's thread.
type SupervisorMessagePage struct {
	Items      []SupervisorMessage `json:"items"`
	NextCursor int64               `json:"next_cursor"`
	PrevCursor *int64              `json:"prev_cursor"`
	HasMore    bool                `json:"has_more"`
	LatestSeq  int64               `json:"latest_seq"`
}

// PostSupervisorMessageRequest is the JSON body of a thread post.
type PostSupervisorMessageRequest struct {
	Content string `json:"content"`
}

// FleetChallengeRef is a challenge as a supervisor sees it (no content).
type FleetChallengeRef struct {
	ID              uuid.UUID `json:"id"`
	Name            string    `json:"name"`
	Category        string    `json:"category"`
	Points          int32     `json:"points"`
	Solved          bool      `json:"solved"`
	CompetitionID   uuid.UUID `json:"competition_id"`
	CompetitionName string    `json:"competition_name"`
}

// FleetChallenge is an item of GET /me/fleet/challenges.
type FleetChallenge struct {
	FleetChallengeRef
	Window      string `json:"window"`
	WorkerCount int64  `json:"worker_count"`
}

// FleetChallengeList is the response of GET /me/fleet/challenges.
type FleetChallengeList struct {
	Items      []FleetChallenge `json:"items"`
	NextCursor *string          `json:"next_cursor"`
}

// FleetParticipation is the worker's own report on its challenge.
type FleetParticipation struct {
	Status    domain.ReportedStatus `json:"status"`
	Objective *string               `json:"objective"`
	UpdatedAt *time.Time            `json:"updated_at"`
}

// FleetWorker is one of a supervisor's workers.
type FleetWorker struct {
	ID            uuid.UUID           `json:"id"`
	Name          string              `json:"name"`
	Harness       *string             `json:"harness"`
	Model         *string             `json:"model"`
	Window        *string             `json:"window"`
	Dir           *string             `json:"dir"`
	Challenge     *FleetChallengeRef  `json:"challenge"`
	Freshness     domain.Freshness    `json:"freshness"`
	LastSeenAt    *time.Time          `json:"last_seen_at"`
	Participation *FleetParticipation `json:"participation"`
	Health        *AgentHealth        `json:"health"`
	ArchivedAt    *time.Time          `json:"archived_at"`
}

// FleetWorkerList is the response of POST /me/fleet/workers.
type FleetWorkerList struct {
	Items      []FleetWorker `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

// FleetWindow is one challenge's tmux window.
type FleetWindow struct {
	Window      string            `json:"window"`
	Challenge   FleetChallengeRef `json:"challenge"`
	WorkerCount int               `json:"worker_count"`
}

// Fleet is a supervisor's snapshot (GET /me/fleet).
type Fleet struct {
	Supervisor          string        `json:"supervisor"`
	MaxWorkersPerWindow int           `json:"max_workers_per_window"`
	Windows             []FleetWindow `json:"windows"`
	Workers             []FleetWorker `json:"workers"`
	Tunnels             []FleetTunnel `json:"tunnels"`
}

// FleetWorkerRef names a worker in a fleet event.
type FleetWorkerRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Fleet event types.
const (
	FleetWorkerAdded      = "worker_added"
	FleetWorkerMoved      = "worker_moved"
	FleetWorkerUnassigned = "worker_unassigned"
	FleetWorkerArchived   = "worker_archived"
	FleetWorkerRenamed    = "worker_renamed"
	FleetSolved           = "solved"
	FleetStale            = "stale"
	FleetRecovered        = "recovered"
	FleetNeverSeen        = "never_seen"
	FleetTunnelChanged    = "tunnel_changed"
)

// FleetEvent is a fleet change reported at a supervisor's check-in.
type FleetEvent struct {
	Type        string          `json:"type"`
	Message     string          `json:"message"`
	Worker      *FleetWorkerRef `json:"worker"`
	ChallengeID *uuid.UUID      `json:"challenge_id"`
}

// MyFleetCheckin is the response of POST /me/fleet/checkin.
type MyFleetCheckin struct {
	Fleet             Fleet               `json:"fleet"`
	PreviousCheckinAt *time.Time          `json:"previous_checkin_at"`
	CheckedInAt       time.Time           `json:"checked_in_at"`
	Instructions      []SupervisorMessage `json:"instructions"`
	MoreInstructions  bool                `json:"more_instructions"`
	Events            []FleetEvent        `json:"events"`
}

// FleetWorkerAgentsMd is the response of GET
// /me/fleet/workers/{workerRef}/agents-md.
type FleetWorkerAgentsMd struct {
	Worker        string            `json:"worker"`
	Dir           string            `json:"dir"`
	Filename      string            `json:"filename"`
	Content       string            `json:"content"`
	EnvFile       string            `json:"env_file"`
	DefaultPrompt *DefaultPromptRef `json:"default_prompt"`
}

// AgentUpdatedData is the data of the agent.updated realtime event.
type AgentUpdatedData struct {
	Agent Agent `json:"agent"`
}

// SupervisorMessageEventData is the data of supervisor.message.created.
type SupervisorMessageEventData struct {
	Message SupervisorMessage `json:"message"`
}

// HealthOf builds Agent.health from the agents.health_* columns (nil when
// no health was reported).
func HealthOf(state, note *string, at *time.Time) *AgentHealth {
	if state == nil || at == nil {
		return nil
	}
	return &AgentHealth{State: domain.HealthState(*state), Note: note, At: *at}
}

// FleetOf builds Agent.fleet: set for supervisors only.
func FleetOf(kind string, workers int64, lastReport *time.Time) *AgentFleetSummary {
	if domain.AgentKind(kind) != domain.AgentSupervisor {
		return nil
	}
	return &AgentFleetSummary{WorkerCount: workers, LastReportAt: lastReport}
}
