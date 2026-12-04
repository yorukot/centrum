package workspace

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/store"
)

// NumberFiles gives the attachments of a workspace that have no short file
// number in it (new ones, provider files added by a sync, ones moved by a
// merge or unmerge) the next numbers of the workspace, in listing order.
// Numbers already handed out never change while an attachment stays in the
// workspace. The caller holds the workspace write lock (Write, or the merge
// locks), so numbers are handed out in a single sequence. Returns how many
// attachments were numbered.
func NumberFiles(ctx context.Context, q *store.Queries, workspaceID uuid.UUID) (int, error) {
	ids, err := q.WorkspaceUnnumberedFiles(ctx, workspaceID)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	last, err := q.WorkspaceReserveFileNumbers(ctx, store.WorkspaceReserveFileNumbersParams{
		N: int64(len(ids)), WorkspaceID: workspaceID,
	})
	if err != nil {
		return 0, fmt.Errorf("workspace: reserve file numbers: %w", err)
	}
	if err := q.WorkspaceSetFileNumbers(ctx, store.WorkspaceSetFileNumbersParams{
		WorkspaceID: workspaceID, FirstNumber: last - int64(len(ids)) + 1, Ids: ids,
	}); err != nil {
		return 0, fmt.Errorf("workspace: set file numbers: %w", err)
	}
	return len(ids), nil
}
