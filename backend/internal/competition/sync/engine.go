// Package compsync (directory competition/sync) is the competition
// synchronisation engine: one in-process scheduler goroutine that picks due
// competitions (competitions.next_sync_at <= now) and syncs each under a
// PostgreSQL advisory lock keyed by competition, plus manual and initial runs.
// The package is named compsync so it does not shadow the standard library.
//
// Semantics (docs/src/content/docs/server/sync.md):
//
//   - Fetching happens outside any transaction; applying the snapshot is one
//     transaction that also finishes the run, so a run is all or nothing.
//   - Challenges are upserted by (competition_id, external_id) and only
//     provider-owned columns are written; collaboration data (internal
//     status, participants, messages, activity, artifacts) is never touched.
//   - Provider challenges absent from a successful listing become
//     provider_presence = 'missing' (never deleted) and 'present' again when
//     they reappear.
//   - A failed run records the error on the run and the competition, keeps
//     every challenge as it was and leaves last_successful_sync_at alone.
//     Repeated failures back off exponentially (capped), honouring Retry-After.
//   - Changes worth telling the team are recorded as system activities and
//     published as realtime events after commit.
package compsync

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/integration"
	"github.com/yorukot/centrum/backend/internal/store"
)

// Errors returned by Start and SyncNow.
var (
	// ErrInProgress: another run holds the competition's advisory lock.
	ErrInProgress = errors.New("a synchronisation is already running")
	// ErrNotSyncable: manual or archived competition.
	ErrNotSyncable = errors.New("the competition cannot be synchronised")
	// ErrShuttingDown: the scheduler stopped; no new background runs start.
	ErrShuttingDown = errors.New("the server is shutting down")
)

// lockNamespace is the first key of the two-int advisory lock (the second is
// a hash of the competition ID). Two-key locks never collide with the
// single-bigint locks used by goose and testutil.
const lockNamespace int32 = 0x53594e43 // "SYNC"

// Engine runs synchronisations. Create it once per process with New.
type Engine struct {
	d *app.Deps

	// Tick is the scheduler period; MaxParallel caps concurrent scheduled
	// runs; RunTimeout bounds one run; FetchConcurrency is the number of
	// challenge detail requests in flight.
	Tick             time.Duration
	MaxParallel      int
	RunTimeout       time.Duration
	FetchConcurrency int
	// MaxBackoff caps the delay after repeated failures.
	MaxBackoff time.Duration

	// OpenProvider builds the adapter of a competition (tests may replace it).
	OpenProvider func(ctx context.Context, comp store.Competition) (provider.CompetitionProvider, error)

	mu       sync.Mutex
	base     context.Context
	inflight map[uuid.UUID]bool
	closing  bool // set (under mu) before Run waits for wg
	wg       sync.WaitGroup
}

// New returns an Engine with the default settings.
func New(d *app.Deps) *Engine {
	e := &Engine{
		d: d, Tick: 5 * time.Second, MaxParallel: 4, RunTimeout: 5 * time.Minute, FetchConcurrency: 4,
		MaxBackoff: 30 * time.Minute, base: context.Background(), inflight: map[uuid.UUID]bool{},
	}
	e.OpenProvider = func(ctx context.Context, comp store.Competition) (provider.CompetitionProvider, error) {
		return integration.Open(ctx, d, comp)
	}
	engines.Store(d, e)
	return e
}

// engines maps *app.Deps to the engine created for it (one per process; one
// per test environment).
var engines sync.Map

// For returns the engine created for d by New (nil when none), e.g. for
// tests that must wait for background runs.
func For(d *app.Deps) *Engine {
	if e, ok := engines.Load(d); ok {
		return e.(*Engine)
	}
	return nil
}

func (e *Engine) logger() *slog.Logger { return e.d.Logger.With("component", "competition-sync") }

func (e *Engine) baseContext() context.Context {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.base
}

// Wait blocks until background runs started by Start have finished.
func (e *Engine) Wait() { e.wg.Wait() }

// --- advisory lock --------------------------------------------------------------------

type lock struct {
	conn *pgxpool.Conn
	key  int32
}

func lockKey(id uuid.UUID) int32 {
	h := fnv.New32a()
	_, _ = h.Write(id[:])
	return int32(h.Sum32())
}

