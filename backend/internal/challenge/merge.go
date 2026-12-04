package challenge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// Merging (docs/src/content/docs/database/overview.md, "Merged challenges").
// Both operations are human updates; agents are rejected by the route group.

var (
	errAlreadyMerged = errors.New("challenge: already merged")
	errNotMerged     = errors.New("challenge: not merged")
	errSameWorkspace = errors.New("challenge: same workspace")
	errOtherComp     = errors.New("challenge: other competition")
)

// mergeResult is what a committed merge or unmerge publishes.
type mergeResult struct {
	primary store.Challenge
	ids     []uuid.UUID // the challenges that joined or left the primary's workspace
}

// merge implements POST /challenges/{challengeId}/merge.
func (h *handler) merge(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	var req api.MergeChallengeRequest
	if !httpapi.DecodeJSON(w, r, &req) {
		return
	}
	if req.IntoChallengeID == uuid.Nil {
		httpapi.InvalidField(w, r, "into_challenge_id", "is required")
		return
	}
	ctx := r.Context()
	var res mergeResult
	var err error
	for attempt := 1; ; attempt++ {
		res, err = h.tryMerge(ctx, p, scope.Challenge.ID, req.IntoChallengeID)
		if !errors.Is(err, workspace.ErrChanged) || attempt >= workspace.MaxAttempts {
			break
		}
	}
	switch {
	case err == nil:
	case db.IsNoRows(err), errors.Is(err, errOtherComp):
		// A target of another team answers like one of another competition.
		httpapi.InvalidField(w, r, "into_challenge_id", "must be a challenge of the same competition")
		return
	case errors.Is(err, errSameWorkspace):
		httpapi.InvalidField(w, r, "into_challenge_id", "is this challenge or already in its workspace")
		return
	case errors.Is(err, errAlreadyMerged):
		httpapi.Conflict(w, r, httpapi.ProblemAlreadyMerged,
			"This challenge is merged into another challenge; unmerge it first (DELETE /challenges/{challengeId}/merge).")
		return
	case errors.Is(err, workspace.ErrChanged):
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The challenges were merged or unmerged concurrently; retry.")
		return
	default:
		httpapi.Internal(w, r, err)
		return
	}
	h.d.Broker.Publish(realtime.ChallengeMerged(scope.TeamID(), scope.Competition.ID, res.primary.ID, res.ids))
	h.writeChallenge(w, r, http.StatusOK, httpapi.ChallengeScope{
		Challenge: res.primary, Workspace: res.primary, Competition: scope.Competition,
	})
}

