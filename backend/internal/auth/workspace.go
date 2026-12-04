package auth

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/team"
)

// Single workspace (docs/src/content/docs/server/authentication.md,
// "The workspace"): an installation has one team, "the workspace" (the oldest
// team if there are several).
//
//   - The first registration on an instance without a team creates the
//     workspace (CENTRUM_WORKSPACE_NAME) and becomes its owner.
//   - Later registrations need an invite (which joins the invite's team with
//     its role) unless CENTRUM_ALLOW_SIGNUP=true, in which case they join the
//     workspace as members.
//   - Registrations are serialised by a transaction-scoped advisory lock, so
//     exactly one of several racing first registrations becomes the owner. The
//     others started while the instance was empty, so they join as members
//     even when sign-up is closed (they could just as well have won).

var errSignupDisabled = errors.New("signup disabled")

// WorkspaceBootstrapLockKey is the advisory lock taken by every registration
// (AuthLockWorkspaceBootstrap in queries/auth.sql uses the same literal).
const WorkspaceBootstrapLockKey int64 = 4172930125

// placeNewUser adds a just-created user to the workspace inside the
// registration transaction. bootstrapAttempt is true when no workspace existed
// when the request started.
func (s *Service) placeNewUser(ctx context.Context, q *store.Queries, userID uuid.UUID, inviteCode string, bootstrapAttempt bool) error {
	if err := q.AuthLockWorkspaceBootstrap(ctx); err != nil {
		return err
	}
	exists, err := q.AuthWorkspaceExists(ctx) // READ COMMITTED: sees the race winner's commit
	if err != nil {
		return err
	}
	if !exists {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := q.TeamCreate(ctx, store.TeamCreateParams{ID: id, Name: s.d.Config.WorkspaceName, CreatedByUserID: &userID}); err != nil {
			return err
		}
		return q.TeamAddMember(ctx, store.TeamAddMemberParams{TeamID: id, UserID: userID, Role: string(domain.RoleOwner)})
	}
	if inviteCode != "" {
		_, _, err := team.AcceptInvite(ctx, q, inviteCode, userID, s.now())
		return err
	}
	if !s.d.Config.AllowSignup && !bootstrapAttempt {
		return errSignupDisabled
	}
	ws, err := q.AuthGetWorkspace(ctx)
	if err != nil {
		return err
	}
	return q.TeamAddMember(ctx, store.TeamAddMemberParams{TeamID: ws.ID, UserID: userID, Role: string(domain.RoleMember)})
}

// withWorkspace sets me.Workspace to the first (oldest) team of me.Teams.
func withWorkspace(me api.Me) api.Me {
	if me.Workspace == nil && len(me.Teams) > 0 {
		t := me.Teams[0]
		me.Workspace = &api.MeWorkspace{ID: t.ID, Name: t.Name, Role: t.Role}
	}
	return me
}
