package ingest

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// LimitScope names the bucket that refused a request, as the scope field of
// X-Sentry-Rate-Limits.
type LimitScope string

const (
	LimitScopeKey     LimitScope = "key"
	LimitScopeProject LimitScope = "project"
)

// Limiter enforces token-bucket admission per key and, when the project sets
// one, per project across all of its keys. Buckets are rebuilt when the stored
// settings change so revised limits take effect without a restart.
type Limiter struct {
	mu       sync.Mutex
	keys     map[string]*keyedLimiter
	projects map[int64]*keyedLimiter
}

type keyedLimiter struct {
	limiter *rate.Limiter
	limit   rate.Limit
	burst   int
}

func NewLimiter() *Limiter {
	return &Limiter{keys: make(map[string]*keyedLimiter), projects: make(map[int64]*keyedLimiter)}
}

// Allow charges the key's bucket and the project's for one envelope of the
// given event count, both or neither. It returns ok when admitted immediately;
// otherwise the scope that refused it and the wait until it could succeed. A
// cost that exceeds a burst can never succeed and is refused with a zero wait.
func (l *Limiter) Allow(info KeyInfo, events int, now time.Time) (time.Duration, LimitScope, bool) {
	keyLimiter, projectLimiter := l.limitersFor(info)
	keyReservation := keyLimiter.ReserveN(now, events)
	if retryAfter, ok := admitted(keyReservation, now); !ok {
		return retryAfter, LimitScopeKey, false
	}
	if projectLimiter == nil {
		return 0, "", true
	}
	if retryAfter, ok := admitted(projectLimiter.ReserveN(now, events), now); !ok {
		keyReservation.CancelAt(now)
		return retryAfter, LimitScopeProject, false
	}
	return 0, "", true
}

func admitted(reservation *rate.Reservation, now time.Time) (time.Duration, bool) {
	if !reservation.OK() {
		return 0, false
	}
	if delay := reservation.DelayFrom(now); delay > 0 {
		reservation.CancelAt(now)
		return delay, false
	}
	return 0, true
}

func (l *Limiter) limitersFor(info KeyInfo) (*rate.Limiter, *rate.Limiter) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keyLimiter := limiterWith(l.keys, info.PublicKey, rate.Limit(info.RateLimitRPS), info.RateLimitBurst)
	if info.ProjectEventsPerMinute <= 0 {
		return keyLimiter, nil
	}
	perMinute := info.ProjectEventsPerMinute
	return keyLimiter, limiterWith(l.projects, info.ProjectID, rate.Limit(float64(perMinute)/60), perMinute)
}

func limiterWith[K comparable](limiters map[K]*keyedLimiter, id K, limit rate.Limit, burst int) *rate.Limiter {
	existing, ok := limiters[id]
	if ok && existing.limit == limit && existing.burst == burst {
		return existing.limiter
	}
	rebuilt := &keyedLimiter{limiter: rate.NewLimiter(limit, burst), limit: limit, burst: burst}
	limiters[id] = rebuilt
	return rebuilt.limiter
}
