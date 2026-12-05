// Wire types of the collaboration domain (backend-collab agent).

package api

import (
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
)

// ---------------------------------------------------------------------------
// Agents
// ---------------------------------------------------------------------------

type Agent struct {
	ID                        uuid.UUID        `json:"id"`
	TeamID                    uuid.UUID        `json:"team_id"`
	Name                      string           `json:"name"`
	Harness                   *string          `json:"harness"`
	Model                     *string          `json:"model"`
	Description               string           `json:"description"`
	Owner                     UserRef          `json:"owner"`
	LastSeenAt                *time.Time       `json:"last_seen_at"`
	Freshness                 domain.Freshness `json:"freshness"`
	CurrentParticipationCount int64            `json:"current_participation_count"`
	ActiveTokenCount          int64            `json:"active_token_count"`
	CreatedAt                 time.Time        `json:"created_at"`
	UpdatedAt                 time.Time        `json:"updated_at"`
	ArchivedAt                *time.Time       `json:"archived_at"`
	// Assignment is the challenge a human or the agent's supervisor
	// assigned it to (nil: none; always nil for supervisors).
	Assignment *AgentAssignment `json:"assignment"`
	Kind       domain.AgentKind `json:"kind"`
	// SupervisorID is the supervisor managing this worker (nil: none).
	SupervisorID *uuid.UUID `json:"supervisor_id"`
	// Health is what the supervisor last reported (nil: nothing).
	Health *AgentHealth `json:"health"`
	// Fleet is set for supervisors only.
	Fleet *AgentFleetSummary `json:"fleet"`
}

// AgentHealth is a worker's health as its supervisor last reported it.
type AgentHealth struct {
	State domain.HealthState `json:"state"`
	Note  *string            `json:"note"`
	At    time.Time          `json:"at"`
}

// AgentFleetSummary is a supervisor's fleet at a glance.
type AgentFleetSummary struct {
	WorkerCount  int64      `json:"worker_count"`
	LastReportAt *time.Time `json:"last_report_at"`
}

// AgentAssignment is an agent's current assignment.
type AgentAssignment struct {
	ChallengeID     uuid.UUID `json:"challenge_id"`
	ChallengeName   string    `json:"challenge_name"`
	CompetitionID   uuid.UUID `json:"competition_id"`
	CompetitionName string    `json:"competition_name"`
	AssignedAt      time.Time `json:"assigned_at"`
	AssignedBy      *UserRef  `json:"assigned_by"`
}

// AssignAgentRequest is the body of PUT /agents/{agentId}/assignment.
type AssignAgentRequest struct {
	ChallengeID uuid.UUID `json:"challenge_id"`
}

// AgentAssignedData is the data of the agent.assigned realtime event.
type AgentAssignedData struct {
	AgentID             uuid.UUID  `json:"agent_id"`
	ChallengeID         *uuid.UUID `json:"challenge_id"`
	PreviousChallengeID *uuid.UUID `json:"previous_challenge_id"`
}

type CreateAgentRequest struct {
	TeamID            uuid.UUID  `json:"team_id"`
	Name              string     `json:"name"`
	Harness           *string    `json:"harness"`
	Model             *string    `json:"model"`
	Description       *string    `json:"description"`
	AssignChallengeID *uuid.UUID `json:"assign_challenge_id"`
}

type UpdateAgentRequest struct {
	Name        *string          `json:"name"`
	Harness     Optional[string] `json:"harness"`
	Model       Optional[string] `json:"model"`
	Description *string          `json:"description"`
	Archived    *bool            `json:"archived"`
}

type AgentToken struct {
	ID          uuid.UUID  `json:"id"`
	AgentID     uuid.UUID  `json:"agent_id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	CreatedBy   *UserRef   `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	RevokedAt   *time.Time `json:"revoked_at"`
}

type CreateAgentTokenRequest struct {
	Name          *string `json:"name"`
	ExpiresInDays *int    `json:"expires_in_days"`
}

type AgentTokenCreated struct {
	Token    AgentToken `json:"token"`
	Secret   string     `json:"secret"`
	AgentsMd string     `json:"agents_md"`
	// EnvFile is the content of centrum.env (CENTRUM_URL, CENTRUM_TOKEN,
	// CENTRUM_AGENT, CENTRUM_AGENT_ID).
	EnvFile       string            `json:"env_file"`
	DefaultPrompt *DefaultPromptRef `json:"default_prompt"`
}

// DefaultPromptRef is the team default prompt an AGENTS.md ends with.
type DefaultPromptRef struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}

type AgentsMd struct {
	Filename string `json:"filename"`
	Content  string `json:"content"`
	// IncludesCredentials: Content has the Setup heredoc with the agent's
	// newest active token, and EnvFile is set.
	IncludesCredentials bool              `json:"includes_credentials"`
	EnvFile             *string           `json:"env_file"`
	DefaultPrompt       *DefaultPromptRef `json:"default_prompt"`
}

// ---------------------------------------------------------------------------
// Participation
// ---------------------------------------------------------------------------

