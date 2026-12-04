package team

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Invite errors returned by AcceptInvite.
var (
	ErrInviteNotFound = errors.New("team: invite not found")
	ErrInviteExpired  = errors.New("team: invite expired")
	ErrInviteUsed     = errors.New("team: invite already used")
)

var inviteEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newInviteCode returns a 24-character lowercase base32 code (120 random bits).
func newInviteCode() (string, error) {
	b := make([]byte, 15)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.ToLower(inviteEncoding.EncodeToString(b)), nil
}

// AcceptInvite adds userID to the invite's team inside the caller's
// transaction and consumes the invite. If the user already belongs to the
// team the invite is left unused and alreadyMember is true.
func AcceptInvite(ctx context.Context, q *store.Queries, code string, userID uuid.UUID, now time.Time) (teamID uuid.UUID, alreadyMember bool, err error) {
	inv, err := q.TeamLockInviteByCode(ctx, code)
	if db.IsNoRows(err) {
		return uuid.Nil, false, ErrInviteNotFound
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	_, err = q.TeamGetMemberRole(ctx, store.TeamGetMemberRoleParams{TeamID: inv.TeamID, UserID: userID})
	if err == nil {
		return inv.TeamID, true, nil
	}
	if !db.IsNoRows(err) {
		return uuid.Nil, false, err
	}
	switch inviteStatus(inv.UsedAt, inv.ExpiresAt, now) {
	case api.InviteUsed:
		return uuid.Nil, false, ErrInviteUsed
	case api.InviteExpired:
		return uuid.Nil, false, ErrInviteExpired
	}
	if err := q.TeamAddMember(ctx, store.TeamAddMemberParams{TeamID: inv.TeamID, UserID: userID, Role: inv.Role}); err != nil {
		return uuid.Nil, false, err
	}
	if err := q.TeamMarkInviteUsed(ctx, store.TeamMarkInviteUsedParams{ID: inv.ID, UserID: &userID}); err != nil {
		return uuid.Nil, false, err
	}
	return inv.TeamID, false, nil
}

// CheckInvite reports whether code names a usable invite (ErrInviteNotFound,
// ErrInviteExpired, ErrInviteUsed) without consuming it. Registration checks
// it before anything else, so the answer does not depend on the email.
func CheckInvite(ctx context.Context, q *store.Queries, code string, now time.Time) error {
	inv, err := q.TeamGetInviteByCode(ctx, code)
	if db.IsNoRows(err) {
		return ErrInviteNotFound
	}
	if err != nil {
		return err
	}
	switch inviteStatus(inv.UsedAt, inv.ExpiresAt, now) {
	case api.InviteUsed:
		return ErrInviteUsed
	case api.InviteExpired:
		return ErrInviteExpired
	}
	return nil
}

func inviteStatus(usedAt *time.Time, expiresAt, now time.Time) api.InviteStatus {
	switch {
	case usedAt != nil:
		return api.InviteUsed
	case !now.Before(expiresAt):
		return api.InviteExpired
	}
	return api.InviteValid
}

func inviteURL(publicURL, code string) string { return publicURL + "/invite/" + code }

func toAPIInvite(publicURL string, i store.TeamInvite, createdByName *string, now time.Time) api.Invite {
	out := api.Invite{
		ID:        i.ID,
		Code:      i.Code,
		URL:       inviteURL(publicURL, i.Code),
		TeamID:    i.TeamID,
		Role:      domain.TeamRole(i.Role),
		Status:    inviteStatus(i.UsedAt, i.ExpiresAt, now),
		CreatedAt: i.CreatedAt,
		ExpiresAt: i.ExpiresAt,
		UsedAt:    i.UsedAt,
	}
	if i.CreatedByUserID != nil {
		out.CreatedBy = &api.UserRef{ID: *i.CreatedByUserID, DisplayName: deref(createdByName)}
	}
	if i.UsedByUserID != nil {
		out.UsedBy = &api.UserRef{ID: *i.UsedByUserID}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
