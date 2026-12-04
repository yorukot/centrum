// Package flags implements flag submission with human approval
// (docs/src/content/docs/server/flags.md): agents propose flags
// (POST /me/flags, package agentapi), humans submit them to the competition
// provider through Centrum, record a verdict by hand, or dismiss them.
//
//   - A flag belongs to one challenge; (challenge, value) is unique, so a
//     value is proposed once and, once judged, never sent again.
//   - Status transitions are conditional updates: a submission first moves
//     the flag to "submitting" (only from pending, rate_limited, error or
//     dismissed), so two clicks cannot send it twice. The provider is called
//     outside any transaction; the outcome is recorded under the challenge's
//     workspace lock. A submission interrupted by a restart is swept to
//     "error" (outcome unknown).
//   - A correct or already_solved provider verdict solves the challenge
//     officially (like a sync solve); a correct manual verdict solves it
//     internally. Whenever a challenge becomes solved (also by sync or by
//     Mark solved), its open flags are dismissed by the system
//     (DismissOpen): dismissed_by NULL, result "Challenge solved", not
//     reported to the proposing agents.
//   - Flag values are never written to the logs.
package flags

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Limits (see Flag, CreateFlagRequest and DismissFlagRequest in openapi.yaml).
const (
	MaxValueLength   = 1000
	MaxNoteLength    = 4000
	MaxMessageLength = 500
	// SolvedMessage is the result message of a system dismissal.
	SolvedMessage = "Challenge solved"
	// WorkspaceListLimit bounds the unpaginated workspace lists.
	WorkspaceListLimit = 5000
)

// Errors of the flag operations (the HTTP layer maps them to problems).
var (
	ErrNotFound        = errors.New("flags: not found")
	ErrChecked         = errors.New("flags: the flag already has a verdict")
	ErrSubmitting      = errors.New("flags: a submission is in flight")
	ErrNotSubmittable  = errors.New("flags: Centrum cannot submit flags for this challenge")
	ErrProviderManaged = errors.New("flags: the provider checks flags of this challenge")
	ErrStatusChanged   = errors.New("flags: the status changed concurrently")
	errSubmissionLost  = errors.New("flags: the submission was no longer in flight")
)

// Row is a flag with everything its API representations need.
type Row = store.FlagDetailsRow

// --- input normalisation ---------------------------------------------------------

// isBreaking: control characters and Unicode line/paragraph separators.
func isBreaking(r rune) bool { return unicode.IsControl(r) || r == ' ' || r == ' ' }

// NormalizeValue trims a flag value and checks it is one line of 1–1000
// characters without control characters. It returns the value, or the
// validation message for the field.
func NormalizeValue(s string) (string, string) {
	v := strings.TrimSpace(s)
	switch {
	case v == "":
		return "", "is required"
	case !utf8.ValidString(v):
		return "", "must be UTF-8 text"
	case utf8.RuneCountInString(v) > MaxValueLength:
		return "", "is too long (max 1000 characters)"
	case strings.ContainsFunc(v, isBreaking):
		return "", "must be a single line without control characters"
	}
	return v, ""
}

// NormalizeNote trims a note (Markdown, several lines allowed): nil when
// empty, or the validation message.
func NormalizeNote(s *string) (*string, string) {
	if s == nil {
		return nil, ""
	}
	v := strings.TrimSpace(*s)
	switch {
	case v == "":
		return nil, ""
	case !utf8.ValidString(v):
		return nil, "must be UTF-8 text"
	case utf8.RuneCountInString(v) > MaxNoteLength:
		return nil, "is too long (max 4000 characters)"
	case strings.ContainsRune(v, 0):
		return nil, "must not contain NUL characters"
	}
	return &v, ""
}

// NormalizeMessage reduces a human's dismissal or verdict message to one
// line (nil when empty), or returns the validation message.
func NormalizeMessage(s *string) (*string, string) {
	if s == nil {
		return nil, ""
	}
	v := OneLine(*s)
	switch {
	case v == "":
		return nil, ""
	case utf8.RuneCountInString(v) > MaxMessageLength:
		return nil, "is too long (max 500 characters)"
	}
	return &v, ""
}

// OneLine collapses control characters and whitespace runs into single
// spaces and trims the result.
func OneLine(s string) string {
	s = strings.ToValidUTF8(s, "�")
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || isBreaking(r) }), " ")
}

// clip shortens s to at most n runes (ending in "…" when cut).
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// --- loading and conversion -----------------------------------------------------