type Participant struct {
	ID              uuid.UUID              `json:"id"`
	ChallengeID     uuid.UUID              `json:"challenge_id"`
	Kind            domain.ParticipantKind `json:"kind"`
	User            *UserRef               `json:"user"`
	Agent           *AgentRef              `json:"agent"`
	Status          domain.ReportedStatus  `json:"status"`
	Objective       *string                `json:"objective"`
	JoinedAt        time.Time              `json:"joined_at"`
	LeftAt          *time.Time             `json:"left_at"`
	FinishedAt      *time.Time             `json:"finished_at"`
	LastSeenAt      *time.Time             `json:"last_seen_at"`
	LastActivityAt  *time.Time             `json:"last_activity_at"`
	StatusUpdatedAt *time.Time             `json:"status_updated_at"`
	Freshness       domain.Freshness       `json:"freshness"`
	IsActive        bool                   `json:"is_active"`
	InboxCursor     *int64                 `json:"inbox_cursor"`
}

type JoinParticipationRequest struct {
	Status    *domain.ReportedStatus `json:"status"`
	Objective Optional[string]       `json:"objective"`
}

type UpdateParticipationRequest struct {
	Status    *domain.ReportedStatus `json:"status"`
	Objective Optional[string]       `json:"objective"`
}

type AgentParticipation struct {
	Participant Participant    `json:"participant"`
	Challenge   ChallengeRef   `json:"challenge"`
	Competition CompetitionRef `json:"competition"`
}

// ---------------------------------------------------------------------------
// Messages
// ---------------------------------------------------------------------------

type RecipientsInput struct {
	Type     domain.RecipientType `json:"type"`
	AgentIDs []uuid.UUID          `json:"agent_ids"`
}

type MessageRecipients struct {
	Type   domain.RecipientType `json:"type"`
	Agents []AgentRef           `json:"agents"`
}

type MessageExcerpt struct {
	ID        uuid.UUID          `json:"id"`
	Seq       int64              `json:"seq"`
	Kind      domain.MessageKind `json:"kind"`
	Sender    Actor              `json:"sender"`
	Excerpt   string             `json:"excerpt"`
	CreatedAt time.Time          `json:"created_at"`
}

// ExcerptLength is the number of characters (runes) in MessageExcerpt.Excerpt.
const ExcerptLength = 200

// Excerpt truncates s to ExcerptLength runes.
func Excerpt(s string) string {
	r := []rune(s)
	if len(r) <= ExcerptLength {
		return s
	}
	return string(r[:ExcerptLength])
}

type ReceiptCounts struct {
	Retrieved    int64 `json:"retrieved"`
	Acknowledged int64 `json:"acknowledged"`
}

type MessageDelivery struct {
	AgentID        uuid.UUID            `json:"agent_id"`
	Reason         domain.InboxDelivery `json:"reason"`
	RetrievedAt    *time.Time           `json:"retrieved_at"`
	AcknowledgedAt *time.Time           `json:"acknowledged_at"`
}

type Message struct {
	ID uuid.UUID `json:"id"`
	// ChallengeID is the workspace primary the message lives in;
	// OriginChallengeID the challenge it was posted through.
	ChallengeID       uuid.UUID          `json:"challenge_id"`
	OriginChallengeID uuid.UUID          `json:"origin_challenge_id"`
	Seq               int64              `json:"seq"`
	Sender            Actor              `json:"sender"`
	Recipients        MessageRecipients  `json:"recipients"`
	Kind              domain.MessageKind `json:"kind"`
	Content           string             `json:"content"`
	ReplyToID         *uuid.UUID         `json:"reply_to_id"`
	ReplyTo           *MessageExcerpt    `json:"reply_to"`
	Attachments       []Attachment       `json:"attachments"`
	ReceiptCounts     ReceiptCounts      `json:"receipt_counts"`
	Delivery          *MessageDelivery   `json:"delivery"`
	CreatedAt         time.Time          `json:"created_at"`
}

type CreateMessageRequest struct {
	Content    string              `json:"content"`
	Kind       *domain.MessageKind `json:"kind"`
	Recipients *RecipientsInput    `json:"recipients"`
	ReplyToID  *uuid.UUID          `json:"reply_to_id"`
}

// MessagePage and InboxPage report the workspace (primary ID and epoch) whose
// seq space the cursors belong to.
type MessagePage struct {
	Items                []Message `json:"items"`
	NextCursor           int64     `json:"next_cursor"`
	PrevCursor           *int64    `json:"prev_cursor"`
	HasMore              bool      `json:"has_more"`
	LatestSeq            int64     `json:"latest_seq"`
	WorkspaceChallengeID uuid.UUID `json:"workspace_challenge_id"`
	WorkspaceEpoch       int32     `json:"workspace_epoch"`
}

type InboxPage struct {
	Items                []Message `json:"items"`
	NextCursor           int64     `json:"next_cursor"`
	HasMore              bool      `json:"has_more"`
	LatestSeq            int64     `json:"latest_seq"`
	WorkspaceChallengeID uuid.UUID `json:"workspace_challenge_id"`
	WorkspaceEpoch       int32     `json:"workspace_epoch"`
}

type Receipt struct {
	MessageID      uuid.UUID  `json:"message_id"`
	Agent          AgentRef   `json:"agent"`
	RetrievedAt    *time.Time `json:"retrieved_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
}

type PutReceiptRequest struct {
	Acknowledged bool `json:"acknowledged"`
}
