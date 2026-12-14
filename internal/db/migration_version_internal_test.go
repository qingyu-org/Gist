package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestMigrationVersionSaveFailureIsRetried makes the migration version row
// un-updatable, the way a rejected write would. The migration's data and its
// version must be committed together: Setup must fail instead of reporting
// success, the partially written data must be rolled back, and the next Setup
// must apply the migration and record its version once.
func TestMigrationVersionSaveFailureIsRetried(t *testing.T) {
	setupActivityTestDB(t)
	defer func() { _ = Close() }()

	legacyDay := time.Now().AddDate(0, 0, -30)
	createActivityFixture(t, "alice", legacyDay)

	// An instance at the last released version, with no activity rows yet.
	require.NoError(t, ResetAllActivity())
	require.NoError(t, db.Model(&MigrationVersion{}).Where("1 = 1").Update("version", 7).Error)

	// Reject every update of the migration version row, as a failing write
	// would. The migration itself must run in a transaction that is rolled
	// back when the version cannot be stored.
	require.NoError(t, db.Exec(`CREATE TRIGGER fail_migration_version_update
		BEFORE UPDATE ON migration_versions
		BEGIN SELECT RAISE(ABORT, 'version update blocked'); END;`).Error)

	err := Setup("opengist.db")
	require.Error(t, err, "a version row that cannot be persisted must make Setup fail")
	require.NoError(t, db.Exec(`DROP TRIGGER fail_migration_version_update`).Error)

	day := legacyDay.Format("2006-01-02")
	global, err := GetUserActivity(0, day, day)
	require.NoError(t, err)
	require.Empty(t, global, "the migration data was committed although its version could not be stored")

	var version MigrationVersion
	require.NoError(t, db.First(&version).Error)
	require.Equal(t, uint(7), version.Version, "the failed upgrade must keep the old migration version so it retries")

	// Once the cause is gone the next start must apply the migration and
	// persist its version.
	require.NoError(t, Setup("opengist.db"))

	global, err = GetUserActivity(0, day, day)
	require.NoError(t, err)
	require.Len(t, global, 1, "the retried upgrade did not record the historical gist")
	require.Equal(t, 1, global[0].Count)

	require.NoError(t, db.First(&version).Error)
	require.Equal(t, uint(10), version.Version)

	// A further start must not scan or accumulate again.
	before, err := GetActivityTotals(0)
	require.NoError(t, err)
	require.NoError(t, Setup("opengist.db"))
	after, err := GetActivityTotals(0)
	require.NoError(t, err)
	require.Equal(t, before, after, "a later restart recorded the historical gists a second time")
}
