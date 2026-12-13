// Package ratelimit counts recent events per key in a sliding window. It is
// used to slow down credential guessing and account abuse without keeping
// per-client state in the database.
//
// The counters live in memory, so a deployment with several processes enforces
// the limits per process.
package ratelimit

import (
	"sync"
	"time"
)

// sweepInterval bounds how often expired keys are dropped from a window.
const sweepInterval = time.Minute

// Window remembers the timestamps of the events recorded for each key over a
// sliding window. It is safe for concurrent use.
type Window struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	now       func() time.Time
	events    map[string][]time.Time
	lastSweep time.Time
}

var (
	registryMu sync.Mutex
	registry   []*Window
)

// New returns a window that allows limit events per key in any window-long
// period. Windows are registered so tests can clear them between servers with
// ResetAll.
func New(limit int, window time.Duration) *Window {
	w := &Window{
		limit:  limit,
		window: window,
		now:    time.Now,
		events: make(map[string][]time.Time),
	}

	registryMu.Lock()
	registry = append(registry, w)
	registryMu.Unlock()

	return w
}

// RetryAfter reports how long the key is blocked for. A zero duration means the
// caller may proceed now.
func (w *Window) RetryAfter(key string) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()

	now := w.now()
	events := w.recentLocked(key, now)
	if len(events) < w.limit {
		return 0
	}

	wait := events[0].Add(w.window).Sub(now)
	if wait < 0 {
		return 0
	}
	return wait
}

// Record adds one event for the key.
func (w *Window) Record(key string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	now := w.now()
	events := w.recentLocked(key, now)
	w.events[key] = append(events, now)
	w.sweepLocked(now)
}

// Reset forgets the events recorded for the key, for example after a successful
// sign-in.
func (w *Window) Reset(key string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.events, key)
}

// recentLocked drops the events that fell out of the window and returns the
// rest. The caller must hold w.mu.
func (w *Window) recentLocked(key string, now time.Time) []time.Time {
	events := w.events[key]
	cutoff := now.Add(-w.window)

	first := 0
	for first < len(events) && !events[first].After(cutoff) {
		first++
	}
	if first == 0 {
		return events
	}

	events = events[first:]
	if len(events) == 0 {
		delete(w.events, key)
	} else {
		w.events[key] = events
	}
	return events
}

// sweepLocked drops keys whose events have all expired, at most once per
// sweepInterval, so a stream of distinct keys cannot grow the map without
// bound. The caller must hold w.mu.
func (w *Window) sweepLocked(now time.Time) {
	if now.Sub(w.lastSweep) < sweepInterval {
		return
	}
	w.lastSweep = now

	cutoff := now.Add(-w.window)
	for key, events := range w.events {
		if len(events) == 0 || !events[len(events)-1].After(cutoff) {
			delete(w.events, key)
		}
	}
}

// Max returns the longest of the given waits. It is a convenience for callers
// that check more than one key.
func Max(waits ...time.Duration) time.Duration {
	var longest time.Duration
	for _, wait := range waits {
		if wait > longest {
			longest = wait
		}
	}
	return longest
}

// RetryAfterSeconds rounds wait up to whole seconds for the Retry-After header,
// never returning less than one.
func RetryAfterSeconds(wait time.Duration) int64 {
	seconds := int64(wait / time.Second)
	if wait%time.Second != 0 {
		seconds++
	}
	if seconds < 1 {
		return 1
	}
	return seconds
}

// ResetAll forgets every event in every window. Tests call it before starting a
// new server so one test cannot exhaust a limit for the next one.
func ResetAll() {
	registryMu.Lock()
	windows := append([]*Window(nil), registry...)
	registryMu.Unlock()

	for _, w := range windows {
		w.mu.Lock()
		w.events = make(map[string][]time.Time)
		w.lastSweep = time.Time{}
		w.mu.Unlock()
	}
}
