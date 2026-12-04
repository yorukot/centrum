package db_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/yorukot/centrum/backend/internal/testutil"
	"github.com/yorukot/centrum/backend/migrations"
)

// TestFlagsMigration rolls 00500 back and applies it again.
func TestFlagsMigration(t *testing.T) {
	env := testutil.New(t)
	ctx := context.Background()
	sqlDB := stdlib.OpenDBFromPool(env.Pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS,
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	exists := func() bool {
		var ok bool
		if err := env.Pool.QueryRow(ctx, `SELECT to_regclass('flags') IS NOT NULL`).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !exists() {
		t.Fatal("flags table missing after migrating")
	}
	if _, err := provider.ApplyVersion(ctx, 500, false); err != nil {
		t.Fatalf("down: %v", err)
	}
	if exists() {
		t.Fatal("flags table still there after down")
	}
	if _, err := provider.ApplyVersion(ctx, 500, true); err != nil {
		t.Fatalf("up: %v", err)
	}
	if !exists() {
		t.Fatal("flags table missing after up")
	}
}

// TestAgentTokenAndPromptMigrations rolls back and reapplies 00503, 00502
// and 00501, and checks that 00503 turns a team default into the default of
// every member (and back).
func TestAgentTokenAndPromptMigrations(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	member := env.CreateUser("member")
	env.AddMember(fx.TeamID, member, "member")
	ctx := context.Background()
	sqlDB := stdlib.OpenDBFromPool(env.Pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS,
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	apply := func(v int64, up bool) {
		t.Helper()
		if _, err := provider.ApplyVersion(ctx, v, up); err != nil {
			t.Fatalf("%d (up %v): %v", v, up, err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := env.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := env.Pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	column := func(table, col string) bool {
		return count(`SELECT count(*) FROM information_schema.columns WHERE table_name = $1 AND column_name = $2`, table, col) == 1
	}

	apply(504, false)
	if column("attachments", "idempotency_key") {
		t.Fatal("attachments.idempotency_key still present after rolling back 00504")
	}
	apply(504, true)
	apply(503, false)
	apply(502, false)
	apply(501, false)
	if column("agent_tokens", "encrypted_secret") || column("prompts", "is_default") {
		t.Fatal("columns still present after rolling back")
	}
	apply(501, true)
	apply(502, true)
	promptID := uuid.Must(uuid.NewV7())
	exec(`INSERT INTO prompts (id, team_id, title, is_default) VALUES ($1, $2, 'House rules', true)`, promptID, fx.TeamID)
	apply(503, true)
	if column("prompts", "is_default") || count(`SELECT count(*) FROM user_default_prompts WHERE prompt_id = $1`, promptID) != 2 {
		t.Fatal("00503 did not give the team default to both members")
	}
	apply(503, false)
	if count(`SELECT count(*) FROM prompts WHERE id = $1 AND is_default`, promptID) != 1 {
		t.Fatal("rolling back 00503 lost the team default")
	}
	apply(503, true)
}
