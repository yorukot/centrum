// Package app wires the shared dependencies (Deps) passed to every domain
// package's Register function, and the background-service lifecycle.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/avatar"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/secret"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Deps are the dependencies available to every domain package. Domain
// packages expose Register(rt httpapi.Routers, d *app.Deps) and must not
// construct their own pools, brokers or recorders.
type Deps struct {
	Config  config.Config
	Logger  *slog.Logger
	Pool    *pgxpool.Pool
	Queries *store.Queries // bound to Pool; use InTx for transactions
	// Broker publishes realtime events (after commit).
	Broker *realtime.Broker
	// Secrets encrypts/decrypts provider credentials (CENTRUM_SECRET_KEY).
	Secrets *secret.Box
	// Activity appends activities and applies the presence rules.
	Activity *activity.Recorder
	// Authz loads team-scoped resources (404 across teams).
	Authz *httpapi.Authorizer
	// Background runs long-lived services (e.g. the sync scheduler) between
	// server start and shutdown. Register them from your Register function.
	Background *Background
	// Now is the server clock (UTC). Tests may replace it.
	Now func() time.Time
	// Avatars fills avatar_url on user objects. It is applied automatically to
	// every httpapi.WriteJSON response under /api/v1 and to realtime events.
	Avatars *avatar.Resolver
}

// New builds Deps from configuration and an open pool.
func New(cfg config.Config, logger *slog.Logger, pool *pgxpool.Pool) (*Deps, error) {
	box, err := secret.New(cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("secret box: %w", err)
	}
	q := store.New(pool)
	now := func() time.Time { return time.Now().UTC() }
	rec := activity.NewRecorder(q, activity.Options{Logger: logger})
	avatars := avatar.NewResolver(cfg.Gravatar, avatar.StoreLookup(q), logger)
	broker := realtime.NewBroker()
	broker.SetPrepare(avatars.FillEvent)
	return &Deps{
		Avatars:    avatars,
		Config:     cfg,
		Logger:     logger,
		Pool:       pool,
		Queries:    q,
		Broker:     broker,
		Secrets:    box,
		Activity:   rec,
		Authz:      httpapi.NewAuthorizer(q, rec),
		Background: NewBackground(logger),
		Now:        now,
	}, nil
}

// InTx runs fn in a transaction (see db.InTx).
func (d *Deps) InTx(ctx context.Context, fn func(q *store.Queries) error) error {
	return db.InTx(ctx, d.Pool, fn)
}

// InTxRaw runs fn in a transaction exposing pgx.Tx (see db.InTxRaw).
func (d *Deps) InTxRaw(ctx context.Context, fn func(tx pgx.Tx, q *store.Queries) error) error {
	return db.InTxRaw(ctx, d.Pool, fn)
}

// DataDir is CENTRUM_DATA_DIR (artifacts and cached provider files).
func (d *Deps) DataDir() string { return d.Config.DataDir }
