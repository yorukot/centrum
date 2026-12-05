package realtime

import (
	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
)

// Typed constructors; their Data matches the RealtimeEvent variants in openapi.yaml.

// MessageCreated: a message was published.
func MessageCreated(teamID, competitionID, challengeID uuid.UUID, m api.Message) Event {
	return Event{Type: TypeMessageCreated, TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &challengeID,
		Data: struct {
			Message api.Message `json:"message"`
		}{m}}
}

// ParticipationUpdated: a participation was created, resumed, changed or left.
func ParticipationUpdated(teamID, competitionID, challengeID uuid.UUID, p api.Participant) Event {
	return Event{Type: TypeParticipationUpdated, TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &challengeID,
		Data: struct {
			Participant api.Participant `json:"participant"`
		}{p}}
}

// ChallengeChange is the data of challenge.created / challenge.updated.
type ChallengeChange struct {
	ChallengeID   uuid.UUID `json:"challenge_id"`
	CompetitionID uuid.UUID `json:"competition_id"`
	Changed       []string  `json:"changed"`
}

// ChallengeCreated: a challenge was created (sync or manual).
func ChallengeCreated(teamID, competitionID, challengeID uuid.UUID) Event {
	return Event{Type: TypeChallengeCreated, TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &challengeID,
		Data: ChallengeChange{ChallengeID: challengeID, CompetitionID: competitionID, Changed: []string{}}}
}

// ChallengeUpdated: ChallengeSummary fields changed (names in changed are a hint).
func ChallengeUpdated(teamID, competitionID, challengeID uuid.UUID, changed ...string) Event {
	return Event{Type: TypeChallengeUpdated, TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &challengeID,
		Data: ChallengeChange{ChallengeID: challengeID, CompetitionID: competitionID, Changed: api.NonNil(changed)}}
}

// SyncCompleted: a synchronisation run finished (succeeded or failed).
func SyncCompleted(teamID, competitionID uuid.UUID, run api.SyncRun) Event {
	return Event{Type: TypeSyncCompleted, TeamID: teamID, CompetitionID: &competitionID,
		Data: struct {
			Run api.SyncRun `json:"run"`
		}{run}}
}

// AttachmentCreated: an artifact was uploaded or a provider attachment imported.
func AttachmentCreated(teamID, competitionID, challengeID uuid.UUID, a api.Attachment) Event {
	return Event{Type: TypeAttachmentCreated, TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &challengeID,
		Data: struct {
			Attachment api.Attachment `json:"attachment"`
		}{a}}
}

// ChallengeMerged: challengeIDs (a challenge and the ones that were merged
// into it) joined the workspace of primaryID. Collaboration events
// (message.created, participation.updated) carry the workspace primary's ID.
func ChallengeMerged(teamID, competitionID, primaryID uuid.UUID, challengeIDs []uuid.UUID) Event {
	return Event{Type: TypeChallengeMerged, TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &primaryID,
		Data: api.ChallengeMergeData{PrimaryID: primaryID, ChallengeIDs: api.NonNil(challengeIDs)}}
}

// ChallengeUnmerged: challengeIDs left the workspace of primaryID (their
// messages and participations stayed with the primary).
func ChallengeUnmerged(teamID, competitionID, primaryID uuid.UUID, challengeIDs []uuid.UUID) Event {
	return Event{Type: TypeChallengeUnmerged, TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &primaryID,
		Data: api.ChallengeMergeData{PrimaryID: primaryID, ChallengeIDs: api.NonNil(challengeIDs)}}
}

// PromptUpdated: a prompt of the team's library was created, edited or
// deleted (clients refetch it; 404 means deleted).
func PromptUpdated(teamID, promptID uuid.UUID) Event {
	return Event{Type: TypePromptUpdated, TeamID: teamID, Data: api.PromptEventData{PromptID: promptID}}
}

// AgentAssigned: an agent was assigned to a challenge, reassigned, or
// unassigned (challenge_id null). challengeID is the new assignment's
// workspace (nil when unassigned).
func AgentAssigned(teamID uuid.UUID, competitionID, challengeID *uuid.UUID, data api.AgentAssignedData) Event {
	return Event{Type: TypeAgentAssigned, TeamID: teamID, CompetitionID: competitionID, ChallengeID: challengeID, Data: data}
}

// FlagCreated: a flag was proposed by an agent or entered by a human (not for
// duplicates). competitionID/challengeID are the flag's.
func FlagCreated(teamID, competitionID, challengeID uuid.UUID, f api.Flag) Event {
	return Event{Type: TypeFlagCreated, TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &challengeID,
		Data: api.FlagEventData{Flag: f}}
}

// FlagUpdated: a flag's status changed (submission, verdict, dismissal).
func FlagUpdated(teamID, competitionID, challengeID uuid.UUID, f api.Flag) Event {
	return Event{Type: TypeFlagUpdated, TeamID: teamID, CompetitionID: &competitionID, ChallengeID: &challengeID,
		Data: api.FlagEventData{Flag: f}}
}

// AgentUpdated: an agent was created through a supervisor, renamed,
// archived or restored, or its health changed (not for last_seen_at or
// assignments).
func AgentUpdated(teamID uuid.UUID, a api.Agent) Event {
	return Event{Type: TypeAgentUpdated, TeamID: teamID, Data: api.AgentUpdatedData{Agent: a}}
}

// SupervisorMessageCreated: an instruction or a report in a supervisor's thread.
func SupervisorMessageCreated(teamID uuid.UUID, m api.SupervisorMessage) Event {
	return Event{Type: TypeSupervisorMessage, TeamID: teamID, Data: api.SupervisorMessageEventData{Message: m}}
}