// tryMerge merges sourceID (and everything merged into it) into the
// workspace of targetID in one transaction. workspace.ErrChanged asks for a
// retry: the state read before locking changed concurrently.
func (h *handler) tryMerge(ctx context.Context, p *httpapi.Principal, sourceID, targetID uuid.UUID) (mergeResult, error) {
	// Unlocked reads decide what to lock; everything is re-checked under the locks.
	source, err := h.d.Queries.WorkspaceGet(ctx, sourceID)
	if err != nil {
		return mergeResult{}, err
	}
	target, err := h.d.Queries.WorkspaceGet(ctx, targetID)
	if err != nil {
		return mergeResult{}, err
	}
	if err := checkMerge(source, target); err != nil {
		return mergeResult{}, err
	}
	primaryID := target.ID
	if target.MergedIntoID != nil {
		primaryID = *target.MergedIntoID
	}
	children, err := h.d.Queries.WorkspaceMergedIDs(ctx, sourceID)
	if err != nil {
		return mergeResult{}, err
	}

	var res mergeResult
	err = h.d.InTx(ctx, func(q *store.Queries) error {
		// 1. Lock: both primaries FOR UPDATE, the source's members FOR NO KEY
		// UPDATE, all in ID order (see package workspace).
		ids := append([]uuid.UUID{sourceID, primaryID}, children...)
		locked, err := workspace.LockChallenges(ctx, q, ids, map[uuid.UUID]bool{sourceID: true, primaryID: true})
		if err != nil {
			return err
		}
		source, primary := locked[sourceID], locked[primaryID]
		target, err := q.WorkspaceGet(ctx, targetID) // stable: its membership needs primary's lock
		if err != nil {
			return err
		}
		if err := checkMerge(source, target); err != nil {
			return err
		}
		if primary.MergedIntoID != nil || (target.ID != primary.ID && (target.MergedIntoID == nil || *target.MergedIntoID != primary.ID)) {
			return workspace.ErrChanged
		}
		current, err := q.WorkspaceMergedIDs(ctx, sourceID)
		if err != nil {
			return err
		}
		if !slices.Equal(current, children) {
			return workspace.ErrChanged
		}

		now := h.d.Activity.Now()
		// 2. Messages: appended to the primary's timeline in their order.
		moved, err := q.ChallengeMoveMessages(ctx, store.ChallengeMoveMessagesParams{
			ToID: primaryID, BaseSeq: primary.MessageSeq, FromID: sourceID,
		})
		if err != nil {
			return fmt.Errorf("move messages: %w", err)
		}
		if moved != source.MessageSeq {
			return fmt.Errorf("move messages: moved %d, but the thread had message_seq %d", moved, source.MessageSeq)
		}
		// 3. Participations: fold the ones present in both, move the rest.
		if err := q.ChallengeFoldParticipants(ctx, store.ChallengeFoldParticipantsParams{
			Now: now, ToID: primaryID, FromID: sourceID,
		}); err != nil {
			return fmt.Errorf("fold participations: %w", err)
		}
		if err := q.ChallengeDeleteFoldedParticipants(ctx, store.ChallengeDeleteFoldedParticipantsParams{
			FromID: sourceID, ToID: primaryID,
		}); err != nil {
			return fmt.Errorf("delete folded participations: %w", err)
		}
		if err := q.ChallengeMoveParticipants(ctx, store.ChallengeMoveParticipantsParams{
			ToID: primaryID, Now: now, FromID: sourceID,
		}); err != nil {
			return fmt.Errorf("move participations: %w", err)
		}
		// 4. Flatten, then the primary absorbs the source (seq, timestamps, epoch).
		if err := q.ChallengeRepointMerged(ctx, store.ChallengeRepointMergedParams{
			ToID: primaryID, Now: now, FromID: sourceID,
		}); err != nil {
			return fmt.Errorf("repoint merged challenges: %w", err)
		}
		if err := q.ChallengeAbsorb(ctx, store.ChallengeAbsorbParams{
			Moved: moved, Now: now, PrimaryID: primaryID, SourceID: sourceID,
		}); err != nil {
			return fmt.Errorf("absorb: %w", err)
		}
		if err := q.ChallengeSetMerged(ctx, store.ChallengeSetMergedParams{
			PrimaryID: primaryID, Now: now, ID: sourceID,
		}); err != nil {
			return fmt.Errorf("set merged: %w", err)
		}
		// The moved attachments get short file numbers of the primary (F1, ...).
		if _, err := workspace.NumberFiles(ctx, q, primaryID); err != nil {
			return err
		}
		// 5. Activities on both challenges (a human update of the workspace).
		mergedIDs := append([]uuid.UUID{sourceID}, children...)
		names, err := challengeNames(ctx, q, mergedIDs)
		if err != nil {
			return err
		}
		data := map[string]any{
			"primary_id": primaryID, "primary_name": primary.Name,
			"challenge_ids": mergedIDs, "challenge_names": names,
		}
		if err := h.recordMerge(ctx, q, p, source.CompetitionID, domain.ActivityChallengeMerged, data, now,
			primaryID, sourceID); err != nil {
			return err
		}
		primary, err = q.WorkspaceGet(ctx, primaryID)
		if err != nil {
			return err
		}
		res = mergeResult{primary: primary, ids: mergedIDs}
		return nil
	})
	return res, err
}

// checkMerge validates a merge of source into target's workspace.
func checkMerge(source, target store.Challenge) error {
	switch {
	case source.MergedIntoID != nil:
		return errAlreadyMerged
	case source.CompetitionID != target.CompetitionID:
		return errOtherComp
	case target.ID == source.ID || (target.MergedIntoID != nil && *target.MergedIntoID == source.ID):
		return errSameWorkspace
	}
	return nil
}

