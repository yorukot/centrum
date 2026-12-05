// Wire types of the competitions domain (backend-competitions agent).

package api

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
)

// ---------------------------------------------------------------------------
// Competitions
// ---------------------------------------------------------------------------

type CompetitionRef struct {
	ID           uuid.UUID           `json:"id"`
	Name         string              `json:"name"`
	ProviderKind domain.ProviderKind `json:"provider_kind"`
}

type Competition struct {
	ID                   uuid.UUID             `json:"id"`
	TeamID               uuid.UUID             `json:"team_id"`
	Name                 string                `json:"name"`
	Description          string                `json:"description"`
	ProviderKind         domain.ProviderKind   `json:"provider_kind"`
	StartsAt             *time.Time            `json:"starts_at"`
	EndsAt               *time.Time            `json:"ends_at"`
	SyncEnabled          bool                  `json:"sync_enabled"`
	SyncIntervalSeconds  int32                 `json:"sync_interval_seconds"`
	LastSyncStartedAt    *time.Time            `json:"last_sync_started_at"`
	LastSyncFinishedAt   *time.Time            `json:"last_sync_finished_at"`
	LastSyncStatus       *domain.SyncRunStatus `json:"last_sync_status"`
	LastSyncError        *string               `json:"last_sync_error"`
	LastSuccessfulSyncAt *time.Time            `json:"last_successful_sync_at"`
	NextSyncAt           *time.Time            `json:"next_sync_at"`
	Score                *int32                `json:"score"`
	Rank                 *int32                `json:"rank"`
	ProviderMetadata     json.RawMessage       `json:"provider_metadata"`
	Integration          *Integration          `json:"integration"`
	// CanSubmitFlags: a CTFd integration with credentials (auth mode not none).
	CanSubmitFlags      bool       `json:"can_submit_flags"`
	ChallengeCount      int64      `json:"challenge_count"`
	OfficialSolvedCount int64      `json:"official_solved_count"`
	InternalSolvedCount int64      `json:"internal_solved_count"`
	CreatedBy           *UserRef   `json:"created_by"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
	ArchivedAt          *time.Time `json:"archived_at"`
}

type Integration struct {
	BaseURL        string                     `json:"base_url"`
	AuthMode       domain.IntegrationAuthMode `json:"auth_mode"`
	HasCredentials bool                       `json:"has_credentials"`
	Settings       IntegrationSettings        `json:"settings"`
	UpdatedAt      time.Time                  `json:"updated_at"`
}

// IntegrationSettings is stored as competition_integrations.settings (jsonb).
type IntegrationSettings struct {
	VerifyTLS *bool  `json:"verify_tls,omitempty"`
	UserMode  string `json:"user_mode,omitempty"` // auto | teams | users
}

// IntegrationCredentialsInput is write-only; it is encrypted with secret.Box.
type IntegrationCredentialsInput struct {
	Token         string `json:"token,omitempty"`
	SessionCookie string `json:"session_cookie,omitempty"`
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
}

type IntegrationInput struct {
	BaseURL     string                                `json:"base_url"`
	AuthMode    domain.IntegrationAuthMode            `json:"auth_mode"`
	Credentials Optional[IntegrationCredentialsInput] `json:"credentials"`
	Settings    *IntegrationSettings                  `json:"settings"`
}

type CreateCompetitionRequest struct {
	TeamID              uuid.UUID           `json:"team_id"`
	Name                string              `json:"name"`
	Description         *string             `json:"description"`
	ProviderKind        domain.ProviderKind `json:"provider_kind"`
	StartsAt            *time.Time          `json:"starts_at"`
	EndsAt              *time.Time          `json:"ends_at"`
	SyncEnabled         *bool               `json:"sync_enabled"`
	SyncIntervalSeconds *int32              `json:"sync_interval_seconds"`
	Integration         *IntegrationInput   `json:"integration"`
	Tunnel              *ServerTunnelInput  `json:"tunnel"`
}

type UpdateCompetitionRequest struct {
	Name                *string             `json:"name"`
	Description         *string             `json:"description"`
	StartsAt            Optional[time.Time] `json:"starts_at"`
	EndsAt              Optional[time.Time] `json:"ends_at"`
	SyncEnabled         *bool               `json:"sync_enabled"`
	SyncIntervalSeconds *int32              `json:"sync_interval_seconds"`
	Archived            *bool               `json:"archived"`
}

// SyncStats is stored as competition_sync_runs.stats (jsonb).
type SyncStats struct {
	ChallengesTotal    int   `json:"challenges_total"`
	ChallengesCreated  int   `json:"challenges_created"`
	ChallengesUpdated  int   `json:"challenges_updated"`
	ChallengesMissing  int   `json:"challenges_missing"`
	ChallengesRestored int   `json:"challenges_restored"`
	SolvesUpdated      int   `json:"solves_updated"`
	AttachmentsChanged int   `json:"attachments_changed"`
	DurationMS         int64 `json:"duration_ms"`
	// ChallengesLocked counts listed challenges whose prerequisites are not
	// met (skipped until unlocked).
	ChallengesLocked int `json:"challenges_locked"`
	// DetailErrors counts challenges whose detail request failed; their
	// description, connection info and files were kept.
	DetailErrors int `json:"detail_errors"`
	// Warnings are non-fatal problems of the run (at most 20).
	Warnings []string `json:"warnings,omitempty"`
}

type SyncRun struct {
	ID            uuid.UUID            `json:"id"`
	CompetitionID uuid.UUID            `json:"competition_id"`
	Trigger       domain.SyncTrigger   `json:"trigger"`
	Status        domain.SyncRunStatus `json:"status"`
	TriggeredBy   *UserRef             `json:"triggered_by"`
	StartedAt     time.Time            `json:"started_at"`
	FinishedAt    *time.Time           `json:"finished_at"`
	Error         *string              `json:"error"`
	Stats         SyncStats            `json:"stats"`
}

type SyncStatus struct {
	CompetitionID        uuid.UUID             `json:"competition_id"`
	ProviderKind         domain.ProviderKind   `json:"provider_kind"`
	SyncEnabled          bool                  `json:"sync_enabled"`
	SyncIntervalSeconds  int32                 `json:"sync_interval_seconds"`
	LastSyncStartedAt    *time.Time            `json:"last_sync_started_at"`
	LastSyncFinishedAt   *time.Time            `json:"last_sync_finished_at"`
	LastSyncStatus       *domain.SyncRunStatus `json:"last_sync_status"`
	LastSyncError        *string               `json:"last_sync_error"`
	LastSuccessfulSyncAt *time.Time            `json:"last_successful_sync_at"`
	NextSyncAt           *time.Time            `json:"next_sync_at"`
	CurrentRun           *SyncRun              `json:"current_run"`
	RecentRuns           []SyncRun             `json:"recent_runs"`
}

type CategoryStats struct {
	Name                string `json:"name"`
	ChallengeCount      int64  `json:"challenge_count"`
	OfficialSolvedCount int64  `json:"official_solved_count"`
	InternalSolvedCount int64  `json:"internal_solved_count"`
	ActiveAgentCount    int64  `json:"active_agent_count"`
	PointsTotal         int64  `json:"points_total"`
}

type ChallengeTotals struct {
	Challenges     int64 `json:"challenges"`
	Present        int64 `json:"present"`
	Missing        int64 `json:"missing"`
	OfficialSolved int64 `json:"official_solved"`
	InternalSolved int64 `json:"internal_solved"`
	Unsolved       int64 `json:"unsolved"`
}

// ProgressCounts counts present challenges by progress state.
type ProgressCounts struct {
	Done    int64 `json:"done"`
	Active  int64 `json:"active"`
	Stalled int64 `json:"stalled"`
	Idle    int64 `json:"idle"`
}

type CompetitionOverview struct {
	Competition            Competition        `json:"competition"`
	GeneratedAt            time.Time          `json:"generated_at"`
	Totals                 ChallengeTotals    `json:"totals"`
	Progress               ProgressCounts     `json:"progress"`
	Categories             []CategoryStats    `json:"categories"`
	ActiveAgentCount       int64              `json:"active_agent_count"`
	RecentlySeenAgentCount int64              `json:"recently_seen_agent_count"`
	ActiveHumanCount       int64              `json:"active_human_count"`
	Attention              []ChallengeSummary `json:"attention"`
	WorkingOn              []ChallengeSummary `json:"working_on"`
	Sync                   SyncStatus         `json:"sync"`
}

// ---------------------------------------------------------------------------
// Challenges
// ---------------------------------------------------------------------------

type ChallengeRef struct {
	ID             uuid.UUID              `json:"id"`
	CompetitionID  uuid.UUID              `json:"competition_id"`
	Name           string                 `json:"name"`
	Category       string                 `json:"category"`
	Points         int32                  `json:"points"`
	Status         domain.ChallengeStatus `json:"status"`
	OfficialStatus domain.OfficialStatus  `json:"official_status"`
}

type ChallengeSummary struct {
	ID               uuid.UUID               `json:"id"`
	CompetitionID    uuid.UUID               `json:"competition_id"`
	ExternalID       *string                 `json:"external_id"`
	Name             string                  `json:"name"`
	Category         string                  `json:"category"`
	Points           int32                   `json:"points"`
	Tags             []string                `json:"tags"`
	Status           domain.ChallengeStatus  `json:"status"`
	OfficialStatus   domain.OfficialStatus   `json:"official_status"`
	OfficialSolvedAt *time.Time              `json:"official_solved_at"`
	SolvedAt         *time.Time              `json:"solved_at"`
	ProviderPresence domain.ProviderPresence `json:"provider_presence"`
	IsLocal          bool                    `json:"is_local"`
	// Workspaces: the primary this challenge is merged into (nil when it is
	// its own workspace), COALESCE(merged_into_id, id), and how many
	// challenges are merged into this one. The collaboration values below
	// (last_*, participants, blockers, message_count) are the workspace's.
	MergedIntoID            *uuid.UUID      `json:"merged_into_id"`
	WorkspaceChallengeID    uuid.UUID       `json:"workspace_challenge_id"`
	MergedCount             int64           `json:"merged_count"`
	LastHumanUpdateAt       *time.Time      `json:"last_human_update_at"`
	LastAgentActivityAt     *time.Time      `json:"last_agent_activity_at"`
	LastFindingAt           *time.Time      `json:"last_finding_at"`
	LastFinding             *MessageExcerpt `json:"last_finding"`
	HumanParticipants       []UserRef       `json:"human_participants"`
	HumanParticipantCount   int64           `json:"human_participant_count"`
	AgentParticipantCount   int64           `json:"agent_participant_count"`
	ActiveAgentCount        int64           `json:"active_agent_count"`
	BlockedParticipantCount int64           `json:"blocked_participant_count"`
	OpenBlockerCount        int64           `json:"open_blocker_count"`
	MessageCount            int64           `json:"message_count"`
	// Progress (computed; the workspace's activity, the challenge's own solve).
	ProgressState      domain.ProgressState     `json:"progress_state"`
	LastProgressAt     *time.Time               `json:"last_progress_at"`
	Attention          []domain.AttentionReason `json:"attention"`
	AttachedAgentCount int64                    `json:"attached_agent_count"`
	CreatedAt          time.Time                `json:"created_at"`
	UpdatedAt          time.Time                `json:"updated_at"`
}

// Challenge is ChallengeSummary plus detail fields (JSON is flattened).
type Challenge struct {
	ChallengeSummary
	Description      string     `json:"description"`
	ConnectionInfo   string     `json:"connection_info"`
	MessageSeq       int64      `json:"message_seq"`
	SolvedBy         *UserRef   `json:"solved_by"`
	ProviderSyncedAt *time.Time `json:"provider_synced_at"`
	AttachmentCount  int64      `json:"attachment_count"`
	// CanSubmitFlags: the competition can submit flags and the challenge is
	// imported from the provider (not local).
	CanSubmitFlags bool           `json:"can_submit_flags"`
	Competition    CompetitionRef `json:"competition"`
	// MergedInto is the workspace primary of a merged challenge (nil
	// otherwise); MergedChallenges are the challenges merged into this one.
	MergedInto       *ChallengeRef  `json:"merged_into"`
	MergedChallenges []ChallengeRef `json:"merged_challenges"`
	// AssignedAgents are the (non-archived) agents assigned to the workspace.
	AssignedAgents []AgentRef `json:"assigned_agents"`
}

// MergeChallengeRequest is the body of POST /challenges/{challengeId}/merge.
type MergeChallengeRequest struct {
	IntoChallengeID uuid.UUID `json:"into_challenge_id"`
}

// ChallengeMergeData is the data of the challenge.merged and
// challenge.unmerged realtime events.
type ChallengeMergeData struct {
	PrimaryID    uuid.UUID   `json:"primary_id"`
	ChallengeIDs []uuid.UUID `json:"challenge_ids"`
}

type CreateChallengeRequest struct {
	Name           string                  `json:"name"`
	Category       string                  `json:"category"`
	Points         *int32                  `json:"points"`
	Description    *string                 `json:"description"`
	Tags           []string                `json:"tags"`
	ConnectionInfo *string                 `json:"connection_info"`
	Status         *domain.ChallengeStatus `json:"status"`
}

type UpdateChallengeRequest struct {
	Status         *domain.ChallengeStatus `json:"status"`
	Name           *string                 `json:"name"`
	Category       *string                 `json:"category"`
	Points         *int32                  `json:"points"`
	Description    *string                 `json:"description"`
	Tags           *[]string               `json:"tags"`
	ConnectionInfo *string                 `json:"connection_info"`
}

// ---------------------------------------------------------------------------
// Attachments
// ---------------------------------------------------------------------------

type Attachment struct {
	ID          uuid.UUID             `json:"id"`
	ChallengeID uuid.UUID             `json:"challenge_id"`
	Kind        domain.AttachmentKind `json:"kind"`
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Size        *int64                `json:"size"`
	ContentType *string               `json:"content_type"`
	SHA256      *string               `json:"sha256"`
	UploadedBy  Actor                 `json:"uploaded_by"`
	MessageID   *uuid.UUID            `json:"message_id"`
	DownloadURL string                `json:"download_url"`
	// FileNumber is the short number within the workspace (agents write F3).
	FileNumber *int64     `json:"file_number"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	RemovedAt  *time.Time `json:"removed_at"`
}

// AttachmentDownloadURL is the relative download URL of an attachment.
func AttachmentDownloadURL(id uuid.UUID) string {
	return "/api/v1/attachments/" + id.String() + "/download"
}
