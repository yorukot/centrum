// Package workspace is the single place that resolves and locks challenge
// workspaces (docs/src/content/docs/database/queries.md, "Transactions").
//
// A challenge's workspace is its primary: COALESCE(merged_into_id, id).
// Collaboration state (message timeline and seq, participations and inbox
// cursors, receipts, last_* timestamps) lives on the primary.
// httpapi.Authorizer.Challenge resolves the workspace of the addressed
// challenge (scope.Workspace); that resolution is unlocked, so every
// collaboration write runs in InTx, which locks the primary and re-resolves
// the workspace under the lock (retrying with a reloaded scope when a merge
// or unmerge committed in between). Reads that report workspace_epoch run in
// ReadSnapshot.
//
// Lock order (deadlock freedom):
//
//  1. Challenge rows first. A transaction that locks one challenge row locks
//     its workspace primary (Lock). A transaction that locks several
//     (merge/unmerge, per-challenge updates of merged challenges, the sync
//     apply) locks them in ascending ID order (LockChallenges).
//  2. Then participations, messages, receipts and everything else.
//
// The membership of a workspace (merged_into_id of its members and of the
// primary itself) only changes while the primary is locked FOR UPDATE, so
// once a transaction holds any lock on the primary and has re-resolved the
// addressed challenge, the workspace cannot change until it commits.
// Merges and unmerges lock primaries FOR UPDATE and merged members FOR NO KEY
// UPDATE: foreign-key checks of inserts referencing a member (an activity or
// artifact of a merged challenge, a message's origin_challenge_id) take FOR
// KEY SHARE, which conflicts only with FOR UPDATE.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Mode is the lock InTx takes before running the caller's function.
type Mode int

const (
	// Read locks the workspace primary FOR KEY SHARE: excludes merges and
	// unmerges of the workspace, not other collaboration writes. Inbox polls
	// and acknowledgements.
	Read Mode = iota
	// Write locks the workspace primary FOR NO KEY UPDATE: serialises the
	// collaboration writes of a workspace (seq allocation, participations,
	// activity bumps). Publishing, participation changes, artifact uploads.
	Write
	// WriteChallenge locks the addressed challenge and its workspace primary
	// FOR NO KEY UPDATE in ID order and refreshes scope.Challenge from the
	// locked row: per-challenge updates that also bump the workspace (status
	// changes of a merged challenge).
	WriteChallenge
)

// ErrChanged reports that the addressed challenge no longer belongs to the
// workspace the caller resolved (a merge or unmerge committed concurrently).
// InTx retries on it; callers of Lock must roll back and reload the scope.
var ErrChanged = errors.New("workspace: changed by a concurrent merge or unmerge")

// MaxAttempts bounds the retries of InTx and of merges.
const MaxAttempts = 8

// Lock takes the workspace lock of scope inside the caller's transaction and
// verifies, under the lock, that scope.Challenge still belongs to
// scope.Workspace. On success scope.Workspace (and, for WriteChallenge,
// scope.Challenge) hold the locked rows.
func Lock(ctx context.Context, q *store.Queries, scope *httpapi.ChallengeScope, mode Mode) error {
	wsID := scope.WorkspaceID()
	var ws store.Challenge
	var err error
	switch mode {
	case Read:
		ws, err = q.WorkspaceLockRead(ctx, wsID)
	case Write:
		ws, err = q.WorkspaceLockWrite(ctx, wsID)
	case WriteChallenge:
		rows, lerr := LockChallenges(ctx, q, []uuid.UUID{scope.Challenge.ID, wsID}, nil)
		if lerr != nil {
			return lerr
		}
		ws, err = rows[wsID], nil
		scope.Challenge = rows[scope.Challenge.ID]
	default:
		return fmt.Errorf("workspace: unknown lock mode %d", mode)
	}
	if db.IsNoRows(err) {
		return ErrChanged
	}
	if err != nil {
		return fmt.Errorf("workspace: lock %s: %w", wsID, err)
	}
	if ws.MergedIntoID != nil {
		return ErrChanged // the primary itself was merged into another workspace
	}
	if scope.Challenge.ID != ws.ID {
		cur, err := q.WorkspaceResolve(ctx, scope.Challenge.ID)
		if err != nil {
			return fmt.Errorf("workspace: resolve %s: %w", scope.Challenge.ID, err)
		}
		if cur != ws.ID {
			return ErrChanged
		}
	}
	scope.Workspace = ws
	if scope.Challenge.ID == ws.ID {
		scope.Challenge = ws
	}
	return nil
}

