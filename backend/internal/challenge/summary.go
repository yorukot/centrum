package challenge

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Filter selects challenge list rows (SQL-side filters).
type Filter struct {
	ChallengeID    *uuid.UUID
	Category       *string
	Status         *domain.ChallengeStatus
	OfficialStatus *domain.OfficialStatus
	Presence       *domain.ProviderPresence
	IncludeMissing bool
	Q              *string
	// ProgressStates keeps rows in one of these states (empty: all).
	ProgressStates []domain.ProgressState
	// NeedsAttention keeps rows with (true) or without (false) attention reasons.
	NeedsAttention *bool
}

// Times are the cutoffs a list is evaluated at (freshness and progress state).
type Times struct {
	SeenAfter     time.Time // now - CENTRUM_STALE_AFTER (agent freshness)
	StallBefore   time.Time // now - CENTRUM_STALL_AFTER (active vs stalled/idle)
	RequestBefore time.Time // now - CENTRUM_UNANSWERED_REQUEST_AFTER
}

// TimesAt returns the cutoffs at now.
func TimesAt(cfg config.Config, now time.Time) Times {
	return Times{
		SeenAfter:     now.Add(-cfg.StaleAfter),
		StallBefore:   now.Add(-cfg.StallAfter),
		RequestBefore: now.Add(-cfg.UnansweredRequestAfter),
	}
}

// Row is a list row. For a merged challenge the collaboration values (and
// progress, apart from "done") are its workspace primary's.
type Row struct {
	api.ChallengeSummary
}

// Solved reports whether the challenge is solved internally or officially.
func (r Row) Solved() bool { return r.ProgressState == domain.ProgressDone }

// AttentionScore orders rows by urgency: the most urgent reason dominates,
// then the number of reasons (0 without reasons).
func (r Row) AttentionScore() int {
	score := 0
	for _, a := range r.Attention {
		score += a.Weight()
	}
	return score
}

// LastActivity is the most recent of the activity timestamps (ordering).
func (r Row) LastActivity() time.Time {
	t := r.UpdatedAt
	for _, p := range []*time.Time{r.LastHumanUpdateAt, r.LastAgentActivityAt, r.LastFindingAt} {
		if p != nil && p.After(t) {
			t = *p
		}
	}
	return t
}

func strPtr[T ~string](v *T) *string {
	if v == nil {
		return nil
	}
	s := string(*v)
	return &s
}

// LoadSummaries returns the list rows of a competition evaluated at t.
func LoadSummaries(ctx context.Context, q *store.Queries, competitionID uuid.UUID, f Filter, t Times) ([]Row, error) {
	var states []string
	for _, s := range f.ProgressStates {
		states = append(states, string(s))
	}
	rows, err := q.ChallengeListSummaries(ctx, store.ChallengeListSummariesParams{
		SeenAfter:        t.SeenAfter,
		RequestBefore:    t.RequestBefore,
		StallBefore:      t.StallBefore,
		ProgressStates:   states,
		NeedsAttention:   f.NeedsAttention,
		CompetitionID:    competitionID,
		ChallengeID:      f.ChallengeID,
		Category:         f.Category,
		Status:           strPtr(f.Status),
		OfficialStatus:   strPtr(f.OfficialStatus),
		ProviderPresence: strPtr(f.Presence),
		IncludeMissing:   f.IncludeMissing,
		Q:                f.Q,
	})
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	// Participants and findings live on workspace primaries; a single-row load
	// narrows the side queries to that row's workspace.
	var wsFilter *uuid.UUID
	if f.ChallengeID != nil {
		wsFilter = &rows[0].WorkspaceID
	}
	humans, err := q.ChallengeListHumanParticipants(ctx, store.ChallengeListHumanParticipantsParams{
		CompetitionID: competitionID, WorkspaceID: wsFilter,
	})
	if err != nil {
		return nil, err
	}
	humansBy := map[uuid.UUID][]api.UserRef{}
	for _, h := range humans {
		humansBy[h.ChallengeID] = append(humansBy[h.ChallengeID], api.UserRef{ID: h.UserID, DisplayName: h.DisplayName})
	}
	findings, err := q.ChallengeListLastFindings(ctx, store.ChallengeListLastFindingsParams{
		CompetitionID: competitionID, WorkspaceID: wsFilter,
	})
	if err != nil {
		return nil, err
	}
	findingBy := make(map[uuid.UUID]*api.MessageExcerpt, len(findings))
	for _, m := range findings {
		findingBy[m.ChallengeID] = &api.MessageExcerpt{
			ID:   m.ID,
			Seq:  m.Seq,
			Kind: domain.MessageKind(m.Kind),
			Sender: api.ActorFromColumns(m.SenderKind, m.SenderUserID, m.SenderUserName,
				m.SenderAgentID, m.SenderAgentName, m.SenderAgentOwnerID, m.SenderAgentOwnerName),
			Excerpt:   m.Excerpt,
			CreatedAt: m.CreatedAt,
		}
	}
	for _, r := range rows {
		attention := make([]domain.AttentionReason, 0, len(r.Attention))
		for _, a := range r.Attention {
			attention = append(attention, domain.AttentionReason(a))
		}
		out = append(out, Row{
			ChallengeSummary: api.ChallengeSummary{
				ID:                      r.ID,
				CompetitionID:           r.CompetitionID,
				ExternalID:              r.ExternalID,
				Name:                    r.Name,
				Category:                r.Category,
				Points:                  r.Points,
				Tags:                    api.NonNil(r.Tags),
				Status:                  domain.ChallengeStatus(r.Status),
				OfficialStatus:          domain.OfficialStatus(r.OfficialStatus),
				OfficialSolvedAt:        r.OfficialSolvedAt,
				SolvedAt:                r.SolvedAt,
				ProviderPresence:        domain.ProviderPresence(r.ProviderPresence),
				IsLocal:                 r.ExternalID == nil,
				MergedIntoID:            r.MergedIntoID,
				WorkspaceChallengeID:    r.WorkspaceID,
				MergedCount:             r.MergedCount,
				LastHumanUpdateAt:       r.LastHumanUpdateAt,
				LastAgentActivityAt:     r.LastAgentActivityAt,
				LastFindingAt:           r.LastFindingAt,
				LastFinding:             findingBy[r.WorkspaceID],
				HumanParticipants:       api.NonNil(humansBy[r.WorkspaceID]),
				HumanParticipantCount:   r.HumanParticipantCount,
				AgentParticipantCount:   r.AgentParticipantCount,
				ActiveAgentCount:        r.ActiveAgentCount,
				BlockedParticipantCount: r.BlockedParticipantCount,
				OpenBlockerCount:        r.OpenBlockerCount,
				MessageCount:            r.MessageSeq, // the workspace's seq: gap-free and per workspace
				ProgressState:           domain.ProgressState(r.ProgressState),
				LastProgressAt:          r.LastProgressAt,
				Attention:               attention,
				AttachedAgentCount:      r.AttachedAgentCount,
				CreatedAt:               r.CreatedAt,
				UpdatedAt:               r.UpdatedAt,
			},
		})
	}
	return out, nil
}