// tryLock takes the competition's session advisory lock on a dedicated
// connection (held for the whole run, released by release).
func (e *Engine) tryLock(ctx context.Context, id uuid.UUID) (*lock, error) {
	conn, err := e.d.Pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	key := lockKey(id)
	var ok bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1, $2)", lockNamespace, key).Scan(&ok); err != nil {
		conn.Release()
		return nil, err
	}
	if !ok {
		conn.Release()
		return nil, ErrInProgress
	}
	return &lock{conn: conn, key: key}, nil
}

func (l *lock) release() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := l.conn.Exec(ctx, "SELECT pg_advisory_unlock($1, $2)", lockNamespace, l.key); err != nil {
		// Never return a connection that may still hold the lock to the pool.
		_ = l.conn.Hijack().Close(ctx)
		return
	}
	l.conn.Release()
}

// --- runs -------------------------------------------------------------------------------

// run is a started synchronisation holding the lock.
type run struct {
	lock *lock
	comp store.Competition
	row  store.CompetitionSyncRun
}

// begin takes the lock, checks the competition and records a running run.
func (e *Engine) begin(ctx context.Context, competitionID uuid.UUID, trigger domain.SyncTrigger, userID *uuid.UUID) (*run, error) {
	l, err := e.tryLock(ctx, competitionID)
	if err != nil {
		return nil, err
	}
	comp, err := e.d.Queries.AuthzGetCompetition(ctx, competitionID)
	if err == nil && (domain.ProviderKind(comp.ProviderKind) == domain.ProviderManual || comp.ArchivedAt != nil) {
		err = ErrNotSyncable
	}
	if err != nil {
		l.release()
		return nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		l.release()
		return nil, err
	}
	now := e.d.Now()
	var row store.CompetitionSyncRun
	err = e.d.InTx(ctx, func(q *store.Queries) error {
		// We hold the lock, so any "running" run is a leftover of a dead process.
		if err := q.SyncFailInterruptedRuns(ctx, store.SyncFailInterruptedRunsParams{CompetitionID: comp.ID, FinishedAt: &now}); err != nil {
			return err
		}
		var err error
		row, err = q.SyncInsertRun(ctx, store.SyncInsertRunParams{
			ID: id, CompetitionID: comp.ID, Trigger: string(trigger), TriggeredByUserID: userID, StartedAt: now,
		})
		if err != nil {
			return err
		}
		return q.SyncMarkStarted(ctx, store.SyncMarkStartedParams{ID: comp.ID, StartedAt: &now})
	})
	if err != nil {
		l.release()
		return nil, err
	}
	return &run{lock: l, comp: comp, row: row}, nil
}

// Start begins a run in the background and returns it in status "running".
// The lock is taken before returning, so ErrInProgress is reported
// synchronously.
func (e *Engine) Start(ctx context.Context, competitionID uuid.UUID, trigger domain.SyncTrigger, userID *uuid.UUID) (store.CompetitionSyncRun, error) {
	e.mu.Lock()
	if e.closing {
		e.mu.Unlock()
		return store.CompetitionSyncRun{}, ErrShuttingDown
	}
	busy := e.inflight[competitionID]
	if !busy {
		e.inflight[competitionID] = true
		e.wg.Add(1) // under mu, so it never races with Run's final Wait
	}
	e.mu.Unlock()
	if busy {
		return store.CompetitionSyncRun{}, ErrInProgress
	}
	r, err := e.begin(ctx, competitionID, trigger, userID)
	if err != nil {
		e.done(competitionID)
		e.wg.Done()
		return store.CompetitionSyncRun{}, err
	}
	go func() {
		defer e.wg.Done()
		defer e.done(competitionID)
		e.execute(e.baseContext(), r)
	}()
	return r.row, nil
}

// SyncNow runs a synchronisation and returns the finished run.
func (e *Engine) SyncNow(ctx context.Context, competitionID uuid.UUID, trigger domain.SyncTrigger, userID *uuid.UUID) (store.CompetitionSyncRun, error) {
	e.mu.Lock()
	busy := e.inflight[competitionID]
	if !busy {
		e.inflight[competitionID] = true
	}
	e.mu.Unlock()
	if busy {
		return store.CompetitionSyncRun{}, ErrInProgress
	}
	defer e.done(competitionID)
	r, err := e.begin(ctx, competitionID, trigger, userID)
	if err != nil {
		return store.CompetitionSyncRun{}, err
	}
	return e.execute(ctx, r), nil
}

