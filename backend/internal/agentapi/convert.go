package agentapi

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// senderName: an agent's name, a human's display name, "system".
func senderName(a api.Actor) string {
	switch {
	case a.Agent != nil:
		return a.Agent.Name
	case a.User != nil:
		return a.User.DisplayName
	}
	return "system"
}

// myMessage converts a hydrated message for agent me.
func myMessage(m api.Message, me uuid.UUID) api.MyMessage {
	out := api.MyMessage{
		Seq: m.Seq, ID: m.ID, Kind: m.Kind, From: senderName(m.Sender), FromKind: m.Sender.Kind,
		Own:     m.Sender.Agent != nil && m.Sender.Agent.ID == me,
		To:      []string{},
		Files:   []string{},
		Content: m.Content, CreatedAt: m.CreatedAt,
	}
	for _, a := range m.Recipients.Agents {
		out.To = append(out.To, a.Name)
		if a.ID == me {
			out.ToYou = true
		}
	}
	if m.ReplyTo != nil {
		seq := m.ReplyTo.Seq
		out.ReplyTo = &seq
	}
	for _, a := range m.Attachments {
		if a.FileNumber != nil {
			out.Files = append(out.Files, FileRef(*a.FileNumber))
		}
	}
	return out
}

func myMessages(ms []api.Message, me uuid.UUID) []api.MyMessage {
	out := make([]api.MyMessage, 0, len(ms))
	for _, m := range ms {
		out = append(out, myMessage(m, me))
	}
	return out
}

// myFile converts a numbered attachment (ok false when it has no number).
func myFile(a store.Attachment, userName, agentName *string, me uuid.UUID) (api.MyFile, bool) {
	if a.FileNumber == nil {
		return api.MyFile{}, false
	}
	f := api.MyFile{
		Ref: FileRef(*a.FileNumber), Number: *a.FileNumber, ID: a.ID, Name: a.Name,
		Kind: domain.AttachmentKind(a.Kind), Size: a.Size, ContentType: a.ContentType, Description: a.Description,
		UploadedByKind: domain.ActorKind(a.UploadedByKind), Removed: a.RemovedAt != nil,
		Path: "/me/files/" + FileRef(*a.FileNumber), CreatedAt: a.CreatedAt,
	}
	switch {
	case a.UploadedByAgentID != nil:
		f.UploadedBy = deref(agentName)
		f.Own = *a.UploadedByAgentID == me
	case a.UploadedByUserID != nil:
		f.UploadedBy = deref(userName)
	default:
		f.UploadedBy = "provider"
	}
	return f, true
}

// workspaceFiles lists the numbered files of the workspace by number.
func workspaceFiles(ctx context.Context, q *store.Queries, wsID, me uuid.UUID) ([]api.MyFile, error) {
	rows, err := q.AttachmentListForChallenge(ctx, store.AttachmentListForChallengeParams{WorkspaceID: wsID})
	if err != nil {
		return nil, err
	}
	out := make([]api.MyFile, 0, len(rows))
	for _, row := range rows {
		if f, ok := myFile(row.Attachment, row.UploaderUserName, row.UploaderAgentName, me); ok {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

// myParticipant converts a participation row.
func myParticipant(p store.ChallengeParticipant, userName, agentName *string, me uuid.UUID) api.MyParticipant {
	out := api.MyParticipant{
		Kind: domain.ParticipantKind(p.Kind), Status: domain.ReportedStatus(p.Status), Objective: p.Objective,
		Left: p.LeftAt != nil,
	}
	if p.AgentID != nil {
		out.Name = deref(agentName)
		out.You = *p.AgentID == me
		out.LastActiveAt = p.LastSeenAt
	} else {
		out.Name = deref(userName)
		out.LastActiveAt = p.LastActivityAt
	}
	return out
}

// header builds the assigned challenge's header.
func header(ctx context.Context, q *store.Queries, scope httpapi.ChallengeScope) (api.MyChallengeHeader, error) {
	c := scope.Challenge
	h := api.MyChallengeHeader{
		ID: c.ID, Name: c.Name, Category: c.Category, Points: c.Points,
		Status: domain.ChallengeStatus(c.Status), OfficialStatus: domain.OfficialStatus(c.OfficialStatus),
		CompetitionID: scope.Competition.ID, CompetitionName: scope.Competition.Name,
		WorkspaceChallengeID: scope.WorkspaceID(), MergedChallenges: []string{},
	}
	if scope.WorkspaceID() != c.ID {
		h.MergedChallenges = append(h.MergedChallenges, scope.Workspace.Name)
	}
	members, err := q.AgentapiWorkspaceMembers(ctx, scope.WorkspaceID())
	if err != nil {
		return h, err
	}
	for _, m := range members {
		if m.ID != c.ID {
			h.MergedChallenges = append(h.MergedChallenges, m.Name)
		}
	}
	return h, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
