package attachment

import (
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
)

// ToAPI converts a stored attachment. Provider files have the system actor
// as uploader. Storage paths and provider URLs never leave the backend.
func ToAPI(a store.Attachment, userName, agentName *string, ownerRef *api.UserRef) api.Attachment {
	uploader := api.Actor{Kind: domain.ActorKind(a.UploadedByKind)}
	if a.UploadedByUserID != nil {
		uploader.User = &api.UserRef{ID: *a.UploadedByUserID, DisplayName: deref(userName)}
	}
	if a.UploadedByAgentID != nil {
		ref := api.AgentRef{ID: *a.UploadedByAgentID, Name: deref(agentName)}
		if ownerRef != nil {
			ref.Owner = *ownerRef
		}
		uploader.Agent = &ref
	}
	return api.Attachment{
		ID:          a.ID,
		ChallengeID: a.ChallengeID,
		Kind:        domain.AttachmentKind(a.Kind),
		Name:        a.Name,
		Description: a.Description,
		Size:        a.Size,
		ContentType: a.ContentType,
		SHA256:      a.Sha256,
		UploadedBy:  uploader,
		MessageID:   a.MessageID,
		DownloadURL: api.AttachmentDownloadURL(a.ID),
		FileNumber:  a.FileNumber,
		CreatedAt:   a.CreatedAt,
		UpdatedAt:   a.UpdatedAt,
		RemovedAt:   a.RemovedAt,
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
