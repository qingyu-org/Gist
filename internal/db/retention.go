package db

// pruneBatchSize bounds how many rows one DELETE statement touches, so pruning
// a large backlog never holds a long write transaction or exceeds the bind
// parameter limit of any supported driver.
const pruneBatchSize = 500

// deleteInBatches deletes rows of model whose column is older than the cutoff,
// one bounded batch at a time. model and column are compile-time constants
// from callers below; all values go through bind parameters.
func deleteInBatches(model any, column string, before any) (int64, error) {
	var total int64
	for {
		var ids []uint
		if err := db.Model(model).
			Where(column+" < ?", before).
			Order("id").
			Limit(pruneBatchSize).
			Pluck("id", &ids).Error; err != nil {
			return total, err
		}
		if len(ids) == 0 {
			return total, nil
		}

		res := db.Where("id IN ?", ids).Delete(model)
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if len(ids) < pruneBatchSize {
			return total, nil
		}
	}
}

// notificationReadKey identifies one per-user read record for batched orphan
// cleanup.
type notificationReadKey struct {
	UserID         uint
	NotificationID uint
}

// PruneNotifications removes notifications created before the given unix
// timestamp, together with their per-user read records. Orphaned read rows
// (whose notification no longer exists) are removed as well, so deleting a
// single notification through older code paths cannot leak rows forever.
//
// Every DELETE is bounded by pruneBatchSize actual rows: one broadcast can
// have read records for every account, so deleting reads by notification id
// alone would let a single DELETE grow with the user count. Reads are therefore
// removed in batches of user ids per notification, and orphaned reads are
// selected as bounded (user_id, notification_id) keys before deletion.
func PruneNotifications(before int64) (notifications, reads int64, err error) {
	for {
		var ids []uint
		if err = db.Model(&Notification{}).
			Where("created_at < ?", before).
			Order("id").
			Limit(pruneBatchSize).
			Pluck("id", &ids).Error; err != nil {
			return
		}
		if len(ids) == 0 {
			break
		}

		for _, notificationID := range ids {
			for {
				var userIDs []uint
				if err = db.Model(&NotificationRead{}).
					Where("notification_id = ?", notificationID).
					Order("user_id").
					Limit(pruneBatchSize).
					Pluck("user_id", &userIDs).Error; err != nil {
					return
				}
				if len(userIDs) == 0 {
					break
				}
				res := db.Where("notification_id = ? AND user_id IN ?", notificationID, userIDs).
					Delete(&NotificationRead{})
				if res.Error != nil {
					err = res.Error
					return
				}
				reads += res.RowsAffected
			}
		}

		res := db.Where("id IN ?", ids).Delete(&Notification{})
		if res.Error != nil {
			err = res.Error
			return
		}
		notifications += res.RowsAffected
		if len(ids) < pruneBatchSize {
			break
		}
	}

	for {
		var keys []notificationReadKey
		if err = db.Model(&NotificationRead{}).
			Select("user_id", "notification_id").
			Where("NOT EXISTS (SELECT 1 FROM notifications WHERE notifications.id = notification_reads.notification_id)").
			Order("notification_id, user_id").
			Limit(pruneBatchSize).
			Scan(&keys).Error; err != nil {
			return
		}
		if len(keys) == 0 {
			break
		}

		byNotification := make(map[uint][]uint)
		for _, key := range keys {
			byNotification[key.NotificationID] = append(byNotification[key.NotificationID], key.UserID)
		}
		var deleted int64
		for notificationID, userIDs := range byNotification {
			res := db.Where("notification_id = ? AND user_id IN ?", notificationID, userIDs).
				Delete(&NotificationRead{})
			if res.Error != nil {
				err = res.Error
				return
			}
			reads += res.RowsAffected
			deleted += res.RowsAffected
		}
		if len(keys) < pruneBatchSize || deleted == 0 {
			break
		}
	}

	return
}

// PruneModerationReviews removes review attempts older than the given unix
// timestamp.
func PruneModerationReviews(before int64) (int64, error) {
	return deleteInBatches(&ModerationReview{}, "attempted_at", before)
}

// PruneActivityBefore removes daily contribution counters earlier than the
// given YYYY-MM-DD day. Day strings sort lexicographically in ISO form.
func PruneActivityBefore(day string) (int64, error) {
	return deleteInBatches(&Activity{}, "day", day)
}

// PruneInvitations removes invitations that expired before the given unix
// timestamp.
func PruneInvitations(before int64) (int64, error) {
	return deleteInBatches(&Invitation{}, "expires_at", before)
}
