package db

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func createRecoveryCodeFixture(t *testing.T) (uint, []string) {
	t.Helper()
	user := &User{Username: "recovery-" + t.Name(), Password: "x", CreatedAt: time.Now().Unix()}
	require.NoError(t, user.Create())

	totp := &TOTP{UserID: user.ID, Secret: "test-secret"}
	require.NoError(t, totp.Create())
	codes, err := totp.GenerateRecoveryCodes()
	require.NoError(t, err)
	require.Len(t, codes, 5)
	return user.ID, codes
}

func recoveryCodeCount(t *testing.T, userID uint) int {
	t.Helper()
	totp, err := GetTOTPByUserID(userID)
	require.NoError(t, err)
	var hashed []string
	require.NoError(t, json.Unmarshal(totp.RecoveryCodes, &hashed))
	return len(hashed)
}

// TestRecoveryCodeStaleSnapshotsDoNotRestoreCodes reproduces two concurrent
// requests holding the same snapshot: consuming a code through one snapshot
// must not let another snapshot reuse it or write the consumed code back when
// it consumes a different one.
func TestRecoveryCodeStaleSnapshotsDoNotRestoreCodes(t *testing.T) {
	setupActivityTestDB(t)
	defer func() { _ = Close() }()

	userID, codes := createRecoveryCodeFixture(t)
	staleA, err := GetTOTPByUserID(userID)
	require.NoError(t, err)
	staleB, err := GetTOTPByUserID(userID)
	require.NoError(t, err)

	ok, err := staleA.ValidateRecoveryCode(codes[0])
	require.NoError(t, err)
	require.True(t, ok)

	ok, err = staleB.ValidateRecoveryCode(codes[0])
	require.NoError(t, err)
	require.False(t, ok, "a stale snapshot must not reuse a consumed code")

	ok, err = staleB.ValidateRecoveryCode(codes[1])
	require.NoError(t, err)
	require.True(t, ok, "a stale snapshot may consume a different unused code")

	fresh, err := GetTOTPByUserID(userID)
	require.NoError(t, err)
	ok, err = fresh.ValidateRecoveryCode(codes[0])
	require.NoError(t, err)
	require.False(t, ok, "consuming a different code must not restore a consumed code")
	ok, err = fresh.ValidateRecoveryCode(codes[1])
	require.NoError(t, err)
	require.False(t, ok)
	require.Equal(t, 3, recoveryCodeCount(t, userID))
}

type recoveryValidateResult struct {
	ok  bool
	err error
}

func concurrentValidate(t *testing.T, userID uint, codes []string) []recoveryValidateResult {
	t.Helper()
	start := make(chan struct{})
	results := make([]recoveryValidateResult, len(codes))
	var wg sync.WaitGroup
	for i, code := range codes {
		totp, err := GetTOTPByUserID(userID)
		require.NoError(t, err)
		wg.Add(1)
		go func(i int, totp *TOTP, code string) {
			defer wg.Done()
			<-start
			ok, err := totp.ValidateRecoveryCode(code)
			results[i] = recoveryValidateResult{ok: ok, err: err}
		}(i, totp, code)
	}
	close(start)
	wg.Wait()
	return results
}

func TestRecoveryCodeConcurrentSameCodeSucceedsOnce(t *testing.T) {
	setupActivityTestDB(t)
	defer func() { _ = Close() }()

	userID, codes := createRecoveryCodeFixture(t)
	results := concurrentValidate(t, userID, []string{codes[0], codes[0]})

	successes := 0
	for _, result := range results {
		require.NoError(t, result.err)
		if result.ok {
			successes++
		}
	}
	require.Equal(t, 1, successes, "the same recovery code must be accepted at most once")
	require.Equal(t, 4, recoveryCodeCount(t, userID))
}

func TestRecoveryCodeConcurrentDifferentCodesBothConsumed(t *testing.T) {
	setupActivityTestDB(t)
	defer func() { _ = Close() }()

	userID, codes := createRecoveryCodeFixture(t)
	results := concurrentValidate(t, userID, []string{codes[0], codes[1]})
	for _, result := range results {
		require.NoError(t, result.err)
		require.True(t, result.ok, "both different unused codes must be accepted")
	}
	require.Equal(t, 3, recoveryCodeCount(t, userID))

	fresh, err := GetTOTPByUserID(userID)
	require.NoError(t, err)
	for _, code := range codes[:2] {
		ok, err := fresh.ValidateRecoveryCode(code)
		require.NoError(t, err)
		require.False(t, ok, "a code consumed concurrently must not become reusable")
	}
}
