package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestTOTPStepMigrationAllowsLegacyAccounts reproduces a database created
// before TOTP replay protection existed. After the upgrade its rows carry no
// last_used_step; a correct passcode must still complete sign-in and the
// consumed step must still reject a replay.
func TestTOTPStepMigrationAllowsLegacyAccounts(t *testing.T) {
	setupActivityTestDB(t)
	defer func() { _ = Close() }()

	user := &User{Username: "legacy", Password: "x", CreatedAt: time.Now().Unix()}
	require.NoError(t, user.Create())

	// Rewind the schema to a database created before LastUsedStep existed.
	require.NoError(t, db.Migrator().DropTable(&TOTP{}))
	require.NoError(t, db.Exec(`CREATE TABLE totps (
		id integer PRIMARY KEY AUTOINCREMENT,
		user_id integer,
		secret text,
		recovery_codes json,
		created_at integer,
		last_used_at integer
	)`).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO totps (user_id, secret, recovery_codes, created_at, last_used_at) VALUES (?, ?, ?, ?, ?)`,
		user.ID, "legacy-secret", []byte("[]"), time.Now().Unix(), 0,
	).Error)
	require.NoError(t, db.Model(&MigrationVersion{}).Where("1 = 1").Update("version", 8).Error)

	// Upgrading runs AutoMigrate (adds the column) and migration 9 (backfills
	// legacy rows).
	require.NoError(t, Setup("opengist.db"))

	var nulls int64
	require.NoError(t, db.Model(&TOTP{}).Where("last_used_step IS NULL").Count(&nulls).Error)
	require.Zero(t, nulls, "legacy TOTP rows must get a usable last_used_step")

	legacy, err := GetTOTPByUserID(user.ID)
	require.NoError(t, err)
	require.Zero(t, legacy.LastUsedStep)

	consumed, err := legacy.ConsumeStep(1000)
	require.NoError(t, err)
	require.True(t, consumed, "a legacy TOTP account must be able to complete sign-in")
	replayed, err := legacy.ConsumeStep(1000)
	require.NoError(t, err)
	require.False(t, replayed, "the same step must be rejected after consumption")

	// Even if a row still carries NULL (for example a row written between the
	// column creation and the migration), consuming a step still works.
	require.NoError(t, db.Model(&TOTP{}).Where("id = ?", legacy.ID).UpdateColumn("last_used_step", nil).Error)
	legacy.LastUsedStep = 0
	consumed, err = legacy.ConsumeStep(1001)
	require.NoError(t, err)
	require.True(t, consumed)
}
