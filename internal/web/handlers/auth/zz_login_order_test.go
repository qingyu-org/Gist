package auth_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/qingyu-org/Gist/internal/config"
	"github.com/qingyu-org/Gist/internal/settings"
	"github.com/qingyu-org/Gist/internal/web/test"
	"github.com/stretchr/testify/require"
)

// TestOAuth2ButtonIsFirstSignInOption encodes the requested prominence of the
// generic OAuth 2.0 sign-in: on the login page it must be the first option a
// visitor sees, ahead of the other third-party buttons and of the password
// form's login button. Today the template renders it last inside the
// third-party group.
func TestOAuth2ButtonIsFirstSignInOption(t *testing.T) {
	s := test.Setup(t)

	config.C.GithubEnabled = true
	config.C.GithubClientKey = "github-client"
	config.C.GithubSecret = "github-secret"
	config.C.OAuth2ClientKey = "generic-client"
	config.C.OAuth2Secret = "generic-secret"
	config.C.OAuth2AuthUrl = "https://sso.example.com/authorize"
	config.C.OAuth2TokenUrl = "https://sso.example.com/token"
	config.C.OAuth2UserinfoUrl = "https://sso.example.com/userinfo"
	config.C.OAuth2Name = "Company SSO"
	require.NoError(t, settings.Set("oauth.github.enabled", "1"))
	require.NoError(t, settings.Set("oauth.oauth2.enabled", "1"))

	base := s.StartHttpServer(t)
	resp, err := http.Get(base + "/login")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	page := string(body)

	oauth2At := strings.Index(page, `href="`+config.C.ExternalUrl+`/oauth/oauth2"`)
	githubAt := strings.Index(page, `href="`+config.C.ExternalUrl+`/oauth/github"`)
	loginAt := strings.Index(page, `type="submit"`)
	require.NotEqual(t, -1, oauth2At, "the login page does not offer the OAuth 2.0 button")
	require.NotEqual(t, -1, githubAt, "the login page does not offer the GitHub button")
	require.NotEqual(t, -1, loginAt, "the login page does not offer the password login button")

	require.Less(t, oauth2At, loginAt,
		"the OAuth 2.0 button must appear above the password login button")
	require.Less(t, oauth2At, githubAt,
		"the OAuth 2.0 button must be the first third-party option so it is the most visible")
}
