package auth

import (
	"math"
	"net/http"
	"runtime"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/yorukot/centrum/backend/internal/httpapi"
)

// Brute-force and resource limits for login and registration:
//
//   - keyedLimiter: token buckets per client IP (login and register) and per
//     normalised email (login), refilled over a minute
//     (CENTRUM_AUTH_RATE_LIMIT_IP, CENTRUM_AUTH_RATE_LIMIT_EMAIL; 0 disables).
//     They live in memory, so a restart resets them, and every instance has
//     its own.
//   - hashSlots: at most GOMAXPROCS*2 Argon2 computations (19 MiB each) run
//     at once; further requests wait for a slot.

// keyedLimiter is a set of token buckets keyed by string. A nil limiter allows
// everything.
type keyedLimiter struct {
	mu        sync.Mutex
	limit     rate.Limit
	burst     int
	entries   map[string]*limiterEntry
	lastSweep time.Time
}

type limiterEntry struct {
	lim  *rate.Limiter
	seen time.Time
}

// maxLimiterKeys bounds memory under a flood of distinct keys; past it, idle
// buckets are dropped first and then all of them.
const maxLimiterKeys = 100_000

func newKeyedLimiter(perMinute int) *keyedLimiter {
	if perMinute <= 0 {
		return nil
	}
	return &keyedLimiter{limit: rate.Limit(float64(perMinute) / 60), burst: perMinute, entries: map[string]*limiterEntry{}}
}

// wait takes one token for key and returns 0, or, when the bucket is empty,
// the time until the next token (nothing is taken).
func (l *keyedLimiter) wait(key string, now time.Time) time.Duration {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) > time.Minute || len(l.entries) >= maxLimiterKeys {
		l.sweep(now)
	}
	e := l.entries[key]
	if e == nil {
		e = &limiterEntry{lim: rate.NewLimiter(l.limit, l.burst)}
		l.entries[key] = e
	}
	e.seen = now
	r := e.lim.ReserveN(now, 1)
	if d := r.DelayFrom(now); d > 0 {
		r.CancelAt(now)
		return d
	}
	return 0
}

// sweep drops buckets idle long enough to be full again.
func (l *keyedLimiter) sweep(now time.Time) {
	l.lastSweep = now
	idle := time.Duration(float64(l.burst)/float64(l.limit)*float64(time.Second)) + time.Minute
	for k, e := range l.entries {
		if now.Sub(e.seen) > idle {
			delete(l.entries, k)
		}
	}
	if len(l.entries) >= maxLimiterKeys {
		clear(l.entries)
	}
}

// rateLimited answers 429 rate-limited with Retry-After.
func rateLimited(w http.ResponseWriter, r *http.Request, wait time.Duration) {
	secs := int(math.Ceil(wait.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	httpapi.WriteError(w, r, http.StatusTooManyRequests, httpapi.ProblemRateLimited,
		"Too many attempts. Try again in "+strconv.Itoa(secs)+" seconds.")
}

// hashSlots bounds concurrent Argon2 computations (memory: 19 MiB each).
var hashSlots = make(chan struct{}, max(2, runtime.GOMAXPROCS(0)*2))

func withHashSlot[T any](fn func() T) T {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return fn()
}
