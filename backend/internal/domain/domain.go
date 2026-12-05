// Package domain holds the domain enums shared by every package (mirroring the
// enums in openapi.yaml and the CHECK constraints in the migrations) plus tiny
// pure helpers such as freshness computation. It imports nothing from Centrum.
//
// sqlc returns enum columns as plain strings; convert with e.g.
// domain.ChallengeStatus(row.Status).
package domain

import "time"

// TeamRole is a member's role in a team.
type TeamRole string

const (
	RoleOwner  TeamRole = "owner"
	RoleAdmin  TeamRole = "admin"
	RoleMember TeamRole = "member"
)

func (r TeamRole) rank() int {
	switch r {
	case RoleOwner:
		return 3
	case RoleAdmin:
		return 2
	case RoleMember:
		return 1
	}
	return 0
}

// Valid reports whether r is a known role.
func (r TeamRole) Valid() bool { return r.rank() > 0 }

// AtLeast reports whether r is min or a more privileged role.
func (r TeamRole) AtLeast(min TeamRole) bool { return r.Valid() && r.rank() >= min.rank() }

// ProviderKind identifies a competition provider adapter.
type ProviderKind string

const (
	ProviderCTFd   ProviderKind = "ctfd"
	ProviderManual ProviderKind = "manual"
)

func (k ProviderKind) Valid() bool { return k == ProviderCTFd || k == ProviderManual }

// TunnelKind names a tunnel's protocol; package tunnel has a driver for each
// (docs/src/content/docs/server/tunnels.md).
type TunnelKind string

const (
	TunnelWireGuard TunnelKind = "wireguard"
	TunnelOpenVPN   TunnelKind = "openvpn"
	TunnelSSH       TunnelKind = "ssh"
	TunnelSOCKS5    TunnelKind = "socks5"
	TunnelHTTP      TunnelKind = "http"
)

// IntegrationAuthMode is how Centrum authenticates to the provider.
type IntegrationAuthMode string

const (
	AuthModeNone    IntegrationAuthMode = "none"
	AuthModeToken   IntegrationAuthMode = "token"
	AuthModeSession IntegrationAuthMode = "session"
	// AuthModePassword logs in with the participant's username and password
	// (best effort: form login, then the session cookie).
	AuthModePassword IntegrationAuthMode = "password"
)

func (m IntegrationAuthMode) Valid() bool {
	return m == AuthModeNone || m == AuthModeToken || m == AuthModeSession || m == AuthModePassword
}

// ChallengeStatus is the internal (Centrum-owned) solve status. Progress is
// not a status: it is computed from activity (ProgressState).
type ChallengeStatus string

const (
	ChallengeUnsolved ChallengeStatus = "unsolved"
	ChallengeSolved   ChallengeStatus = "solved"
)

func (s ChallengeStatus) Valid() bool {
	return s == ChallengeUnsolved || s == ChallengeSolved
}

// ProgressState is the server-computed progress of a challenge, never stored:
// see the challenge list query and (docs/src/content/docs/server/progress.md,
// "The progress state").
type ProgressState string

const (
	ProgressDone    ProgressState = "done"
	ProgressActive  ProgressState = "active"
	ProgressStalled ProgressState = "stalled"
	ProgressIdle    ProgressState = "idle"
)

func (s ProgressState) Valid() bool {
	return s == ProgressDone || s == ProgressActive || s == ProgressStalled || s == ProgressIdle
}

// AttentionReason says why a challenge needs a human's attention.
type AttentionReason string

const (
	AttentionStalled            AttentionReason = "stalled"
	AttentionBlocked            AttentionReason = "blocked"
	AttentionUnansweredRequest  AttentionReason = "unanswered_request"
	AttentionAssignedNotStarted AttentionReason = "assigned_not_started"
	// AttentionFlagPending: a flag of the workspace waits for a human (open).
	AttentionFlagPending AttentionReason = "flag_pending"
)

// Weight orders attention reasons by urgency (sorting by attention).
func (r AttentionReason) Weight() int {
	switch r {
	case AttentionFlagPending:
		return 16
	case AttentionBlocked:
		return 8
	case AttentionUnansweredRequest:
		return 4
	case AttentionAssignedNotStarted:
		return 2
	case AttentionStalled:
		return 1
	}
	return 0
}

