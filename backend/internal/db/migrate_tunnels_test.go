package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/yorukot/centrum/backend/internal/testutil"
	"github.com/yorukot/centrum/backend/migrations"
)

// TestTunnelsMigration rolls 00506 back with a tunnel present and applies it
// again: the table and its tunnels go, then come back empty.
func TestTunnelsMigration(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	ctx := context.Background()
	if _, err := env.Pool.Exec(ctx, `INSERT INTO tunnels (id, team_id, competition_id, name, kind, encrypted_config)
		VALUES (gen_random_uuid(), $1, $2, 'vpn', 'wireguard', '\x01')`, fx.TeamID, fx.CompetitionID); err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDBFromPool(env.Pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS,
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	exists := func() bool {
		t.Helper()
		var ok bool
		if err := env.Pool.QueryRow(ctx, `SELECT to_regclass('tunnels') IS NOT NULL`).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if _, err := provider.ApplyVersion(ctx, 506, false); err != nil {
		t.Fatalf("down: %v", err)
	}
	if exists() {
		t.Fatal("00506 down left the tunnels table")
	}
	if _, err := provider.ApplyVersion(ctx, 506, true); err != nil {
		t.Fatalf("up: %v", err)
	}
	var n int
	if err := env.Pool.QueryRow(ctx, `SELECT count(*) FROM tunnels`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("tunnels after up: %d (%v)", n, err)
	}
}
