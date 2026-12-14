package db

import "time"

// AuditLog is one administrative action, kept so changes made through the admin
// panel can be traced after the fact. Details must never contain secrets
// (passwords, tokens, invitation codes or setting values); write only what
// changed, not the value it was changed to.
type AuditLog struct {
	ID        uint   `gorm:"primaryKey"`
	ActorID   uint   `gorm:"index"`
	ActorName string `gorm:"size:64"`
	Action    string `gorm:"size:64;index"`
	Target    string `gorm:"size:255"`
	Detail    string `gorm:"type:text"`
	IP        string `gorm:"size:64"`
	CreatedAt int64  `gorm:"index"`
}

func (AuditLog) TableName() string { return "audit_logs" }

// RecordAudit stores one entry, stamping the current time when unset.
func RecordAudit(entry *AuditLog) error {
	if entry.CreatedAt == 0 {
		entry.CreatedAt = time.Now().Unix()
	}
	return db.Create(entry).Error
}

// GetAuditLogs returns the newest entries first.
func GetAuditLogs(limit, offset int) ([]*AuditLog, error) {
	rows := make([]*AuditLog, 0, limit)
	err := db.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, err
}

// CountAuditLogs returns the number of stored entries.
func CountAuditLogs() (int64, error) {
	var total int64
	err := db.Model(&AuditLog{}).Count(&total).Error
	return total, err
}

// PruneAuditLogs removes entries older than the given unix timestamp in
// bounded batches and returns how many rows were deleted.
func PruneAuditLogs(before int64) (int64, error) {
	return deleteInBatches(&AuditLog{}, "created_at", before)
}