// OfficialStatus is the provider-confirmed solve status.
type OfficialStatus string

const (
	OfficialUnknown  OfficialStatus = "unknown"
	OfficialUnsolved OfficialStatus = "unsolved"
	OfficialSolved   OfficialStatus = "solved"
)

func (s OfficialStatus) Valid() bool {
	return s == OfficialUnknown || s == OfficialUnsolved || s == OfficialSolved
}

// ProviderPresence tells whether the provider still lists a challenge.
type ProviderPresence string

const (
	PresencePresent ProviderPresence = "present"
	PresenceMissing ProviderPresence = "missing"
)

// ParticipantKind distinguishes human and agent participants.
type ParticipantKind string

const (
	ParticipantHuman ParticipantKind = "human"
	ParticipantAgent ParticipantKind = "agent"
)

func (k ParticipantKind) Valid() bool { return k == ParticipantHuman || k == ParticipantAgent }

// ReportedStatus is the status a participant reports about itself (never verified).
type ReportedStatus string

const (
	StatusWorking  ReportedStatus = "working"
	StatusIdle     ReportedStatus = "idle"
	StatusBlocked  ReportedStatus = "blocked"
	StatusFinished ReportedStatus = "finished"
)

func (s ReportedStatus) Valid() bool {
	return s == StatusWorking || s == StatusIdle || s == StatusBlocked || s == StatusFinished
}

// Freshness is computed at read time from last_seen_at; it is never stored.
type Freshness string

const (
	FreshnessRecent  Freshness = "recent"
	FreshnessStale   Freshness = "stale"
	FreshnessUnknown Freshness = "unknown"
)

// ComputeFreshness returns recent when lastSeen is within staleAfter of now,
// stale when older, and unknown when lastSeen is nil.
func ComputeFreshness(lastSeen *time.Time, now time.Time, staleAfter time.Duration) Freshness {
	if lastSeen == nil {
		return FreshnessUnknown
	}
	if now.Sub(*lastSeen) <= staleAfter {
		return FreshnessRecent
	}
	return FreshnessStale
}

// IsActiveParticipant implements "active" = current participant (not left),
// reporting working, with recent freshness.
func IsActiveParticipant(status ReportedStatus, leftAt *time.Time, f Freshness) bool {
	return leftAt == nil && status == StatusWorking && f == FreshnessRecent
}

// AgentKind: a worker works on challenges; a supervisor launches and
// watches workers on its user's machine and is never assigned
// (docs/src/content/docs/agents/supervisor.md).
type AgentKind string

const (
	AgentWorker     AgentKind = "worker"
	AgentSupervisor AgentKind = "supervisor"
)

// PanesPerWindow is the most workers the helper puts in one tmux window; a
// challenge with more of a supervisor's workers gets more windows. The
// server only reports it (Fleet.max_workers_per_window).
const PanesPerWindow = 8

// MaxWorkersPerSupervisor caps a supervisor's active workers when workers
// are added (422 fleet-full): a supervisor that adds workers in a loop
// cannot start more processes than this on its user's machine.
const MaxWorkersPerSupervisor = 50

// HealthState is a worker's process as its supervisor reports it.
type HealthState string

const (
	HealthStarting HealthState = "starting"
	HealthRunning  HealthState = "running"
	HealthWaiting  HealthState = "waiting"
	HealthStuck    HealthState = "stuck"
	HealthCrashed  HealthState = "crashed"
	HealthStopped  HealthState = "stopped"
)

func (s HealthState) Valid() bool {
	switch s {
	case HealthStarting, HealthRunning, HealthWaiting, HealthStuck, HealthCrashed, HealthStopped:
		return true
	}
	return false
}

// MessageKind is the lightweight message category.
type MessageKind string

const (
	MessageDiscussion MessageKind = "discussion"
	MessageFinding    MessageKind = "finding"
	MessageProgress   MessageKind = "progress"
	MessageBlocker    MessageKind = "blocker"
	MessageRequest    MessageKind = "request"
)

