package auth_test

import (
	"io"
	"testing"

	"github.com/qingyu-org/Gist/internal/config"
	"github.com/qingyu-org/Gist/internal/settings"
	webtest "github.com/qingyu-org/Gist/internal/web/test"
	"github.com/stretchr/testify/require"
)

// TestSecurityHeaders checks the hardening headers that apply to every
// response, including pages that used to have no policy at all.
func TestSecurityHeaders(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	resp := s.Request(t, "GET", "/login", nil, 200)
	csp := resp.Header.Get("Content-Security-Policy")
	require.Contains(t, csp, "default-src 'self'")
	require.Contains(t, csp, "script-src 'self' 'nonce-")
	require.Contains(t, csp, "frame-ancestors 'self'")
	require.NotContains(t, csp, "unsafe-eval", "the frontend must run under a strict CSP")
	require.Equal(t, "strict-origin-when-cross-origin", resp.Header.Get("Referrer-Policy"))
	require.Contains(t, resp.Header.Get("Permissions-Policy"), "camera=()")
	require.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"))
	require.Empty(t, resp.Header.Get("Strict-Transport-Security"), "HSTS must not be sent for plain HTTP")

	oldExternalURL := config.C.ExternalUrl
	t.Cleanup(func() { config.C.ExternalUrl = oldExternalURL })
	config.C.ExternalUrl = "https://gist.example.com"
	resp = s.Request(t, "GET", "/login", nil, 200)
	require.Equal(t, "max-age=31536000", resp.Header.Get("Strict-Transport-Security"))
}

// TestCustomJSIsServedExternally makes sure administrator JavaScript is never
// inlined into pages (where its nonce would not survive hx-boost swaps), but
// loaded from a same-origin script under the strict CSP.
func TestCustomJSIsServedExternally(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	require.NoError(t, settings.Set(settings.KeySiteCustomJS, "window.customRan = true;"))
	t.Cleanup(func() { _ = settings.Set(settings.KeySiteCustomJS, "") })

	resp := s.Request(t, "GET", "/custom.js", nil, 200)
	require.Contains(t, resp.Header.Get("Content-Type"), "application/javascript")
	require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	require.Contains(t, resp.Header.Get("Content-Security-Policy"), "script-src 'self' 'nonce-")
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, "window.customRan = true;", string(body))

	page := s.Request(t, "GET", "/login", nil, 200)
	html, err := io.ReadAll(page.Body)
	require.NoError(t, err)
	require.Contains(t, string(html), `<script src="`)
	require.Contains(t, string(html), `/custom.js"`)
	require.NotContains(t, string(html), "window.customRan = true;", "custom JS must not be inlined")

	require.NoError(t, settings.Set(settings.KeySiteCustomJS, ""))
	s.Request(t, "GET", "/custom.js", nil, 404)
}
