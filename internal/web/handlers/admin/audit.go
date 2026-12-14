package admin

import (
	"strings"

	"github.com/qingyu-org/Gist/internal/db"
	"github.com/qingyu-org/Gist/internal/settings"
	"github.com/qingyu-org/Gist/internal/web/context"
	"github.com/qingyu-org/Gist/internal/web/handlers"
	"github.com/rs/zerolog/log"
)

const maxAuditDetailRunes = 2000

// truncateRunes caps a value at max runes without splitting a multi-byte
// character, keeping audit rows bounded no matter how long a title or e-mail
// supplied by a user is.
func truncateRunes(value string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

// recordAudit appends an entry to the admin audit log. It is best-effort: a
// failure to write the log is logged but never fails the administrator's
// action. Callers must pass only non-secret metadata (keys, names, ids).
func recordAudit(ctx *context.Context, action, target, detail string) {
	entry := &db.AuditLog{
		Action: truncateRunes(strings.TrimSpace(action), 64),
		Target: truncateRunes(strings.TrimSpace(target), 255),
		Detail: truncateRunes(strings.TrimSpace(detail), maxAuditDetailRunes),
		IP:     truncateRunes(strings.TrimSpace(ctx.RealIP()), 64),
	}
	if ctx.User != nil {
		entry.ActorID = ctx.User.ID
		entry.ActorName = truncateRunes(ctx.User.Username, 64)
	}
	if err := db.RecordAudit(entry); err != nil {
		log.Warn().Err(err).Msg("Could not record audit log")
	}
}

// AdminAudit lists the administrative actions recorded so far, newest first.
func AdminAudit(ctx *context.Context) error {
	ctx.SetData("htmlTitle", ctx.TrH("admin.audit.title")+" - "+ctx.TrH("admin.admin_panel"))
	ctx.SetData("adminHeaderPage", "audit")

	pageInt := handlers.GetPage(ctx)
	entries, err := db.GetAuditLogs(adminPageSize+1, (pageInt-1)*adminPageSize)
	if err != nil {
		return ctx.ErrorRes(500, "Cannot get audit logs", err)
	}

	if err := handlers.Paginate(ctx, entries, pageInt, adminPageSize, "entries", "admin/audit", 2, nil); err != nil {
		return ctx.ErrorRes(404, ctx.Tr("error.page-not-found"), nil)
	}

	total, err := db.CountAuditLogs()
	if err != nil {
		total = 0
	}
	ctx.SetData("auditTotal", total)
	ctx.SetData("auditRetentionDays", settings.Int(settings.KeyRetentionAuditDays))
	return ctx.Html("admin_audit.html")
}