// Summaries returns the wire rows.
func Summaries(rows []Row) []api.ChallengeSummary {
	out := make([]api.ChallengeSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ChallengeSummary)
	}
	return out
}

// Load builds the full Challenge of a loaded scope.
func Load(ctx context.Context, q *store.Queries, scope httpapi.ChallengeScope, t Times) (api.Challenge, error) {
	id := scope.Challenge.ID
	rows, err := LoadSummaries(ctx, q, scope.Competition.ID, Filter{ChallengeID: &id, IncludeMissing: true}, t)
	if err != nil {
		return api.Challenge{}, err
	}
	if len(rows) == 0 {
		return api.Challenge{}, ErrNotFound
	}
	d, err := q.ChallengeGetDetail(ctx, id)
	if err != nil {
		return api.Challenge{}, err
	}
	var solvedBy *api.UserRef
	if d.SolvedByUserID != nil {
		name := ""
		if d.SolvedByName != nil {
			name = *d.SolvedByName
		}
		solvedBy = &api.UserRef{ID: *d.SolvedByUserID, DisplayName: name}
	}
	refs, err := q.ChallengeWorkspaceRefs(ctx, rows[0].WorkspaceChallengeID)
	if err != nil {
		return api.Challenge{}, err
	}
	var mergedInto *api.ChallengeRef
	merged := []api.ChallengeRef{}
	parent := rows[0].MergedIntoID // fresh, unlike scope.Challenge after a merge
	for _, ref := range refs {
		r := api.ChallengeRef{
			ID: ref.ID, CompetitionID: ref.CompetitionID, Name: ref.Name, Category: ref.Category, Points: ref.Points,
			Status: domain.ChallengeStatus(ref.Status), OfficialStatus: domain.OfficialStatus(ref.OfficialStatus),
		}
		switch {
		case parent != nil && ref.ID == *parent:
			mergedInto = &r
		case parent == nil && ref.MergedIntoID != nil && *ref.MergedIntoID == id:
			merged = append(merged, r)
		}
	}
	assigned, err := q.ChallengeAssignedAgents(ctx, rows[0].WorkspaceChallengeID)
	if err != nil {
		return api.Challenge{}, err
	}
	agents := make([]api.AgentRef, 0, len(assigned))
	for _, a := range assigned {
		agents = append(agents, api.AgentRef{ID: a.ID, Name: a.Name,
			Owner: api.UserRef{ID: a.OwnerUserID, DisplayName: a.OwnerDisplayName}})
	}
	return api.Challenge{
		AssignedAgents:   agents,
		MergedInto:       mergedInto,
		MergedChallenges: merged,
		ChallengeSummary: rows[0].ChallengeSummary,
		Description:      d.Description,
		ConnectionInfo:   d.ConnectionInfo,
		MessageSeq:       d.MessageSeq,
		SolvedBy:         solvedBy,
		ProviderSyncedAt: d.ProviderSyncedAt,
		AttachmentCount:  d.AttachmentCount,
		CanSubmitFlags: d.ExternalID != nil && domain.CanSubmitFlags(domain.ProviderKind(d.CompetitionProviderKind),
			deref(d.IntegrationAuthMode), d.IntegrationHasCredentials),
		Competition: api.CompetitionRef{
			ID: d.CompetitionID, Name: d.CompetitionName, ProviderKind: domain.ProviderKind(d.CompetitionProviderKind),
		},
	}, nil
}

// ErrNotFound is returned by Load when the challenge vanished.
var ErrNotFound = errors.New("challenge not found")

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
