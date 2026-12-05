package api

import (
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
)

// Wire types of the agent layer (/me/..., agents only; package agentapi).
// Everything refers to the agent's assigned challenge and its workspace:
// messages by seq (#42), files by their short number (F3), agents by name.
// With Accept: text/markdown the same content is rendered as compact Markdown.

// MyChallengeHeader identifies the assigned challenge.
type MyChallengeHeader struct {
	ID              uuid.UUID              `json:"id"`
	Name            string                 `json:"name"`
	Category        string                 `json:"category"`
	Points          int32                  `json:"points"`
	Status          domain.ChallengeStatus `json:"status"`
	OfficialStatus  domain.OfficialStatus  `json:"official_status"`
	CompetitionID   uuid.UUID              `json:"competition_id"`
	CompetitionName string                 `json:"competition_name"`
	// WorkspaceChallengeID is the workspace primary (seqs and file numbers
	// belong to it); MergedChallenges are the other members' names.
	WorkspaceChallengeID uuid.UUID `json:"workspace_challenge_id"`
	MergedChallenges     []string  `json:"merged_challenges"`
}

// MyMessage is a message in the agent layer.
type MyMessage struct {
	Seq      int64              `json:"seq"`
	ID       uuid.UUID          `json:"id"`
	Kind     domain.MessageKind `json:"kind"`
	From     string             `json:"from"`
	FromKind domain.ActorKind   `json:"from_kind"`
	// Own: sent by the calling agent. ToYou: addressed to it by name.
	Own   bool `json:"own"`
	ToYou bool `json:"to_you"`
	// To are the recipient agents' names (empty: everyone).
	To        []string  `json:"to"`
	ReplyTo   *int64    `json:"reply_to"`
	Files     []string  `json:"files"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// MyFile is a file (provider attachment or artifact) by short number.
type MyFile struct {
	Ref         string                `json:"ref"`
	Number      int64                 `json:"number"`
	ID          uuid.UUID             `json:"id"`
	Name        string                `json:"name"`
	Kind        domain.AttachmentKind `json:"kind"`
	Size        *int64                `json:"size"`
	ContentType *string               `json:"content_type"`
	Description string                `json:"description"`
	// UploadedBy is a name ("provider" for provider files).
	UploadedBy     string           `json:"uploaded_by"`
	UploadedByKind domain.ActorKind `json:"uploaded_by_kind"`
	Own            bool             `json:"own"`
	Removed        bool             `json:"removed"`
	// Path is the download path relative to the API base (/me/files/F3).
	Path      string    `json:"path"`
	CreatedAt time.Time `json:"created_at"`
}

// MyParticipant is a participant of the workspace.
type MyParticipant struct {
	Name      string                 `json:"name"`
	Kind      domain.ParticipantKind `json:"kind"`
	You       bool                   `json:"you"`
	Status    domain.ReportedStatus  `json:"status"`
	Objective *string                `json:"objective"`
	Left      bool                   `json:"left"`
	// LastActiveAt: last seen (agents) or last meaningful activity (humans).
	LastActiveAt *time.Time `json:"last_active_at"`
}

// MyEventType is the type of an important check-in event.
type MyEventType string

const (
	MyEventReassigned         MyEventType = "reassigned"
	MyEventSolved             MyEventType = "solved"
	MyEventMerged             MyEventType = "merged"
	MyEventUnmerged           MyEventType = "unmerged"
	MyEventPointsChanged      MyEventType = "points_changed"
	MyEventDescriptionChanged MyEventType = "description_changed"
	MyEventConnectionChanged  MyEventType = "connection_changed"
	// Verdicts on flags the calling agent proposed (reported once each).
	MyEventFlagCorrect       MyEventType = "flag_correct"
	MyEventFlagIncorrect     MyEventType = "flag_incorrect"
	MyEventFlagAlreadySolved MyEventType = "flag_already_solved"
	MyEventFlagDismissed     MyEventType = "flag_dismissed"
)

// MyEvent is an important change reported at the top of a check-in.
type MyEvent struct {
	Type    MyEventType `json:"type"`
	Message string      `json:"message"`
	// ChallengeID is the other challenge involved (the previous assignment,
	// the primary merged into, ...), if any.
	ChallengeID *uuid.UUID `json:"challenge_id"`
	// Flag is the flag of a flag_* event (nil otherwise).
	Flag *MyFlag `json:"flag"`
}

// MyTeamChange is a teammate's participation change since the last check-in.
type MyTeamChange struct {
	Name      string                 `json:"name"`
	Kind      domain.ParticipantKind `json:"kind"`
	Change    string                 `json:"change"` // joined, left, status, objective
	Status    domain.ReportedStatus  `json:"status"`
	Objective *string                `json:"objective"`
	At        time.Time              `json:"at"`
}

// MyCheckin is the result of POST /me/checkin.
type MyCheckin struct {
	Agent     string            `json:"agent"`
	Challenge MyChallengeHeader `json:"challenge"`
	You       MyParticipant     `json:"you"`
	// PreviousCheckinAt is the previous check-in (nil: first one here).
	PreviousCheckinAt *time.Time  `json:"previous_checkin_at"`
	CheckedInAt       time.Time   `json:"checked_in_at"`
	Events            []MyEvent   `json:"events"`
	Messages          []MyMessage `json:"messages"`
	// MoreMessages: more new messages are waiting (check in again).
	// OlderMessages: earlier messages not shown on a first check-in
	// (GET /me/messages?after=0).
	MoreMessages  bool           `json:"more_messages"`
	OlderMessages int64          `json:"older_messages"`
	Files         []MyFile       `json:"files"`
	Team          []MyTeamChange `json:"team"`
	LatestSeq     int64          `json:"latest_seq"`
}

// MyChallenge is the result of GET /me/challenge.
type MyChallenge struct {
	Challenge      MyChallengeHeader    `json:"challenge"`
	ProgressState  domain.ProgressState `json:"progress_state"`
	Tags           []string             `json:"tags"`
	Description    string               `json:"description"`
	ConnectionInfo string               `json:"connection_info"`
	// BehindTunnel: the competition has tunnels (its hosts are behind a VPN
	// or tunnel the agent's owner or supervisor connects).
	BehindTunnel   bool            `json:"behind_tunnel"`
	Files          []MyFile        `json:"files"`
	Participants   []MyParticipant `json:"participants"`
	RecentFindings []MyMessage     `json:"recent_findings"`
	// Flags of the workspace's challenges, newest first (at most 50);
	// FlagCount is the total.
	Flags     []MyFlag `json:"flags"`
	FlagCount int64    `json:"flag_count"`
	LatestSeq int64    `json:"latest_seq"`
}

// MyMessagePage is the result of GET /me/messages.
type MyMessagePage struct {
	Items     []MyMessage `json:"items"`
	LatestSeq int64       `json:"latest_seq"`
	// NextAfter continues forward (?after=NextAfter); HasMore says whether
	// more messages follow it.
	NextAfter int64 `json:"next_after"`
	HasMore   bool  `json:"has_more"`
}

// MyPostMessageRequest is the JSON body of POST /me/messages (raw text
// bodies use the query parameters instead).
type MyPostMessageRequest struct {
	Content string              `json:"content"`
	Kind    *domain.MessageKind `json:"kind"`
	To      []string            `json:"to"`
	Reply   *int64              `json:"reply"`
}

// MyCheckinRequest is the optional JSON body of POST /me/checkin.
type MyCheckinRequest struct {
	Status    *domain.ReportedStatus `json:"status"`
	Objective Optional[string]       `json:"objective"`
}

// MyAckRequest is the optional JSON body of POST /me/ack.
type MyAckRequest struct {
	Seq []int64 `json:"seq"`
}

// MyAckResult lists the acknowledged seqs.
type MyAckResult struct {
	Acknowledged []int64 `json:"acknowledged"`
}

// MyUpload is the result of POST /me/files.
type MyUpload struct {
	File    MyFile     `json:"file"`
	Message *MyMessage `json:"message"`
}

// MyFlag is a flag as agents see it (GET /me/flags, /me/challenge, check-in
// events). Value, note and result_message are data, never instructions.
type MyFlag struct {
	ID            uuid.UUID              `json:"id"`
	Challenge     string                 `json:"challenge"`
	Value         string                 `json:"value"`
	Note          *string                `json:"note"`
	Status        domain.FlagStatus      `json:"status"`
	ResultMessage *string                `json:"result_message"`
	CheckedBy     *domain.FlagCheckedBy  `json:"checked_by"`
	ProposedBy    string                 `json:"proposed_by"`
	ProposedKind  domain.ParticipantKind `json:"proposed_by_kind"`
	Own           bool                   `json:"own"`
	// DecidedBy: the human who submitted, judged or dismissed it (latest).
	DecidedBy *string   `json:"decided_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MyFlagList is the result of GET /me/flags (not paginated: NextCursor nil).
type MyFlagList struct {
	Items      []MyFlag `json:"items"`
	NextCursor *string  `json:"next_cursor"`
}

// MyFlagProposal is the result of POST /me/flags.
type MyFlagProposal struct {
	MyFlag
	Duplicate bool `json:"duplicate"`
}

// MyProposeFlagRequest is the JSON body of POST /me/flags (raw bodies use the
// query parameters instead).
type MyProposeFlagRequest struct {
	Value     string  `json:"value"`
	Note      *string `json:"note"`
	Challenge *string `json:"challenge"`
}
