package api

import (
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/domain"
)

// ---------------------------------------------------------------------------
// Flags (human review and submission; package flag)
// ---------------------------------------------------------------------------

type Flag struct {
	ID            uuid.UUID             `json:"id"`
	TeamID        uuid.UUID             `json:"team_id"`
	Competition   CompetitionRef        `json:"competition"`
	Challenge     ChallengeRef          `json:"challenge"`
	Value         string                `json:"value"`
	Note          *string               `json:"note"`
	Status        domain.FlagStatus     `json:"status"`
	ResultMessage *string               `json:"result_message"`
	CheckedBy     *domain.FlagCheckedBy `json:"checked_by"`
	CanSubmit     bool                  `json:"can_submit"`
	ProposedBy    FlagProposer          `json:"proposed_by"`
	SubmittedBy   *UserRef              `json:"submitted_by"`
	SubmittedAt   *time.Time            `json:"submitted_at"`
	DismissedBy   *UserRef              `json:"dismissed_by"`
	DismissedAt   *time.Time            `json:"dismissed_at"`
	CreatedAt     time.Time             `json:"created_at"`
	UpdatedAt     time.Time             `json:"updated_at"`
}

// FlagProposer: exactly one of User/Agent is set, matching Kind.
type FlagProposer struct {
	Kind  domain.ParticipantKind `json:"kind"`
	User  *UserRef               `json:"user"`
	Agent *FlagProposerAgent     `json:"agent"`
}

type FlagProposerAgent struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Harness *string   `json:"harness"`
	Owner   UserRef   `json:"owner"`
}

// FlagCreated is the result of POST /challenges/{id}/flags.
type FlagCreated struct {
	Flag
	Duplicate bool `json:"duplicate"`
}

// FlagCounts are flags per status; Open = pending + rate_limited + error.
type FlagCounts struct {
	Pending       int64 `json:"pending"`
	Submitting    int64 `json:"submitting"`
	Correct       int64 `json:"correct"`
	Incorrect     int64 `json:"incorrect"`
	AlreadySolved int64 `json:"already_solved"`
	RateLimited   int64 `json:"rate_limited"`
	Error         int64 `json:"error"`
	Dismissed     int64 `json:"dismissed"`
	Open          int64 `json:"open"`
	Total         int64 `json:"total"`
}

// Add counts n flags of status s.
func (c *FlagCounts) Add(s domain.FlagStatus, n int64) {
	switch s {
	case domain.FlagPending:
		c.Pending += n
	case domain.FlagSubmitting:
		c.Submitting += n
	case domain.FlagCorrect:
		c.Correct += n
	case domain.FlagIncorrect:
		c.Incorrect += n
	case domain.FlagAlreadySolved:
		c.AlreadySolved += n
	case domain.FlagRateLimited:
		c.RateLimited += n
	case domain.FlagError:
		c.Error += n
	case domain.FlagDismissed:
		c.Dismissed += n
	}
	if s.Open() {
		c.Open += n
	}
	c.Total += n
}

type FlagList struct {
	Items      []Flag     `json:"items"`
	NextCursor *string    `json:"next_cursor"`
	Counts     FlagCounts `json:"counts"`
}

type CreateFlagRequest struct {
	Value  string  `json:"value"`
	Note   *string `json:"note"`
	Submit *bool   `json:"submit"`
}

type DismissFlagRequest struct {
	Message *string `json:"message"`
}

type FlagVerdictRequest struct {
	Verdict domain.FlagVerdict `json:"verdict"`
	Message *string            `json:"message"`
}

// FlagEventData is the data of flag.created / flag.updated.
type FlagEventData struct {
	Flag Flag `json:"flag"`
}
