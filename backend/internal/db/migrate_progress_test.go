package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/yorukot/centrum/backend/internal/testutil"
	"github.com/yorukot/centrum/backend/migrations"
)

// TestProgressMigration rolls 00401 and 00400 back on a migrated database,
// seeds pre-00400 data (status in_progress, messages, an upload, unnumbered
// files) and applies them again: in_progress becomes unsolved,
// last_progress_at is backfilled from the existing activity, and existing
// files are numbered per workspace in listing order.
func TestProgressMigration(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	ctx := context.Background()
	sqlDB := stdlib.OpenDBFromPool(env.Pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS,
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []int64{401, 400} {
		if _, err := provider.ApplyVersion(ctx, v, false); err != nil {
			t.Fatalf("down %d: %v", v, err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := env.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	msgAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	uploadAt := msgAt.Add(time.Hour)
	merged := uuid.Must(uuid.NewV7())
	quiet := uuid.Must(uuid.NewV7())
	exec(`UPDATE challenges SET status = 'in_progress' WHERE id = $1`, fx.ChallengeID)
	exec(`INSERT INTO challenges (id, competition_id, name, category, status, merged_into_id) VALUES ($1, $2, 'merged', 'misc', 'solved', $3)`,
		merged, fx.CompetitionID, fx.ChallengeID)
	exec(`INSERT INTO challenges (id, competition_id, name, category, status) VALUES ($1, $2, 'quiet', 'misc', 'in_progress')`, quiet, fx.CompetitionID)
	exec(`INSERT INTO messages (id, team_id, challenge_id, origin_challenge_id, seq, sender_kind, sender_user_id, kind, content, created_at)
	      VALUES ($1, $2, $3, $3, 1, 'human', $4, 'progress', 'x', $5)`, uuid.Must(uuid.NewV7()), fx.TeamID, fx.ChallengeID, fx.Owner.ID, msgAt)
	first, second := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	exec(`INSERT INTO attachments (id, challenge_id, kind, name, uploaded_by_kind, uploaded_by_user_id, storage_path, created_at)
	      VALUES ($1, $2, 'artifact', 'a.txt', 'human', $3, 'artifacts/aa/aa', $4)`, first, fx.ChallengeID, fx.Owner.ID, msgAt)
	exec(`INSERT INTO attachments (id, challenge_id, kind, name, uploaded_by_kind, uploaded_by_user_id, storage_path, created_at)
	      VALUES ($1, $2, 'artifact', 'b.txt', 'human', $3, 'artifacts/bb/bb', $4)`, second, merged, fx.Owner.ID, uploadAt)

	for _, v := range []int64{400, 401} {
		if _, err := provider.ApplyVersion(ctx, v, true); err != nil {
			t.Fatalf("up %d: %v", v, err)
		}
	}
	type row struct {
		status   string
		progress *time.Time
		fileSeq  int64
	}
	get := func(id uuid.UUID) row {
		var r row
		if err := env.Pool.QueryRow(ctx, `SELECT status, last_progress_at, file_seq FROM challenges WHERE id = $1`, id).
			Scan(&r.status, &r.progress, &r.fileSeq); err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := get(fx.ChallengeID); r.status != "unsolved" || r.progress == nil || !r.progress.Equal(uploadAt) || r.fileSeq != 2 {
		t.Fatalf("primary = %+v (want unsolved, progress at the merged member's upload, 2 files)", r)
	}
	if r := get(quiet); r.status != "unsolved" || r.progress != nil {
		t.Fatalf("quiet = %+v", r)
	}
	if r := get(merged); r.status != "solved" {
		t.Fatalf("merged = %+v", r)
	}
	for id, want := range map[uuid.UUID]int64{first: 1, second: 2} {
		var ws uuid.UUID
		var n int64
		if err := env.Pool.QueryRow(ctx, `SELECT file_workspace_id, file_number FROM attachments WHERE id = $1`, id).Scan(&ws, &n); err != nil {
			t.Fatal(err)
		}
		if ws != fx.ChallengeID || n != want {
			t.Fatalf("attachment %s: workspace %s number %d, want %d", id, ws, n, want)
		}
	}
	if _, err := env.Pool.Exec(ctx, `UPDATE challenges SET status = 'in_progress' WHERE id = $1`, quiet); err == nil {
		t.Fatal("in_progress is still accepted")
	}
}
