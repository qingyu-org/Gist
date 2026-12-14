package admin

import (
	"github.com/qingyu-org/Gist/internal/actions"
	"github.com/qingyu-org/Gist/internal/config"
	"github.com/qingyu-org/Gist/internal/web/context"
)

// actionView is the template model for a single row on the admin actions page.
type actionView struct {
	Path     string // POST endpoint suffix under /admin, e.g. "sync-fs"
	LabelKey string // i18n key for the action's label
	Icon     string // icon key rendered by the template
	Running  bool   // currently in progress in this instance
	Periodic bool   // also runs automatically on a schedule
	Spec     string // raw schedule spec, e.g. "@every 72h"; "" if not periodic
	Confirm  bool   // asks for confirmation, because the action deletes data
}

// adminActions lists every action shown on the actions page, in display order.
// The Path values match the POST routes registered in the router.
var adminActions = []struct {
	Type    int
	Path    string
	Key     string
	Icon    string
	Confirm bool
}{
	{actions.SyncReposFromFS, "sync-fs", "admin.actions.sync-fs", "folder", true},
	{actions.SyncReposFromDB, "sync-db", "admin.actions.sync-db", "database", true},
	{actions.GitGcRepos, "gc-repos", "admin.actions.git-gc", "trash", false},
	{actions.SyncGistPreviews, "sync-previews", "admin.actions.sync-previews", "eye", false},
	{actions.ResetHooks, "reset-hooks", "admin.actions.reset-hooks", "link", false},
	{actions.IndexGists, "index-gists", "admin.actions.index-gists", "search", false},
	{actions.SyncGistLanguages, "sync-languages", "admin.actions.sync-gist-languages", "language", false},
	{actions.DeleteExpiredGists, "delete-expired-gists", "admin.actions.delete-expired-gists", "calendar", true},
	{actions.SyncSSHKeys, "sync-ssh-keys", "admin.actions.sync-ssh-keys", "key", false},
	{actions.BackfillActivity, "backfill-activity", "admin.actions.backfill-activity", "activity", false},
	{actions.PruneRecords, "prune-records", "admin.actions.prune-records", "archive", true},
}

func AdminActions(ctx *context.Context) error {
	ctx.SetData("htmlTitle", ctx.TrH("admin.actions")+" - "+ctx.TrH("admin.admin_panel"))
	ctx.SetData("adminHeaderPage", "actions")

	manageSSHKeys := config.C.SshManagesAuthorizedKeys()

	views := make([]actionView, 0, len(adminActions))
	anyRunning := false
	for _, a := range adminActions {
		// The authorized_keys action is only relevant when QingyuGist manages the file.
		if a.Type == actions.SyncSSHKeys && !manageSSHKeys {
			continue
		}

		running := actions.IsRunning(a.Type)
		if running {
			anyRunning = true
		}

		views = append(views, actionView{
			Path:     a.Path,
			LabelKey: a.Key,
			Icon:     a.Icon,
			Running:  running,
			Periodic: actions.IsPeriodic(a.Type),
			Spec:     actions.Spec(a.Type),
			Confirm:  a.Confirm,
		})
	}

	ctx.SetData("actions", views)
	ctx.SetData("anyRunning", anyRunning)
	// Set when arriving right after triggering a run: keeps the list polling for
	// a moment even if the goroutine hasn't flipped the running flag yet.
	ctx.SetData("pollNow", ctx.QueryParam("run") == "1")
	return ctx.Html("admin_actions.html")
}

func AdminSyncReposFromFS(ctx *context.Context) error {
	return runAdminAction(ctx, actions.SyncReposFromFS, "flash.admin.sync-fs")
}

func AdminSyncReposFromDB(ctx *context.Context) error {
	return runAdminAction(ctx, actions.SyncReposFromDB, "flash.admin.sync-db")
}

func AdminGcRepos(ctx *context.Context) error {
	return runAdminAction(ctx, actions.GitGcRepos, "flash.admin.git-gc")
}

func AdminSyncGistPreviews(ctx *context.Context) error {
	return runAdminAction(ctx, actions.SyncGistPreviews, "flash.admin.sync-previews")
}

func AdminResetHooks(ctx *context.Context) error {
	return runAdminAction(ctx, actions.ResetHooks, "flash.admin.reset-hooks")
}

func AdminIndexGists(ctx *context.Context) error {
	return runAdminAction(ctx, actions.IndexGists, "flash.admin.index-gists")
}

func AdminSyncGistLanguages(ctx *context.Context) error {
	return runAdminAction(ctx, actions.SyncGistLanguages, "flash.admin.sync-gist-languages")
}

func AdminDeleteExpiredGists(ctx *context.Context) error {
	return runAdminAction(ctx, actions.DeleteExpiredGists, "flash.admin.delete-expired-gists")
}

func AdminSyncSSHKeys(ctx *context.Context) error {
	return runAdminAction(ctx, actions.SyncSSHKeys, "flash.admin.sync-ssh-keys")
}

func AdminBackfillActivity(ctx *context.Context) error {
	return runAdminAction(ctx, actions.BackfillActivity, "flash.admin.backfill-activity")
}

func AdminPruneRecords(ctx *context.Context) error {
	return runAdminAction(ctx, actions.PruneRecords, "flash.admin.prune-records")
}

func actionPath(actionType int) string {
	for _, a := range adminActions {
		if a.Type == actionType {
			return a.Path
		}
	}
	return ""
}

func runAdminAction(ctx *context.Context, actionType int, legacyFlashKey string) error {
	recordAudit(ctx, "action.run", actionPath(actionType), "")
	go actions.RunOnce(actionType)
	if ctx.QueryParam("legacy") == "1" {
		ctx.AddFlash(ctx.Tr(legacyFlashKey), "success")
		return ctx.RedirectTo("/admin")
	}
	// The task itself runs in the background, so the only honest confirmation is
	// that it has been started; the list keeps polling until it reports idle.
	ctx.AddFlash(ctx.Tr("admin.actions.started"), "success")
	return ctx.RedirectTo("/admin/actions?run=1")
}
