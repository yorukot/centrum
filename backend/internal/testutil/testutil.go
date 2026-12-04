// Package testutil is the test harness for database and HTTP tests.
//
//	func TestSomething(t *testing.T) {
//		env := testutil.New(t) // skips when CENTRUM_TEST_DATABASE_URL is unset
//		alice := env.CreateUser("alice")
//		teamID := env.CreateTeam(alice, "Team")
//		res := env.AsUser(alice).Get("/teams/" + teamID.String())
//		res.Expect(http.StatusOK)
//	}
//
// Every Env gets its own database cloned from a migrated template (created
// once per migration set, guarded by an advisory lock so parallel test
// processes cooperate) and dropped at the end of the test.
//
// IMPORTANT: tests that use testutil must live in an external test package
// (package foo_test). testutil imports internal/server, which imports every
// domain package, so an in-package test would be an import cycle.
package testutil

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/server"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/migrations"
)

// EnvDatabaseURL names the admin connection URL used to create test databases,
// e.g. postgres://centrum:centrum@localhost:55432/centrum?sslmode=disable.
const EnvDatabaseURL = "CENTRUM_TEST_DATABASE_URL"

// Env is one isolated test environment.
type Env struct {
	T       testing.TB
	Pool    *pgxpool.Pool
	Queries *store.Queries
	Deps    *app.Deps
	Handler http.Handler
	DBName  string
}

// Option adjusts the configuration before Deps are built.
type Option func(*config.Config)

// WithConfig lets a test change configuration (e.g. AllowSignup, StaleAfter).
func WithConfig(fn func(*config.Config)) Option { return Option(fn) }

// New creates an isolated database, applies migrations and builds the full
// router with background services NOT started. Skips when
// CENTRUM_TEST_DATABASE_URL is unset.
func New(t testing.TB, opts ...Option) *Env {
	t.Helper()
	adminURL := os.Getenv(EnvDatabaseURL)
	if adminURL == "" {
		t.Skipf("%s is not set; skipping database test", EnvDatabaseURL)
	}
	ctx := context.Background()
	dbName, dbURL := createTestDatabase(t, adminURL)

	pool, err := db.Open(ctx, dbURL)
	if err != nil {
		t.Fatalf("testutil: open test database: %v", err)
	}
	t.Cleanup(pool.Close) // runs before the DROP DATABASE cleanup (LIFO)

	cfg := config.Defaults()
	cfg.DatabaseURL = dbURL
	cfg.PublicURL = "http://centrum.test"
	cfg.SecretKey = []byte("0123456789abcdef0123456789abcdef")
	cfg.DataDir = t.TempDir()
	cfg.LogLevel = slog.LevelWarn
	// Fake providers listen on loopback; SSRF tests turn this off again.
	cfg.ProviderAllowPrivate = true
	// Tests log in many times from one address; limiter tests turn it on.
	cfg.AuthRateLimitIP, cfg.AuthRateLimitEmail = 0, 0
	// Likewise for flag proposals (flag tests turn it on).
	cfg.FlagRateLimit = 0
	for _, o := range opts {
		o(&cfg)
	}
	logger := slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: cfg.LogLevel}))
	deps, err := app.New(cfg, logger, pool)
	if err != nil {
		t.Fatalf("testutil: build deps: %v", err)
	}
	t.Cleanup(deps.Broker.Close)
	return &Env{T: t, Pool: pool, Queries: deps.Queries, Deps: deps, Handler: server.NewHandler(deps), DBName: dbName}
}

// Server starts a real HTTP server (needed for streaming, e.g. SSE) and
// returns its base URL; it is closed at the end of the test.
func (e *Env) Server() *httptest.Server {
	srv := httptest.NewServer(e.Handler)
	e.T.Cleanup(func() {
		e.Deps.Broker.Close() // ends open SSE streams so Close does not wait for them
		srv.Close()
	})
	return srv
}

type testWriter struct{ t testing.TB }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Helper()
	w.t.Log(string(p))
	return len(p), nil
}

var _ io.Writer = testWriter{}

// --- database lifecycle -------------------------------------------------------

const lockKey = 7243918266 // arbitrary advisory lock key for testutil

var (
	templateOnce sync.Once
	templateName string
	templateErr  error
)

func createTestDatabase(t testing.TB, adminURL string) (string, string) {
	t.Helper()
	ctx := context.Background()
	templateOnce.Do(func() { templateName, templateErr = ensureTemplate(ctx, adminURL) })
	if templateErr != nil {
		t.Fatalf("testutil: prepare template database: %v", templateErr)
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	name := "centrum_test_" + hex.EncodeToString(b[:])

	err := withAdmin(ctx, adminURL, func(conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s",
			pgx.Identifier{name}.Sanitize(), pgx.Identifier{templateName}.Sanitize()))
		return err
	})
	if err != nil {
		t.Fatalf("testutil: create test database: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		conn, err := pgx.Connect(ctx, adminURL)
		if err != nil {
			t.Logf("testutil: drop %s: %v", name, err)
			return
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", pgx.Identifier{name}.Sanitize())); err != nil {
			t.Logf("testutil: drop %s: %v", name, err)
		}
	})
	u, err := withDatabase(adminURL, name)
	if err != nil {
		t.Fatalf("testutil: %v", err)
	}
	return name, u
}

// ensureTemplate creates centrum_tmpl_<hash of migrations> once (across processes).
func ensureTemplate(ctx context.Context, adminURL string) (string, error) {
	hash, err := migrationsHash()
	if err != nil {
		return "", err
	}
	name := "centrum_tmpl_" + hash
	err = withAdmin(ctx, adminURL, func(conn *pgx.Conn) error {
		var exists bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		build := name + "_build"
		ident := pgx.Identifier{build}.Sanitize()
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
			return err
		}
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
			return err
		}
		buildURL, err := withDatabase(adminURL, build)
		if err != nil {
			return err
		}
		pool, err := db.Open(ctx, buildURL)
		if err != nil {
			return err
		}
		err = db.Migrate(ctx, pool, nil)
		pool.Close()
		if err != nil {
			return err
		}
		_, err = conn.Exec(ctx, fmt.Sprintf("ALTER DATABASE %s RENAME TO %s", ident, pgx.Identifier{name}.Sanitize()))
		return err
	})
	return name, err
}

// withAdmin runs fn on an admin connection holding the testutil advisory lock.
func withAdmin(ctx context.Context, adminURL string, fn func(conn *pgx.Conn) error) error {
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return fmt.Errorf("connect %s: %w", EnvDatabaseURL, err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey); err != nil {
		return err
	}
	defer func() { _, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", lockKey) }()
	return fn(conn)
}

func withDatabase(rawURL, name string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", fmt.Errorf("%s must be a postgres:// URL", EnvDatabaseURL)
	}
	u.Path = "/" + name
	return u.String(), nil
}

func migrationsHash() (string, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		b, err := fs.ReadFile(migrations.FS, n)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", n, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}