func (k MessageKind) Valid() bool {
	switch k {
	case MessageDiscussion, MessageFinding, MessageProgress, MessageBlocker, MessageRequest:
		return true
	}
	return false
}

// RecipientType controls delivery (never confidentiality).
type RecipientType string

const (
	RecipientsAll    RecipientType = "all"
	RecipientsAgents RecipientType = "agents"
)

func (t RecipientType) Valid() bool { return t == RecipientsAll || t == RecipientsAgents }

// ActorKind identifies who performed an activity or sent a message.
type ActorKind string

const (
	ActorHuman  ActorKind = "human"
	ActorAgent  ActorKind = "agent"
	ActorSystem ActorKind = "system"
)

// AttachmentKind distinguishes provider files from artifacts uploaded in Centrum.
type AttachmentKind string

const (
	AttachmentProvider AttachmentKind = "provider"
	AttachmentArtifact AttachmentKind = "artifact"
)

func (k AttachmentKind) Valid() bool { return k == AttachmentProvider || k == AttachmentArtifact }

// SyncRunStatus is the state of a competition synchronisation run.
type SyncRunStatus string

const (
	SyncRunning   SyncRunStatus = "running"
	SyncSucceeded SyncRunStatus = "succeeded"
	SyncFailed    SyncRunStatus = "failed"
)

// SyncTrigger says why a synchronisation run started.
type SyncTrigger string

const (
	SyncTriggerInitial   SyncTrigger = "initial"
	SyncTriggerScheduled SyncTrigger = "scheduled"
	SyncTriggerManual    SyncTrigger = "manual"
)

// InboxDelivery says why a message is in an agent's inbox.
type InboxDelivery string

const (
	DeliveryBroadcast InboxDelivery = "broadcast"
	DeliveryDirect    InboxDelivery = "direct"
	DeliveryOwn       InboxDelivery = "own"
)

// ActivityKind is the kind of an activities row. Keep in sync with the
// ActivityKind enum (and its data documentation) in openapi.yaml.
type ActivityKind string

const (
	ActivityChallengeCreated               ActivityKind = "challenge.created"
	ActivityChallengeUpdated               ActivityKind = "challenge.updated"
	ActivityChallengeStatusChanged         ActivityKind = "challenge.status_changed"
	ActivityChallengeOfficialSolved        ActivityKind = "challenge.official_solved"
	ActivityChallengePointsChanged         ActivityKind = "challenge.points_changed"
	ActivityChallengeDescriptionChanged    ActivityKind = "challenge.description_changed"
	ActivityChallengeConnectionInfoChanged ActivityKind = "challenge.connection_info_changed"
	ActivityChallengeAttachmentsChanged    ActivityKind = "challenge.attachments_changed"
	ActivityChallengeMissing               ActivityKind = "challenge.missing"
	ActivityChallengeRestored              ActivityKind = "challenge.restored"
	ActivityParticipationJoined            ActivityKind = "participation.joined"
	ActivityParticipationLeft              ActivityKind = "participation.left"
	ActivityParticipationStatusChanged     ActivityKind = "participation.status_changed"
	ActivityParticipationObjectiveChanged  ActivityKind = "participation.objective_changed"
	ActivityAttachmentUploaded             ActivityKind = "attachment.uploaded"
	ActivityChallengeMerged                ActivityKind = "challenge.merged"
	ActivityChallengeUnmerged              ActivityKind = "challenge.unmerged"
	ActivityAgentAssigned                  ActivityKind = "agent.assigned"
	ActivityAgentUnassigned                ActivityKind = "agent.unassigned"
	ActivityFlagProposed                   ActivityKind = "flag.proposed"
	ActivityFlagSubmitted                  ActivityKind = "flag.submitted"
	ActivityFlagDismissed                  ActivityKind = "flag.dismissed"
)