func (e *Engine) done(id uuid.UUID) {
	e.mu.Lock()
	delete(e.inflight, id)
	e.mu.Unlock()
}

// execute fetches and applies a snapshot, finishes the run and releases the lock.
func (e *Engine) execute(ctx context.Context, r *run) store.CompetitionSyncRun {
	defer r.lock.release()
	started := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, e.RunTimeout)
	defer cancel()
	log := e.logger().With("competition_id", r.comp.ID, "run_id", r.row.ID, "trigger", r.row.Trigger)

	snap, err := e.fetch(runCtx, r.comp)
	if err != nil {
		return e.fail(ctx, r, err, started, log)
	}
	finished, events, err := e.apply(runCtx, r, snap, started)
	if err != nil {
		if ctx.Err() == nil && runCtx.Err() == nil {
			log.Error("apply synchronisation", slog.Any("error", err))
			err = fmt.Errorf("saving the synchronised data failed: %w", err)
		}
		return e.fail(ctx, r, err, started, log)
	}
	for _, ev := range events {
		e.d.Broker.Publish(ev)
	}
	e.publishCompleted(ctx, r.comp, finished)
	log.Debug("synchronisation succeeded", slog.Int("challenges", len(snap.Challenges)))
	return finished
}

func (e *Engine) fetch(ctx context.Context, comp store.Competition) (provider.Snapshot, error) {
	p, err := e.OpenProvider(ctx, comp)
	if err != nil {
		return provider.Snapshot{}, err
	}
	return provider.Fetch(ctx, p, provider.FetchOptions{Concurrency: e.FetchConcurrency})
}

// failureMessage turns a run error into the text stored in last_sync_error.
func (e *Engine) failureMessage(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("The synchronisation did not finish within %s.", e.RunTimeout)
	case errors.Is(err, context.Canceled):
		return "The synchronisation was cancelled (server shutting down)."
	case errors.Is(err, integration.ErrNoIntegration):
		return "The competition has no provider integration; configure it in the competition settings."
	}
	return integration.ProblemDetail(err)
}

// fail records a failed run; challenge data is left untouched.
func (e *Engine) fail(ctx context.Context, r *run, cause error, started time.Time, log *slog.Logger) store.CompetitionSyncRun {
	msg := e.failureMessage(cause)
	log.Warn("synchronisation failed", slog.String("error", msg))
	// The run context may be cancelled (timeout, shutdown): finish regardless.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	now := e.d.Now()
	stats := statsJSON(newStats(time.Since(started)))
	var finished store.CompetitionSyncRun
	err := e.d.InTx(wctx, func(q *store.Queries) error {
		next, err := e.nextSync(wctx, q, r.comp, false, provider.RetryAfterOf(cause), now)
		if err != nil {
			return err
		}
		finished, err = q.SyncFinishRun(wctx, store.SyncFinishRunParams{
			ID: r.row.ID, Status: string(domain.SyncFailed), FinishedAt: &now, Error: &msg, Stats: stats,
		})
		if err != nil {
			return err
		}
		return q.SyncMarkFinished(wctx, store.SyncMarkFinishedParams{
			ID: r.comp.ID, FinishedAt: now, Status: string(domain.SyncFailed), Error: &msg, NextSyncAt: next,
		})
	})
	if err != nil {
		log.Error("record failed synchronisation", slog.Any("error", err))
		finished = r.row
		finished.Status = string(domain.SyncFailed)
		finished.FinishedAt = &now
		finished.Error = &msg
		return finished
	}
	e.publishCompleted(wctx, r.comp, finished)
	return finished
}

// nextSync computes next_sync_at: the interval after a success; after
// consecutive failures the interval doubles per failure (capped at
// MaxBackoff) and is never shorter than the provider's Retry-After.
func (e *Engine) nextSync(ctx context.Context, q *store.Queries, comp store.Competition, success bool, retryAfter time.Duration, now time.Time) (*time.Time, error) {
	interval := time.Duration(comp.SyncIntervalSeconds) * time.Second
	if interval <= 0 {
		interval = e.d.Config.SyncInterval
	}
	delay := interval
	if !success {
		statuses, err := q.SyncRecentStatuses(ctx, store.SyncRecentStatusesParams{CompetitionID: comp.ID, RowLimit: 6})
		if err != nil {
			return nil, err
		}
		failures := 1 // this run
		for _, s := range statuses {
			if s != string(domain.SyncFailed) {
				break
			}
			failures++
		}
		for i := 1; i < failures && delay < e.MaxBackoff; i++ {
			delay *= 2
		}
		if delay > e.MaxBackoff {
			delay = max(e.MaxBackoff, interval)
		}
		if retryAfter > delay {
			delay = retryAfter
		}
	}
	next := now.Add(delay)
	return &next, nil
}

