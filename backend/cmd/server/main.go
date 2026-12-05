// Command server runs the Centrum API: it loads configuration, opens the
// database, applies the embedded migrations, starts the HTTP server and the
// background services, and shuts everything down gracefully on SIGINT/SIGTERM.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/config"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/integration"
	"github.com/yorukot/centrum/backend/internal/server"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	logger := newLogger(cfg)
	slog.SetDefault(logger)
	if cfg.SecretKeyEphemeral {
		logger.Warn("CENTRUM_SECRET_KEY is not set: using an EPHEMERAL key. Stored provider credentials " +
			"will become unreadable after a restart. Set CENTRUM_SECRET_KEY (32 bytes, hex or base64).")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool, logger); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	deps, err := app.New(cfg, logger, pool)
	if err != nil {
		return err
	}
	handler := server.NewHandler(deps)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No global WriteTimeout: SSE streams are long-lived and uploads may be slow.
	}

	// Background services (session cleanup, competition sync scheduler, ...).
	deps.Background.Start(ctx)

	errc := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.Addr, "public_url", cfg.PublicURL, "version", config.Version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
		close(errc)
	}()

	select {
	case err := <-errc:
		if err != nil {
			deps.Background.Stop()
			return fmt.Errorf("http server: %w", err)
		}
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	deps.Broker.Close() // ends SSE streams so Shutdown does not wait for them
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http shutdown", "error", err)
	}
	deps.Background.Stop()
	integration.CloseAll() // the server tunnels, once no synchronisation runs
	logger.Info("stopped")
	return nil
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}
