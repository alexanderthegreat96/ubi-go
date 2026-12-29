package global

import (
	"alexanderthegreat96/ubi-go/internal/upstream"
	"sync"
	"time"
)

// breaker stops sending requests to Ubisoft while it can't answer them, so
// callers fall back to cached data at once instead of waiting for a timeout.
// The zero value is closed and ready to use.
type breaker struct {
	mu        sync.Mutex
	failures  int
	openUntil time.Time
	reason    string // of the last failure
	probing   bool   // one request is testing whether Ubisoft is back
}

// check fails while the breaker is open. It does not reserve the probe.
func (b *breaker) check() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.checkLocked()
}

func (b *breaker) checkLocked() error {
	if b.failures < breakerThreshold {
		return nil
	}
	if wait := time.Until(b.openUntil); wait > 0 {
		return &upstream.UnavailableError{Reason: b.reason, RetryAfter: wait}
	}
	if b.probing {
		return &upstream.UnavailableError{Reason: b.reason, RetryAfter: time.Second}
	}
	return nil
}

// acquire is check, but once the open period is over it lets only one caller
// through. Every successful acquire must be followed by a release.
func (b *breaker) acquire() (probe bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.checkLocked(); err != nil {
		return false, err
	}
	probe = b.failures >= breakerThreshold
	b.probing = b.probing || probe
	return probe, nil
}

// release records how a request ended. A definitive answer, even a 404, proves
// Ubisoft is reachable; a request the caller cancelled proves nothing.
func (b *breaker) release(probe bool, err error, cancelled bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if probe {
		b.probing = false
	}
	if cancelled {
		return
	}
	unavailable, ok := upstream.AsUnavailable(err)
	if !ok {
		b.failures = 0
		return
	}
	b.failures++
	b.reason = unavailable.Reason
	if b.failures >= breakerThreshold {
		openFor := min(max(breakerOpenFor, unavailable.RetryAfter), breakerMaxOpen)
		// A slow request finishing late must not shorten a longer wait.
		if until := time.Now().Add(openFor); until.After(b.openUntil) {
			b.openUntil = until
		}
	}
}