// unmerge implements DELETE /challenges/{challengeId}/merge.
func (h *handler) unmerge(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var res mergeResult
	var err error
	for attempt := 1; ; attempt++ {
		res, err = h.tryUnmerge(ctx, p, scope.Challenge.ID)
		if !errors.Is(err, workspace.ErrChanged) || attempt >= workspace.MaxAttempts {
			break
		}
	}
	switch {
	case err == nil:
	case errors.Is(err, errNotMerged):
		httpapi.Conflict(w, r, httpapi.ProblemNotMerged, "This challenge is not merged into another challenge.")
		return
	case errors.Is(err, workspace.ErrChanged):
		httpapi.Conflict(w, r, httpapi.ProblemConflict, "The challenge was merged or unmerged concurrently; retry.")
		return
	default:
		httpapi.Internal(w, r, err)
		return
	}
	h.d.Broker.Publish(realtime.ChallengeUnmerged(scope.TeamID(), scope.Competition.ID, res.primary.ID, res.ids))
	fresh, err := httpapi.LoadChallengeScope(ctx, h.d.Queries, scope.Challenge.ID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	h.writeChallenge(w, r, http.StatusOK, fresh)
}

// tryUnmerge splits challengeID out of its workspace. Messages and
// participations stay with the primary; the challenge starts with an empty
// thread.
func (h *handler) tryUnmerge(ctx context.Context, p *httpapi.Principal, challengeID uuid.UUID) (mergeResult, error) {
	c, err := h.d.Queries.WorkspaceGet(ctx, challengeID)
	if err != nil {
		return mergeResult{}, err
	}
	if c.MergedIntoID == nil {
		return mergeResult{}, errNotMerged
	}
	primaryID := *c.MergedIntoID
	var res mergeResult
	err = h.d.InTx(ctx, func(q *store.Queries) error {
		locked, err := workspace.LockChallenges(ctx, q, []uuid.UUID{challengeID, primaryID},
			map[uuid.UUID]bool{primaryID: true})
		if err != nil {
			return err
		}
		if m := locked[challengeID].MergedIntoID; m == nil || *m != primaryID {
			return workspace.ErrChanged // re-read: unmerged or re-merged meanwhile
		}
		now := h.d.Activity.Now()
		if err := q.ChallengeSetUnmerged(ctx, store.ChallengeSetUnmergedParams{Now: now, ID: challengeID}); err != nil {
			return fmt.Errorf("unmerge: %w", err)
		}
		// Its attachments leave the primary's file numbering.
		if _, err := workspace.NumberFiles(ctx, q, challengeID); err != nil {
			return err
		}
		if err := q.ChallengeBumpEpoch(ctx, store.ChallengeBumpEpochParams{Now: now, ID: primaryID}); err != nil {
			return fmt.Errorf("bump epoch: %w", err)
		}
		primary := locked[primaryID]
		data := map[string]any{
			"primary_id": primaryID, "primary_name": primary.Name,
			"challenge_ids": []uuid.UUID{challengeID}, "challenge_names": []string{locked[challengeID].Name},
		}
		if err := h.recordMerge(ctx, q, p, primary.CompetitionID, domain.ActivityChallengeUnmerged, data, now,
			primaryID, challengeID); err != nil {
			return err
		}
		res = mergeResult{primary: primary, ids: []uuid.UUID{challengeID}}
		return nil
	})
	return res, err
}

// recordMerge records a merge activity on each challenge as a human update.
func (h *handler) recordMerge(ctx context.Context, q *store.Queries, p *httpapi.Principal, competitionID uuid.UUID,
	kind domain.ActivityKind, data map[string]any, at time.Time, challengeIDs ...uuid.UUID,
) error {
	comp, err := q.AuthzGetCompetition(ctx, competitionID)
	if err != nil {
		return err
	}
	for _, id := range challengeIDs {
		if _, err := h.d.Activity.Record(ctx, q, activity.Entry{
			TeamID: comp.TeamID, CompetitionID: &competitionID, ChallengeID: &id,
			Actor: activity.ActorOf(p), Kind: kind, Data: data, At: at,
		}); err != nil {
			return err
		}
	}
	return nil
}

func challengeNames(ctx context.Context, q *store.Queries, ids []uuid.UUID) ([]string, error) {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		c, err := q.WorkspaceGet(ctx, id)
		if err != nil {
			return nil, err
		}
		names = append(names, c.Name)
	}
	return names, nil
}
