package actions_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qingyu-org/Gist/internal/actions"
	"github.com/qingyu-org/Gist/internal/config"
	"github.com/qingyu-org/Gist/internal/db"
	"github.com/qingyu-org/Gist/internal/settings"
	webtest "github.com/qingyu-org/Gist/internal/web/test"
	"github.com/stretchr/testify/require"
)

// TestPruneRecordsActionRespectsSettings drives the scheduled retention
// action through the settings an administrator can change: expired records of
// an enabled kind are removed, recent rows survive, and a retention of 0 keeps
// a kind forever.
func TestPruneRecordsActionRespectsSettings(t *testing.T) {
	webtest.Setup(t)
	defer webtest.Teardown(t)

	now := time.Now()
	old := now.Add(-40 * 24 * time.Hour)
	recent := now.Add(-24 * time.Hour)

	for _, setting := range []struct{ key, value string }{
		{settings.KeyRetentionModerationDays, "30"},
		{settings.KeyRetentionAuditDays, "30"},
		{settings.KeyRetentionActivityDays, "30"},
		{settings.KeyRetentionSessionsDays, "30"},
		{settings.KeyRetentionInvitationsDays, "0"},
	} {
		require.NoError(t, settings.Set(setting.key, setting.value))
	}

	require.NoError(t, db.RecordModerationReview(&db.ModerationReview{Result: "approved", AttemptedAt: old.Unix()}))
	require.NoError(t, db.RecordModerationReview(&db.ModerationReview{Result: "approved", AttemptedAt: recent.Unix()}))
	require.NoError(t, db.RecordAudit(&db.AuditLog{Action: "user.delete", CreatedAt: old.Unix()}))
	require.NoError(t, db.RecordAudit(&db.AuditLog{Action: "user.delete", CreatedAt: recent.Unix()}))

	oldDay := old.Format("2006-01-02")
	newDay := recent.Format("2006-01-02")
	require.NoError(t, db.SetActivityDay(1, oldDay, 1))
	require.NoError(t, db.SetActivityDay(1, newDay, 1))

	oldInvitation := &db.Invitation{ExpiresAt: old.Unix()}
	require.NoError(t, oldInvitation.Create())

	sessionsDir := filepath.Join(config.GetHomeDir(), "sessions")
	writeSession := func(name string, mtime time.Time) {
		path := filepath.Join(sessionsDir, name)
		require.NoError(t, os.WriteFile(path, []byte("x"), 0600))
		require.NoError(t, os.Chtimes(path, mtime, mtime))
	}
	writeSession("session_stale", old)
	writeSession("session_fresh", recent)
	writeSession("session-encrypt.key", now.Add(-400*24*time.Hour))
	writeSession("unrelated.txt", now.Add(-400*24*time.Hour))

	actions.RunOnce(actions.PruneRecords)

	reviews, err := db.GetModerationReviews(10, 0)
	require.NoError(t, err)
	require.Len(t, reviews, 1)
	require.Equal(t, recent.Unix(), reviews[0].AttemptedAt)

	total, err := db.CountAuditLogs()
	require.NoError(t, err)
	require.Equal(t, int64(1), total)

	totals, err := db.GetActivityTotals(1)
	require.NoError(t, err)
	require.Equal(t, int64(1), totals, "the old day counter was pruned; the recent one survives")

	invitations, err := db.GetAllInvitations()
	require.NoError(t, err)
	require.Len(t, invitations, 1, "retention 0 keeps expired invitations")

	_, err = os.Stat(filepath.Join(sessionsDir, "session_stale"))
	require.ErrorIs(t, err, os.ErrNotExist)
	for _, kept := range []string{"session_fresh", "session-encrypt.key", "unrelated.txt"} {
		_, err := os.Stat(filepath.Join(sessionsDir, kept))
		require.NoErrorf(t, err, "expected %s to be kept", kept)
	}
}
