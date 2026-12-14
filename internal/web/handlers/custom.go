package handlers

import (
	"net/http"

	"github.com/qingyu-org/Gist/internal/settings"
	"github.com/qingyu-org/Gist/internal/web/context"
)

// CustomJS serves the administrator's custom JavaScript as a same-origin
// script. It is loaded as an external script instead of being inlined so that
// it keeps working under the strict nonce-based CSP after hx-boost swaps,
// where inline scripts would not carry the document's original nonce.
func CustomJS(ctx *context.Context) error {
	script := settings.CustomJS()
	if script == "" {
		return ctx.NoContent(http.StatusNotFound)
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	return ctx.Blob(http.StatusOK, "application/javascript; charset=utf-8", []byte(script))
}