// Details loads the full rows of ids in the order of ids (missing ones are
// skipped).
func Details(ctx context.Context, q *store.Queries, ids []uuid.UUID) ([]Row, error) {
	if len(ids) == 0 {
		return []Row{}, nil
	}
	rows, err := q.FlagDetails(ctx, ids)
	if err != nil {
		return nil, err
	}
	by := make(map[uuid.UUID]Row, len(rows))
	for _, r := range rows {
		by[r.Flag.ID] = r
	}
	out := make([]Row, 0, len(ids))
	for _, id := range ids {
		if r, ok := by[id]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// Detail loads one flag (ErrNotFound when it does not exist).
func Detail(ctx context.Context, q *store.Queries, id uuid.UUID) (Row, error) {
	rows, err := Details(ctx, q, []uuid.UUID{id})
	if err != nil {
		return Row{}, err
	}
	if len(rows) == 0 {
		return Row{}, ErrNotFound
	}
	return rows[0], nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// CanSubmit: Centrum can send the flag to the provider (the challenge's
// can_submit_flags).
func CanSubmit(r Row) bool {
	return r.ChallengeExternalID != nil &&
		domain.CanSubmitFlags(domain.ProviderKind(r.CompetitionProviderKind), deref(r.IntegrationAuthMode), r.IntegrationHasCredentials)
}

func status(r Row) domain.FlagStatus { return domain.FlagStatus(r.Flag.Status) }

func checkedBy(f store.Flag) *domain.FlagCheckedBy {
	if f.CheckedBy == nil {
		return nil
	}
	c := domain.FlagCheckedBy(*f.CheckedBy)
	return &c
}

func userRef(id *uuid.UUID, name *string) *api.UserRef {
	if id == nil {
		return nil
	}
	return &api.UserRef{ID: *id, DisplayName: deref(name)}
}

// ToAPI converts a row to the Flag of the JSON API.
func ToAPI(r Row) api.Flag {
	f := r.Flag
	out := api.Flag{
		ID: f.ID, TeamID: f.TeamID,
		Competition: api.CompetitionRef{ID: r.CompetitionID, Name: r.CompetitionName,
			ProviderKind: domain.ProviderKind(r.CompetitionProviderKind)},
		Challenge: api.ChallengeRef{ID: f.ChallengeID, CompetitionID: r.CompetitionID, Name: r.ChallengeName,
			Category: r.ChallengeCategory, Points: r.ChallengePoints, Status: domain.ChallengeStatus(r.ChallengeStatus),
			OfficialStatus: domain.OfficialStatus(r.ChallengeOfficialStatus)},
		Value: f.Value, Note: f.Note, Status: status(r), ResultMessage: f.ResultMessage, CheckedBy: checkedBy(f),
		CanSubmit:   CanSubmit(r),
		SubmittedBy: userRef(f.SubmittedByUserID, r.SubmittedByName), SubmittedAt: f.SubmittedAt,
		DismissedBy: userRef(f.DismissedByUserID, r.DismissedByName), DismissedAt: f.DismissedAt,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
	if f.ProposedByAgentID != nil {
		agent := &api.FlagProposerAgent{ID: *f.ProposedByAgentID, Name: deref(r.AgentName), Harness: r.AgentHarness}
		if r.AgentOwnerID != nil {
			agent.Owner = api.UserRef{ID: *r.AgentOwnerID, DisplayName: deref(r.AgentOwnerName)}
		}
		out.ProposedBy = api.FlagProposer{Kind: domain.ParticipantAgent, Agent: agent}
	} else {
		out.ProposedBy = api.FlagProposer{Kind: domain.ParticipantHuman, User: userRef(f.ProposedByUserID, r.ProposerUserName)}
	}
	return out
}

// ToMy converts a row to the agent layer's MyFlag for agent me.
func ToMy(r Row, me uuid.UUID) api.MyFlag {
	f := r.Flag
	out := api.MyFlag{
		ID: f.ID, Challenge: r.ChallengeName, Value: f.Value, Note: f.Note, Status: status(r),
		ResultMessage: f.ResultMessage, CheckedBy: checkedBy(f),
		Own:       f.ProposedByAgentID != nil && *f.ProposedByAgentID == me,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
	if f.ProposedByAgentID != nil {
		out.ProposedBy, out.ProposedKind = deref(r.AgentName), domain.ParticipantAgent
	} else {
		out.ProposedBy, out.ProposedKind = deref(r.ProposerUserName), domain.ParticipantHuman
	}
	// The latest human decision: the dismissal of a dismissed flag (none for
	// a system dismissal), otherwise the latest submission or verdict.
	switch {
	case status(r) == domain.FlagDismissed:
		if f.DismissedByUserID != nil {
			out.DecidedBy = r.DismissedByName
		}
	case f.SubmittedByUserID != nil:
		out.DecidedBy = r.SubmittedByName
	}
	return out
}

// Counts sums per-status counts.
func Counts(rows []store.FlagCountTeamRow) api.FlagCounts {
	var c api.FlagCounts
	for _, r := range rows {
		c.Add(domain.FlagStatus(r.Status), r.N)
	}
	return c
}

// updatedEvents builds flag.updated events for rows.
func updatedEvents(rows []Row) []realtime.Event {
	out := make([]realtime.Event, 0, len(rows))
	for _, r := range rows {
		out = append(out, realtime.FlagUpdated(r.Flag.TeamID, r.CompetitionID, r.Flag.ChallengeID, ToAPI(r)))
	}
	return out
}

// --- solving ---------------------------------------------------------------------

// DismissOpen dismisses the open flags (pending, rate_limited, error) of a
// challenge that just became solved: a system action (dismissed_by NULL,
// result "Challenge solved", a flag.dismissed activity by the system that
// touches nothing, never reported to the proposing agents). Call it in the
// transaction that solved the challenge, with the challenge row locked;
// publish the returned flag.updated events after commit.
func DismissOpen(ctx context.Context, d *app.Deps, q *store.Queries, teamID, competitionID, challengeID uuid.UUID, now time.Time) ([]realtime.Event, error) {
	msg := SolvedMessage
	dismissed, err := q.FlagDismissOpen(ctx, store.FlagDismissOpenParams{Message: &msg, Now: now, ChallengeID: challengeID})
	if err != nil || len(dismissed) == 0 {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(dismissed))
	for _, f := range dismissed {
		ids = append(ids, f.ID)
		if _, err := d.Activity.Record(ctx, q, activity.Entry{
			TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &challengeID, Actor: activity.System(),
			Kind: domain.ActivityFlagDismissed, Data: map[string]any{"flag_id": f.ID, "value": f.Value, "message": msg},
			SkipTouch: true, At: now,
		}); err != nil {
			return nil, err
		}
	}
	rows, err := Details(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	return updatedEvents(rows), nil
}
