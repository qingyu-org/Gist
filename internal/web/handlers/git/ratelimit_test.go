package git_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	webtest "github.com/qingyu-org/Gist/internal/web/test"
	"github.com/stretchr/testify/require"
)

// TestGitHTTPThrottlesFailedAuthentication covers the Git-over-HTTP entry
// point: it accepts the account password, so it must not become an unlimited
// guessing oracle just because it is not the sign-in form.
func TestGitHTTPThrottlesFailedAuthentication(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	s.Logout()

	attempt := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/init/info/refs", nil)
		req.Header.Set("User-Agent", "git/2.43.0")
		req.SetBasicAuth("thomas", "wrongpassword")
		return req
	}

	for i := 0; i < 10; i++ {
		s.RawRequest(t, attempt(), http.StatusUnauthorized)
	}

	resp := s.RawRequest(t, attempt(), http.StatusTooManyRequests)
	require.NotEmpty(t, resp.Header.Get("Retry-After"))
}
