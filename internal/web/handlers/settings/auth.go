package settings

import (
	"strconv"
	"time"

	passwordpkg "github.com/qingyu-org/Gist/internal/auth/password"
	"github.com/qingyu-org/Gist/internal/db"
	"github.com/qingyu-org/Gist/internal/i18n"
	"github.com/qingyu-org/Gist/internal/ratelimit"
	"github.com/qingyu-org/Gist/internal/validator"
	"github.com/qingyu-org/Gist/internal/web/context"
)

// passwordChangeFailures slows down guessing the current password from a
// stolen session. It is keyed by account ID and only counts wrong current
// passwords, not validation errors on the new one.
var passwordChangeFailures = ratelimit.New(5, 15*time.Minute)

func settingsAuthRedirect(ctx *context.Context) error {
	if ctx.FormValue("_legacy_account") == "1" {
		return ctx.RedirectTo("/settings")
	}
	return ctx.RedirectTo("/settings/authentication")
}

func PasskeyDelete(ctx *context.Context) error {
	user := ctx.User
	keyId, err := strconv.Atoi(ctx.Param("id"))
	if err != nil {
		return ctx.RedirectTo("/settings/authentication")
	}

	passkey, err := db.GetCredentialByIDDB(uint(keyId))
	if err != nil || passkey.UserID != user.ID {
		return ctx.RedirectTo("/settings/authentication")
	}

	if err := passkey.Delete(); err != nil {
		return ctx.ErrorRes(500, "Cannot delete passkey", err)
	}

	ctx.AddFlash(ctx.Tr("flash.auth.passkey-deleted"), "success")
	return ctx.RedirectTo("/settings/authentication")
}

func PasswordProcess(ctx *context.Context) error {
	user := ctx.User

	dto := new(db.UserDTO)
	if err := ctx.Bind(dto); err != nil {
		return ctx.ErrorRes(400, ctx.Tr("error.cannot-bind-data"), err)
	}
	dto.Username = user.Username

	if err := ctx.Validate(dto); err != nil {
		ctx.AddFlash(validator.ValidationMessages(&err, ctx.GetData("locale").(*i18n.Locale)), "error")
		return settingsAuthRedirect(ctx)
	}

	// Changing an existing password requires the current one, so a lost session
	// cannot be turned into a permanent account takeover. Accounts created
	// through OAuth have no password yet and skip this step.
	if user.Password != "" {
		key := "user:" + strconv.FormatUint(uint64(user.ID), 10)
		if wait := passwordChangeFailures.RetryAfter(key); wait > 0 {
			ctx.AddFlash(ctx.Tr("flash.user.too-many-password-attempts"), "error")
			return settingsAuthRedirect(ctx)
		}

		ok, verifyErr := passwordpkg.VerifyPassword(ctx.FormValue("current_password"), user.Password)
		if verifyErr != nil {
			return ctx.ErrorRes(500, "Cannot verify password", verifyErr)
		}
		if !ok {
			passwordChangeFailures.Record(key)
			ctx.AddFlash(ctx.Tr("flash.user.current-password-invalid"), "error")
			return ctx.RedirectTo("/settings/authentication")
		}
		passwordChangeFailures.Reset(key)
	}

	password, err := passwordpkg.HashPassword(dto.Password)
	if err != nil {
		return ctx.ErrorRes(500, "Cannot hash password", err)
	}
	user.Password = password
	// log out the sessions opened before the password change
	user.SessionVersion++

	if err = user.Update(); err != nil {
		return ctx.ErrorRes(500, "Cannot update password", err)
	}

	// keep the current session logged in, under a new session ID so that a copy
	// of its previous cookie is logged out too
	sess := ctx.GetSession()
	sess.ID = ""
	sess.Values["sessionVersion"] = user.SessionVersion
	ctx.SaveSession(sess)

	ctx.AddFlash(ctx.Tr("flash.user.password-updated"), "success")
	return settingsAuthRedirect(ctx)
}
