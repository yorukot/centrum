package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/yorukot/centrum/backend/internal/testutil"
	"github.com/yorukot/centrum/backend/migrations"
)

// TestSupervisorMigration rolls 00505 back with a supervisor, a worker and a
// thread message present, and applies it again: the agents stay (as plain
// agents), the thread goes.
func TestSupervisorMigration(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	sup := env.CreateSupervisor(fx.TeamID, fx.Owner, "overseer")
	worker := env.AddWorker(sup, "claude-1", &fx.ChallengeID)
	ctx := context.Background()
	if _, err := env.Pool.Exec(ctx, `INSERT INTO supervisor_messages (id, team_id, supervisor_id, seq, sender_user_id, content)
		VALUES (gen_random_uuid(), $1, $2, 1, $3, 'hi')`, fx.TeamID, sup.ID, fx.Owner.ID); err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDBFromPool(env.Pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS,
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	has := func(sql string) bool {
		t.Helper()
		var ok bool
		if err := env.Pool.QueryRow(ctx, sql).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	const thread = `SELECT to_regclass('supervisor_messages') IS NOT NULL`
	const kind = `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'agents' AND column_name = 'kind')`
	if _, err := provider.ApplyVersion(ctx, 505, false); err != nil {
		t.Fatalf("down: %v", err)
	}
	if has(thread) || has(kind) {
		t.Fatal("00505 down left the thread table or agents.kind")
	}
	var n int
	if err := env.Pool.QueryRow(ctx, `SELECT count(*) FROM agents WHERE id IN ($1, $2)`, sup.ID, worker.ID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("agents after down: %d (%v)", n, err)
	}
	if _, err := provider.ApplyVersion(ctx, 505, true); err != nil {
		t.Fatalf("up: %v", err)
	}
	if !has(thread) || !has(`SELECT bool_and(kind = 'worker' AND supervisor_id IS NULL) FROM agents`) {
		t.Fatal("00505 up: the thread table is missing or agents are not plain workers")
	}
}
