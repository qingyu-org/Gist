package settings

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRetentionSettingDefinitions(t *testing.T) {
	require.Contains(t, Categories(), CategoryRetention)

	keys := []string{
		KeyRetentionNotificationsDays,
		KeyRetentionModerationDays,
		KeyRetentionAuditDays,
		KeyRetentionInvitationsDays,
		KeyRetentionActivityDays,
		KeyRetentionSessionsDays,
	}
	for _, key := range keys {
		d, ok := Define(key)
		require.Truef(t, ok, "missing definition for %s", key)
		require.Equal(t, CategoryRetention, d.Category)
		require.Equal(t, KindInt, d.Kind)
		require.Equal(t, "settings.unit.days", d.Unit)
		require.NoError(t, Validate(key, d.Default))
		require.NoError(t, Validate(key, "0"), "0 must disable pruning")
		require.Error(t, Validate(key, "-1"))
		require.Error(t, Validate(key, "99999"))
	}
}

func TestRetentionAccessors(t *testing.T) {
	old := values.Load()
	t.Cleanup(func() { values.Store(old) })

	values.Store(&map[string]string{
		KeyRetentionNotificationsDays: "30",
		KeyRetentionModerationDays:    "0",
		KeyRetentionAuditDays:         "not-a-number",
		KeyRetentionInvitationsDays:   "-5",
		KeyRetentionActivityDays:      "400",
		KeyRetentionSessionsDays:      "10",
	})

	require.Equal(t, 30*24*time.Hour, RetentionNotifications())
	require.Equal(t, time.Duration(0), RetentionModeration())
	require.Equal(t, 90*24*time.Hour, RetentionAuditLogs(), "invalid values fall back to the default")
	require.Equal(t, time.Duration(0), RetentionInvitations(), "negative values never prune")
	require.Equal(t, 400*24*time.Hour, RetentionActivity())
	require.Equal(t, 10*24*time.Hour, RetentionSessions())
}