var activityKinds = map[ActivityKind]bool{
	ActivityChallengeCreated: true, ActivityChallengeUpdated: true, ActivityChallengeStatusChanged: true,
	ActivityChallengeOfficialSolved: true, ActivityChallengePointsChanged: true,
	ActivityChallengeDescriptionChanged: true, ActivityChallengeConnectionInfoChanged: true,
	ActivityChallengeAttachmentsChanged: true, ActivityChallengeMissing: true, ActivityChallengeRestored: true,
	ActivityParticipationJoined: true, ActivityParticipationLeft: true,
	ActivityParticipationStatusChanged: true, ActivityParticipationObjectiveChanged: true,
	ActivityAttachmentUploaded: true, ActivityChallengeMerged: true, ActivityChallengeUnmerged: true,
	ActivityAgentAssigned: true, ActivityAgentUnassigned: true,
	ActivityFlagProposed: true, ActivityFlagSubmitted: true, ActivityFlagDismissed: true,
}

func (k ActivityKind) Valid() bool { return activityKinds[k] }

// Progress reports whether an activity of this kind is meaningful progress
// (bumps challenges.last_progress_at): an artifact upload, a participation
// join or status/objective change, an assignment change, a flag proposal,
// submission or dismissal. Messages count too (activity.Touch.Progress).
// Leaving, sync events, status changes and merges do not.
func (k ActivityKind) Progress() bool {
	switch k {
	case ActivityAttachmentUploaded, ActivityParticipationJoined, ActivityParticipationStatusChanged,
		ActivityParticipationObjectiveChanged, ActivityAgentAssigned, ActivityAgentUnassigned,
		ActivityFlagProposed, ActivityFlagSubmitted, ActivityFlagDismissed:
		return true
	}
	return false
}

// FlagStatus is the lifecycle state of a flag (flags.status).
type FlagStatus string

const (
	FlagPending       FlagStatus = "pending"
	FlagSubmitting    FlagStatus = "submitting"
	FlagCorrect       FlagStatus = "correct"
	FlagIncorrect     FlagStatus = "incorrect"
	FlagAlreadySolved FlagStatus = "already_solved"
	FlagRateLimited   FlagStatus = "rate_limited"
	FlagError         FlagStatus = "error"
	FlagDismissed     FlagStatus = "dismissed"
)

// FlagStatuses lists every status in the contract's order.
var FlagStatuses = []FlagStatus{FlagPending, FlagSubmitting, FlagCorrect, FlagIncorrect, FlagAlreadySolved,
	FlagRateLimited, FlagError, FlagDismissed}

func (s FlagStatus) Valid() bool {
	for _, x := range FlagStatuses {
		if s == x {
			return true
		}
	}
	return false
}

// Checked: a final verdict; the value is never sent again.
func (s FlagStatus) Checked() bool {
	return s == FlagCorrect || s == FlagIncorrect || s == FlagAlreadySolved
}

// Open: waiting for a human (raises the flag_pending attention reason).
func (s FlagStatus) Open() bool { return s == FlagPending || s == FlagRateLimited || s == FlagError }

// Submittable: a submission (or manual verdict) may start from this status.
func (s FlagStatus) Submittable() bool { return s.Open() || s == FlagDismissed }

// Solves: the verdict means the team has solved the challenge.
func (s FlagStatus) Solves() bool { return s == FlagCorrect || s == FlagAlreadySolved }

// FlagCheckedBy says how a flag's verdict was reached.
type FlagCheckedBy string

const (
	FlagCheckedByProvider FlagCheckedBy = "provider"
	FlagCheckedByManual   FlagCheckedBy = "manual"
)

// FlagVerdict is a verdict a human records by hand.
type FlagVerdict string

const (
	FlagVerdictCorrect   FlagVerdict = "correct"
	FlagVerdictIncorrect FlagVerdict = "incorrect"
)

func (v FlagVerdict) Valid() bool { return v == FlagVerdictCorrect || v == FlagVerdictIncorrect }

// CanSubmitFlags reports whether Centrum can send flags to a competition's
// provider: a CTFd integration with credentials and an auth mode other than
// none (authMode "" means no integration). A challenge also needs an
// external ID (local challenges never submit).
func CanSubmitFlags(kind ProviderKind, authMode string, hasCredentials bool) bool {
	return kind == ProviderCTFd && authMode != "" && authMode != string(AuthModeNone) && hasCredentials
}
