package admin_test

import (
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/qingyu-org/Gist/internal/db"
	webtest "github.com/qingyu-org/Gist/internal/web/test"
	"github.com/stretchr/testify/require"
)

func TestAdminAuditLog(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Login(t, "thomas")

	// Creating an invitation records the action but never the invite code.
	s.Request(t, "POST", "/admin/invitations", url.Values{
		"nbMax": {"5"},
	}, 302)
	invitation, err := db.GetInvitationByID(1)
	require.NoError(t, err)

	entries, err := db.GetAuditLogs(10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "invitation.create", entries[0].Action)
	require.Equal(t, "thomas", entries[0].ActorName)
	require.Equal(t, "invitation#1", entries[0].Target)
	require.Equal(t, "max-uses=5", entries[0].Detail)
	require.NotContains(t, entries[0].Detail, invitation.Code)
	require.NotContains(t, entries[0].Target, invitation.Code)

	// A setting change records the key, never its value.
	s.Request(t, "PUT", "/admin/settings", url.Values{
		"key":   {"site.name"},
		"value": {"Audit Test Site"},
	}, 200)
	entries, err = db.GetAuditLogs(10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "settings.update", entries[0].Action)
	require.Equal(t, "site.name", entries[0].Target)
	require.Empty(t, entries[0].Detail)

	// A hostile title in a notice is stored as data and escaped when rendered.
	s.Request(t, "POST", "/admin/notifications", url.Values{
		"title": {"<script>alert(1)</script>"},
		"body":  {"notice body"},
	}, 302)
	resp := s.Request(t, "GET", "/admin/audit", nil, 200)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	page := string(body)
	require.Contains(t, page, "notification.create")
	require.NotContains(t, page, "<script>alert(1)</script>")
	require.Contains(t, page, "&lt;script&gt;alert(1)&lt;/script&gt;")
}

func TestAdminAuditRecordsDeletes(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Register(t, "nonadmin")
	s.Login(t, "thomas")

	s.Request(t, "POST", "/admin/invitations", url.Values{"nbMax": {"2"}}, 302)
	s.Request(t, "POST", "/admin/invitations/1/delete", nil, 302)

	entries, err := db.GetAuditLogs(10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "invitation.delete", entries[0].Action)
	require.Equal(t, "invitation#1", entries[0].Target)
	require.NotEmpty(t, entries[0].IP)
}

func TestAdminAuditPagination(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	for i := 0; i < 35; i++ {
		require.NoError(t, db.RecordAudit(&db.AuditLog{Action: "test.action"}))
	}

	s.Login(t, "thomas")
	s.Request(t, "GET", "/admin/audit", nil, 200)
	s.Request(t, "GET", "/admin/audit?page=2", nil, 200)
	s.Request(t, "GET", "/admin/audit?page=3", nil, 404)

	resp := s.Request(t, "GET", "/admin/audit", nil, 200)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.True(t, strings.Contains(string(body), "test.action"))
}
