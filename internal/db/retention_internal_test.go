package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPruneRetention(t *testing.T) {
	setupActivityTestDB(t)
	defer func() { _ = Close() }()

	now := time.Now()
	old := now.Add(-40 * 24 * time.Hour).Unix()
	recent := now.Add(-24 * time.Hour).Unix()
	cutoff := now.Add(-30 * 24 * time.Hour).Unix()

	// Notifications: one old and one recent, plus read rows and an orphaned
	// read whose notification is gone.
	oldN := &Notification{Kind: "broadcast", Title: "old", CreatedAt: old}
	newN := &Notification{Kind: "broadcast", Title: "new", CreatedAt: recent}
	require.NoError(t, db.Create(oldN).Error)
	require.NoError(t, db.Create(newN).Error)
	require.NoError(t, db.Create(&NotificationRead{UserID: 1, NotificationID: oldN.ID, ReadAt: old}).Error)
	require.NoError(t, db.Create(&NotificationRead{UserID: 2, NotificationID: newN.ID, ReadAt: recent}).Error)
	require.NoError(t, db.Create(&NotificationRead{UserID: 3, NotificationID: 999999, ReadAt: old}).Error)

	// A single broadcast can have read records for more accounts than one
	// batch; its reads (and the orphaned reads below) must still be pruned in
	// bounded steps rather than in one DELETE whose size follows the user count.
	bigOld := &Notification{Kind: "broadcast", Title: "big", CreatedAt: old}
	require.NoError(t, db.Create(bigOld).Error)
	bigReads := make([]NotificationRead, 0, pruneBatchSize+37)
	for i := 0; i < pruneBatchSize+37; i++ {
		bigReads = append(bigReads, NotificationRead{
			UserID:         uint(1000 + i),
			NotificationID: bigOld.ID,
			ReadAt:         old,
		})
	}
	require.NoError(t, db.CreateInBatches(&bigReads, 100).Error)
	orphanReads := make([]NotificationRead, 0, pruneBatchSize+12)
	for i := 0; i < pruneBatchSize+12; i++ {
		orphanReads = append(orphanReads, NotificationRead{
			UserID:         uint(100000 + i),
			NotificationID: 777777,
			ReadAt:         old,
		})
	}
	require.NoError(t, db.CreateInBatches(&orphanReads, 100).Error)

	// More old notifications than one prune batch, to exercise the loop.
	batch := make([]Notification, 0, pruneBatchSize+3)
	for i := 0; i < pruneBatchSize+3; i++ {
		batch = append(batch, Notification{Kind: "system", Title: "batch", CreatedAt: old})
	}
	require.NoError(t, db.CreateInBatches(&batch, 100).Error)

	require.NoError(t, RecordModerationReview(&ModerationReview{Result: "approved", AttemptedAt: old}))
	require.NoError(t, RecordModerationReview(&ModerationReview{Result: "approved", AttemptedAt: recent}))

	oldDay := now.Add(-40 * 24 * time.Hour).Format("2006-01-02")
	newDay := now.Add(-24 * time.Hour).Format("2006-01-02")
	require.NoError(t, SetActivityDay(1, oldDay, 3))
	require.NoError(t, SetActivityDay(1, newDay, 5))

	require.NoError(t, RecordAudit(&AuditLog{Action: "user.delete", CreatedAt: old}))
	require.NoError(t, RecordAudit(&AuditLog{Action: "user.delete", CreatedAt: recent}))

	oldInv := &Invitation{ExpiresAt: old}
	newInv := &Invitation{ExpiresAt: recent}
	require.NoError(t, oldInv.Create())
	require.NoError(t, newInv.Create())

	notifications, reads, err := PruneNotifications(cutoff)
	require.NoError(t, err)
	require.Equal(t, int64(pruneBatchSize+5), notifications)
	require.Equal(t, int64(2*pruneBatchSize+51), reads,
		"old reads, the large broadcast's reads and the orphaned reads are all removed")

	remaining := make([]Notification, 0)
	require.NoError(t, db.Find(&remaining).Error)
	require.Len(t, remaining, 1)
	require.Equal(t, newN.ID, remaining[0].ID)

	remainingReads := make([]NotificationRead, 0)
	require.NoError(t, db.Find(&remainingReads).Error)
	require.Len(t, remainingReads, 1)
	require.Equal(t, newN.ID, remainingReads[0].NotificationID)

	// A second prune is a no-op.
	notifications, reads, err = PruneNotifications(cutoff)
	require.NoError(t, err)
	require.Zero(t, notifications)
	require.Zero(t, reads)

	n, err := PruneModerationReviews(cutoff)
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	reviews, err := GetModerationReviews(10, 0)
	require.NoError(t, err)
	require.Len(t, reviews, 1)

	n, err = PruneActivityBefore(now.Add(-30 * 24 * time.Hour).Format("2006-01-02"))
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	oldRows, err := GetUserActivity(1, oldDay, oldDay)
	require.NoError(t, err)
	require.Empty(t, oldRows)
	newRows, err := GetUserActivity(1, newDay, newDay)
	require.NoError(t, err)
	require.Len(t, newRows, 1)

	n, err = PruneAuditLogs(cutoff)
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	total, err := CountAuditLogs()
	require.NoError(t, err)
	require.Equal(t, int64(1), total)

	n, err = PruneInvitations(cutoff)
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	invitations, err := GetAllInvitations()
	require.NoError(t, err)
	require.Len(t, invitations, 1)
	require.Equal(t, newInv.ID, invitations[0].ID)
}
