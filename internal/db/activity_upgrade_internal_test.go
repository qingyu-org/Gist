package db

import (
	"io"
	"testing"
	"time"

	"github.com/qingyu-org/Gist/internal/config"
	"github.com/stretchr/testify/require"
)

// setupActivityTestDB creates a fresh database in a throwaway home and closes
// it when the test ends.
func setupActivityTestDB(t *testing.T) {
	t.Helper()
	require.NoError(t, config.InitConfig(io.Discard))
	config.C.QingyuGistHome = t.TempDir()
	config.C.LogLevel = "warn"
	require.NoError(t, Setup("opengist.db"))
}

func createActivityFixture(t *testing.T, username string, createdAt time.Time) *User {
	t.Helper()
	user := &User{Username: username, Password: "x", CreatedAt: time.Now().Unix()}
	require.NoError(t, user.Create())
	gist := &Gist{
		Uuid:      "uuid-" + username,
		URL:       "gist-" + username,
		UserID:    user.ID,
		CreatedAt: createdAt.Unix(),
		UpdatedAt: createdAt.Unix(),
	}
	require.NoError(t, gist.Create())
	return user
}

// TestActivityUpgradeBackfillsLegacyGists reproduces the missing history on
// instances upgraded from a release that had gists but no activity counters.
// Restarting with the current code must scan the existing gists once and
// record them for the heatmaps, and must not lower counters that are already
// stored. A further restart must leave the values as they are.
func TestActivityUpgradeBackfillsLegacyGists(t *testing.T) {
	setupActivityTestDB(t)
	defer func() { _ = Close() }()

	legacyDay := time.Now().AddDate(0, 0, -30)
	alice := createActivityFixture(t, "alice", legacyDay)
	createActivityFixture(t, "bob", legacyDay)
	// A gist outside the 371-day heatmap window must not make the window show
	// activity, but the upgrade still has to cope with it.
	createActivityFixture(t, "carol", time.Now().AddDate(-2, 0, 0))

	// An instance written by an older release has neither a migration marker
	// for activity backfill nor any rows in the counters table.
	require.NoError(t, ResetAllActivity())
	require.NoError(t, db.Model(&MigrationVersion{}).Where("1 = 1").Update("version", 7).Error)

	// A device that upgraded with a counter already above the number of gists
	// it can see (for example because the same day had edits) must keep it.
	existingDay := legacyDay.AddDate(0, 0, -1).Format("2006-01-02")
	require.NoError(t, SetActivityDay(alice.ID, existingDay, 5))

	// Restart the way the server does when it is upgraded.
	require.NoError(t, Setup("opengist.db"))

	day := legacyDay.Format("2006-01-02")
	global, err := GetUserActivity(0, day, day)
	require.NoError(t, err)
	require.Len(t, global, 1, "the historical gists were not recorded for the whole instance")
	require.Equal(t, 2, global[0].Count)

	mine, err := GetUserActivity(alice.ID, day, day)
	require.NoError(t, err)
	require.Len(t, mine, 1, "the historical gist of one user was not recorded")
	require.Equal(t, 1, mine[0].Count)

	total, err := GetUserActivity(alice.ID, existingDay, existingDay)
	require.NoError(t, err)
	require.Len(t, total, 1, "an existing counter was removed by the upgrade")
	require.GreaterOrEqual(t, total[0].Count, 5, "the upgrade must not lower an existing counter")

	// A second restart must not scan or accumulate again.
	before, err := GetActivityTotals(0)
	require.NoError(t, err)
	require.NoError(t, Setup("opengist.db"))
	after, err := GetActivityTotals(0)
	require.NoError(t, err)
	require.Equal(t, before, after, "a later restart recorded the historical gists a second time")
}
