package auth

import (
	"sync"
	"time"
)

// Sign-in throttling. A failed attempt is counted twice: once for the account
// being tried and once for the client address. The account counter is the
// primary defense and stops a distributed attack on one account. The address
// counter, keyed by RealIP (so it follows the proxy headers of the deployment),
// stops one client from walking through many accounts. A successful sign-in
// clears the account counter, so someone who mistyped a password does not
// carry the failure forward.
const (
	loginFailureWindow   = 15 * time.Minute
	loginFailuresPerIP   = 30
	loginFailuresPerUser = 5
)

// failureWindow is a sliding-window counter of failed attempts per key.
type failureWindow struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	now       func() time.Time
	failures  map[string][]time.Time
	lastSweep time.Time
}

func newFailureWindow(limit int, window time.Duration) *failureWindow {
	return &failureWindow{
		limit:    limit,
		window:   window,
		now:      time.Now,
		failures: make(map[string][]time.Time),
	}
}

// RetryAfter reports how long the key stays blocked. Zero means it may try now.
func (w *failureWindow) RetryAfter(key string) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()

	now := w.now()
	recent := w.recentLocked(key, now)
	if len(recent) < w.limit {
		return 0
	}

	wait := recent[0].Add(w.window).Sub(now)
	if wait < 0 {
		return 0
	}
	return wait
}

// Fail records one failed attempt for the key.
func (w *failureWindow) Fail(key string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	now := w.now()
	recent := w.recentLocked(key, now)
	w.failures[key] = append(recent, now)
	w.sweepLocked(now)
}

// Reset forgets the failures recorded for the key, used after a successful
// sign-in so the person starts from a clean slate.
func (w *failureWindow) Reset(key string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.failures, key)
}

// recentLocked drops the failures that fell out of the window and returns the rest.
func (w *failureWindow) recentLocked(key string, now time.Time) []time.Time {
	recent := w.failures[key]
	cutoff := now.Add(-w.window)

	first := 0
	for first < len(recent) && !recent[first].After(cutoff) {
		first++
	}
	if first == 0 {
		return recent
	}

	recent = recent[first:]
	if len(recent) == 0 {
		delete(w.failures, key)
	} else {
		w.failures[key] = recent
	}
	return recent
}

// sweepLocked forgets keys whose failures have all expired, at most once a
// minute, so a stream of distinct addresses cannot grow the map without bound.
func (w *failureWindow) sweepLocked(now time.Time) {
	if now.Sub(w.lastSweep) < time.Minute {
		return
	}
	w.lastSweep = now

	cutoff := now.Add(-w.window)
	for key, recent := range w.failures {
		if len(recent) == 0 || !recent[len(recent)-1].After(cutoff) {
			delete(w.failures, key)
		}
	}
}

var (
	loginFailuresByIP   = newFailureWindow(loginFailuresPerIP, loginFailureWindow)
	loginFailuresByUser = newFailureWindow(loginFailuresPerUser, loginFailureWindow)
)

// loginBlocked reports how long the attempt must wait, or zero to allow it.
// When both counters are blocked, the longer wait is returned so the client is
// told when the last of them frees up.
func loginBlocked(ipKey, userKey string) time.Duration {
	ipWait := loginFailuresByIP.RetryAfter(ipKey)
	userWait := loginFailuresByUser.RetryAfter(userKey)
	if userWait > ipWait {
		return userWait
	}
	return ipWait
}

// retryAfterSeconds rounds a wait up to whole seconds for the Retry-After
// header, never returning less than one.
func retryAfterSeconds(wait time.Duration) int64 {
	seconds := int64(wait / time.Second)
	if wait%time.Second != 0 {
		seconds++
	}
	if seconds < 1 {
		return 1
	}
	return seconds
}
