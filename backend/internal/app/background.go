package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
)

// Background runs named long-lived services. Domain packages add services
// during Register; cmd/server starts them after the HTTP server is built and
// stops them on shutdown. Tests do not start them unless they call Start.
type Background struct {
	logger *slog.Logger

	mu      sync.Mutex
	tasks   []task
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	started bool
}

type task struct {
	name string
	fn   func(ctx context.Context) error
}

// NewBackground returns an empty Background.
func NewBackground(logger *slog.Logger) *Background {
	if logger == nil {
		logger = slog.Default()
	}
	return &Background{logger: logger}
}

// Add registers fn. fn must return when ctx is cancelled. If Background is
// already running, fn starts immediately.
func (b *Background) Add(name string, fn func(ctx context.Context) error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := task{name: name, fn: fn}
	b.tasks = append(b.tasks, t)
	if b.started {
		b.run(t)
	}
}

// Names lists the registered services.
func (b *Background) Names() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	names := make([]string, len(b.tasks))
	for i, t := range b.tasks {
		names[i] = t.name
	}
	return names
}

// Start runs every registered service until Stop or ctx is cancelled.
func (b *Background) Start(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.started {
		return
	}
	b.started = true
	b.ctx, b.cancel = context.WithCancel(ctx)
	for _, t := range b.tasks {
		b.run(t)
	}
}

// Stop cancels the services and waits for them to return.
func (b *Background) Stop() {
	b.mu.Lock()
	cancel := b.cancel
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	b.wg.Wait()
}

// run must be called with b.mu held.
func (b *Background) run(t task) {
	b.wg.Add(1)
	ctx := b.ctx
	go func() {
		defer b.wg.Done()
		b.logger.Info("background service started", "service", t.name)
		err := func() (err error) {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
				}
			}()
			return t.fn(ctx)
		}()
		if err != nil && !errors.Is(err, context.Canceled) {
			b.logger.Error("background service failed", "service", t.name, "error", err)
			return
		}
		b.logger.Info("background service stopped", "service", t.name)
	}()
}
