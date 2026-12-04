// Package attachment implements provider attachments and shared artifacts:
// listing, multipart artifact upload (stored under d.DataDir()) and
// downloads (artifacts from disk; provider files proxied with the stored
// provider credentials so callers never need them, cached under
// d.DataDir()/provider-cache).
//
// Workspaces: provider attachments belong to their own challenge and an
// artifact keeps the challenge it was uploaded through; listing a challenge's
// attachments returns those of every member of its workspace.
package attachment

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Register mounts the attachment endpoints.
func Register(rt httpapi.Routers, d *app.Deps) {
	h := &handler{d: d}
	rt.Any.Get("/challenges/{challengeId}/attachments", h.list)    // listAttachments
	rt.Any.Post("/challenges/{challengeId}/attachments", h.upload) // uploadArtifact
	rt.Any.Get("/attachments/{attachmentId}/download", h.download) // downloadAttachment
}

type handler struct {
	d *app.Deps
}

func ownerRef(id *uuid.UUID, name *string) *api.UserRef {
	if id == nil {
		return nil
	}
	return &api.UserRef{ID: *id, DisplayName: deref(name)}
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	kind, ok := httpapi.QueryEnum(w, r, "kind", domain.AttachmentKind.Valid)
	if !ok {
		return
	}
	includeRemoved, ok := httpapi.QueryBool(w, r, "include_removed", false)
	if !ok {
		return
	}
	var kindStr *string
	if kind != nil {
		s := string(*kind)
		kindStr = &s
	}
	// The union over the workspace's members; each keeps its own challenge_id.
	rows, err := h.d.Queries.AttachmentListForChallenge(r.Context(), store.AttachmentListForChallengeParams{
		WorkspaceID: scope.WorkspaceID(), Kind: kindStr, IncludeRemoved: includeRemoved,
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	items := make([]api.Attachment, 0, len(rows))
	for _, x := range rows {
		items = append(items, ToAPI(x.Attachment, x.UploaderUserName, x.UploaderAgentName,
			ownerRef(x.UploaderAgentOwnerID, x.UploaderAgentOwnerName)))
	}
	httpapi.WriteJSON(w, http.StatusOK, api.NewList(items, nil))
}
