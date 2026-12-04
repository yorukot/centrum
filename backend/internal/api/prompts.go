package api

import (
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Team prompt library (internal/prompt)
// ---------------------------------------------------------------------------

type PromptSummary struct {
	ID        uuid.UUID `json:"id"`
	TeamID    uuid.UUID `json:"team_id"`
	Title     string    `json:"title"`
	Excerpt   string    `json:"excerpt"`
	IsDefault bool      `json:"is_default"`
	CreatedBy *UserRef  `json:"created_by"`
	UpdatedBy *UserRef  `json:"updated_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Prompt struct {
	ID        uuid.UUID `json:"id"`
	TeamID    uuid.UUID `json:"team_id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	IsDefault bool      `json:"is_default"`
	CreatedBy *UserRef  `json:"created_by"`
	UpdatedBy *UserRef  `json:"updated_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type PromptList = List[PromptSummary]

type CreatePromptRequest struct {
	TeamID    uuid.UUID `json:"team_id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	IsDefault bool      `json:"is_default"`
}

type UpdatePromptRequest struct {
	Title     *string `json:"title"`
	Content   *string `json:"content"`
	IsDefault *bool   `json:"is_default"`
}

// PromptEventData is the data of the prompt.updated realtime event.
type PromptEventData struct {
	PromptID uuid.UUID `json:"prompt_id"`
}
