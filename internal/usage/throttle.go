// Package usage records that an artifact was used without writing on every
// use: symbolication runs per event, retention needs only a coarse "recently".
package usage

import (
	"sync"
	"time"
)

// Interval is how stale a recorded use may get. Retention keeps the most
// recently used files out of dozens, so an hour cannot reorder anything that
// matters.
const Interval = time.Hour

// maxKeys bounds the set of remembered keys. A key may carry a release, which
// anyone holding the DSN can invent, so a full set is dropped whole: that costs
// an early rewrite of the keys in use, never a scan on every call.
const maxKeys = 4096

// maxReleaseBytes is Sentry's limit on a release name.
const maxReleaseBytes = 200

// Throttle answers whether a use of a key is due to be recorded.
type Throttle struct {
	mu       sync.Mutex
	interval time.Duration
	now      func() time.Time
	last     map[string]time.Time
}

func NewThrottle(interval time.Duration, now func() time.Time) *Throttle {
	return &Throttle{interval: interval, now: now, last: make(map[string]time.Time)}
}

// Due reports whether key has not been recorded within the interval, and if so
// counts this call as its recording.
func (t *Throttle) Due(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if last, ok := t.last[key]; ok && now.Sub(last) < t.interval {
		return false
	}
	if len(t.last) >= maxKeys {
		clear(t.last)
	}
	t.last[key] = now
	return true
}

// Forget makes key due again, for a recording that failed.
func (t *Throttle) Forget(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.last, key)
}

// ReleaseLabel returns the release to record with a use, or nothing when the
// name an event sent is too long to be one.
func ReleaseLabel(release string) string {
	if len(release) > maxReleaseBytes {
		return ""
	}
	return release
}