// InTx runs fn in a transaction that holds the workspace lock of scope
// (Lock). When a merge or unmerge changed the workspace in the meantime, the
// transaction is rolled back, scope is reloaded and fn runs again, so fn must
// not leak state between attempts (assign outer variables, do not append).
func InTx(ctx context.Context, d *app.Deps, scope *httpapi.ChallengeScope, mode Mode, fn func(q *store.Queries) error) error {
	for attempt := 1; ; attempt++ {
		err := d.InTx(ctx, func(q *store.Queries) error {
			if err := Lock(ctx, q, scope, mode); err != nil {
				return err
			}
			return fn(q)
		})
		if !errors.Is(err, ErrChanged) || attempt >= MaxAttempts {
			return err
		}
		fresh, lerr := httpapi.LoadChallengeScope(ctx, d.Queries, scope.Challenge.ID)
		if lerr != nil {
			return fmt.Errorf("workspace: reload scope: %w", lerr)
		}
		*scope = fresh
	}
}

// ReadSnapshot runs fn in a read-only REPEATABLE READ transaction after
// re-resolving scope's workspace in that snapshot, so scope.Workspace
// (message_seq, workspace_epoch) and everything fn reads are one consistent
// state. No locks are taken.
func ReadSnapshot(ctx context.Context, d *app.Deps, scope *httpapi.ChallengeScope, fn func(q *store.Queries) error) error {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return db.InTxOptions(ctx, d.Pool, opts, func(_ pgx.Tx, q *store.Queries) error {
		fresh, err := httpapi.LoadChallengeScope(ctx, q, scope.Challenge.ID)
		if err != nil {
			return fmt.Errorf("workspace: snapshot scope: %w", err)
		}
		*scope = fresh
		return fn(q)
	})
}

// LockChallenges locks the given challenge rows in ascending ID order (the
// global order of transactions that lock several challenge rows): IDs in
// exclusive FOR UPDATE, the others FOR NO KEY UPDATE. Duplicates are locked
// once. A missing row is ErrChanged.
func LockChallenges(ctx context.Context, q *store.Queries, ids []uuid.UUID, exclusive map[uuid.UUID]bool) (map[uuid.UUID]store.Challenge, error) {
	sorted := slices.Clone(ids)
	slices.SortFunc(sorted, func(a, b uuid.UUID) int { return compareUUID(a, b) })
	sorted = slices.Compact(sorted)
	out := make(map[uuid.UUID]store.Challenge, len(sorted))
	for _, id := range sorted {
		var row store.Challenge
		var err error
		if exclusive[id] {
			row, err = q.WorkspaceLockExclusive(ctx, id)
		} else {
			row, err = q.WorkspaceLockWrite(ctx, id)
		}
		if db.IsNoRows(err) {
			return nil, ErrChanged
		}
		if err != nil {
			return nil, fmt.Errorf("workspace: lock challenge %s: %w", id, err)
		}
		out[id] = row
	}
	return out, nil
}

// compareUUID orders UUIDs like PostgreSQL's uuid comparison (bytewise).
func compareUUID(a, b uuid.UUID) int {
	for i := range a {
		switch {
		case a[i] < b[i]:
			return -1
		case a[i] > b[i]:
			return 1
		}
	}
	return 0
}
