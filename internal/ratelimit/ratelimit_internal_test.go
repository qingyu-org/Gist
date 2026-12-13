package ratelimit

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWindowBlocksThenRecovers(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	w := New(3, time.Minute)
	w.now = func() time.Time { return now }

	require.Zero(t, w.RetryAfter("key"), "a key with no events must not be blocked")

	for i := 0; i < 3; i++ {
		w.Record("key")
	}
	require.Equal(t, time.Minute, w.RetryAfter("key"))

	now = now.Add(30 * time.Second)
	require.Equal(t, 30*time.Second, w.RetryAfter("key"))

	// The first event drops out of the window, so one slot frees up.
	now = now.Add(31 * time.Second)
	require.Zero(t, w.RetryAfter("key"))
}

func TestWindowResetClearsTheKey(t *testing.T) {
	w := New(1, time.Minute)
	w.Record("key")
	require.Positive(t, w.RetryAfter("key"))

	w.Reset("key")
	require.Zero(t, w.RetryAfter("key"))
}

func TestWindowSweepsExpiredKeys(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	w := New(1, time.Minute)
	w.now = func() time.Time { return now }

	w.Record("first")
	now = now.Add(2 * time.Minute)
	// Recording another key triggers the sweep after the window, dropping the
	// expired key instead of keeping it forever.
	w.Record("second")

	w.mu.Lock()
	_, firstKept := w.events["first"]
	_, secondKept := w.events["second"]
	w.mu.Unlock()

	require.False(t, firstKept, "an expired key should have been swept")
	require.True(t, secondKept)
}

func TestResetAllClearsEveryWindow(t *testing.T) {
	w := New(1, time.Minute)
	w.Record("key")
	require.Positive(t, w.RetryAfter("key"))

	ResetAll()
	require.Zero(t, w.RetryAfter("key"))
}

func TestMaxReturnsTheLongestWait(t *testing.T) {
	require.Equal(t, 3*time.Second, Max(time.Second, 3*time.Second, 2*time.Second))
	require.Zero(t, Max())
}

func TestRetryAfterSecondsRoundsUp(t *testing.T) {
	require.EqualValues(t, 1, RetryAfterSeconds(200*time.Millisecond))
	require.EqualValues(t, 2, RetryAfterSeconds(1500*time.Millisecond))
	require.EqualValues(t, 60, RetryAfterSeconds(time.Minute))
	require.EqualValues(t, 1, RetryAfterSeconds(0))
}
