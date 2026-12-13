package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFailureWindowBlocksThenRecovers(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	w := newFailureWindow(3, time.Minute)
	w.now = func() time.Time { return now }

	require.Zero(t, w.RetryAfter("key"), "a key with no failures must not be blocked")

	for i := 0; i < 3; i++ {
		w.Fail("key")
	}
	require.Equal(t, time.Minute, w.RetryAfter("key"))

	now = now.Add(30 * time.Second)
	require.Equal(t, 30*time.Second, w.RetryAfter("key"))

	// The first failure drops out of the window, so one slot frees up.
	now = now.Add(31 * time.Second)
	require.Zero(t, w.RetryAfter("key"))
}

func TestFailureWindowResetClearsTheKey(t *testing.T) {
	w := newFailureWindow(1, time.Minute)
	w.Fail("key")
	require.Positive(t, w.RetryAfter("key"))

	w.Reset("key")
	require.Zero(t, w.RetryAfter("key"))
}

func TestFailureWindowSweepsExpiredKeys(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	w := newFailureWindow(1, time.Minute)
	w.now = func() time.Time { return now }

	w.Fail("first")
	now = now.Add(2 * time.Minute)
	// A second failure triggers the sweep after the window, dropping the
	// expired key instead of keeping it forever.
	w.Fail("second")

	w.mu.Lock()
	_, firstKept := w.failures["first"]
	_, secondKept := w.failures["second"]
	w.mu.Unlock()

	require.False(t, firstKept, "an expired key should have been swept")
	require.True(t, secondKept)
}

func TestRetryAfterSecondsRoundsUp(t *testing.T) {
	require.EqualValues(t, 1, retryAfterSeconds(200*time.Millisecond))
	require.EqualValues(t, 2, retryAfterSeconds(1500*time.Millisecond))
	require.EqualValues(t, 60, retryAfterSeconds(time.Minute))
	require.EqualValues(t, 1, retryAfterSeconds(0))
}