func (e *Engine) publishCompleted(ctx context.Context, comp store.Competition, finished store.CompetitionSyncRun) {
	var name *string
	if finished.TriggeredByUserID != nil {
		if rows, err := e.d.Queries.SyncListRuns(ctx, store.SyncListRunsParams{CompetitionID: comp.ID, RowLimit: 1}); err == nil && len(rows) > 0 && rows[0].CompetitionSyncRun.ID == finished.ID {
			name = rows[0].TriggeredByName
		}
	}
	e.d.Broker.Publish(syncCompletedEvent(comp, ToAPIRun(finished, name)))
}

// --- scheduler --------------------------------------------------------------------------

// Run is the scheduler loop registered with d.Background; it returns when ctx
// is cancelled (after in-flight runs stop).
func (e *Engine) Run(ctx context.Context) error {
	e.mu.Lock()
	e.base = ctx
	e.mu.Unlock()
	e.recoverInterrupted(ctx)
	ticker := time.NewTicker(e.Tick)
	defer ticker.Stop()
	for {
		e.schedule(ctx)
		select {
		case <-ctx.Done():
			e.mu.Lock()
			e.closing = true
			e.mu.Unlock()
			e.wg.Wait()
			return nil
		case <-ticker.C:
		}
	}
}

// recoverInterrupted marks runs left "running" by a crashed process as failed
// (only where the lock is free, i.e. nobody is actually running them).
func (e *Engine) recoverInterrupted(ctx context.Context) {
	ids, err := e.d.Queries.SyncCompetitionsWithRunningRuns(ctx)
	if err != nil {
		e.logger().Warn("list interrupted runs", slog.Any("error", err))
		return
	}
	for _, id := range ids {
		l, err := e.tryLock(ctx, id)
		if err != nil {
			continue
		}
		now := e.d.Now()
		err = e.d.InTx(ctx, func(q *store.Queries) error {
			if err := q.SyncFailInterruptedRuns(ctx, store.SyncFailInterruptedRunsParams{CompetitionID: id, FinishedAt: &now}); err != nil {
				return err
			}
			msg := "Interrupted: the server stopped during the synchronisation."
			return q.SyncMarkFinished(ctx, store.SyncMarkFinishedParams{
				ID: id, FinishedAt: now, Status: string(domain.SyncFailed), Error: &msg, NextSyncAt: &now,
			})
		})
		l.release()
		if err != nil {
			e.logger().Warn("recover interrupted run", slog.Any("error", err))
		}
	}
}

// schedule starts the due competitions (at most MaxParallel in flight).
func (e *Engine) schedule(ctx context.Context) {
	e.mu.Lock()
	free := e.MaxParallel - len(e.inflight)
	e.mu.Unlock()
	if free <= 0 {
		return
	}
	ids, err := e.d.Queries.SyncDueCompetitions(ctx, store.SyncDueCompetitionsParams{Now: e.d.Now(), RowLimit: int32(free * 2)})
	if err != nil {
		if ctx.Err() == nil {
			e.logger().Warn("list due competitions", slog.Any("error", err))
		}
		return
	}
	for _, id := range ids {
		if free == 0 {
			return
		}
		_, err := e.Start(ctx, id, domain.SyncTriggerScheduled, nil)
		switch {
		case err == nil:
			free--
		case errors.Is(err, ErrInProgress), errors.Is(err, ErrNotSyncable), db.IsNoRows(err), ctx.Err() != nil:
		default:
			e.logger().Warn("start scheduled synchronisation", slog.Any("competition_id", id), slog.Any("error", err))
		}
	}
}

// truncate shortens s to n runes (error messages, warnings).
func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

// LockKeys returns the two advisory lock keys of a competition's
// synchronisation (pg_try_advisory_lock(k1, k2)); for tests and diagnostics.
func LockKeys(id uuid.UUID) (int32, int32) { return lockNamespace, lockKey(id) }
