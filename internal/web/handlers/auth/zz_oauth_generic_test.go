package auth_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/markbates/goth/gothic"
	"github.com/qingyu-org/Gist/internal/config"
	"github.com/qingyu-org/Gist/internal/settings"
	webcontext "github.com/qingyu-org/Gist/internal/web/context"
	"github.com/qingyu-org/Gist/internal/web/test"
	"github.com/stretchr/testify/require"
)

// TestGenericOAuth2LoginPKCEProvider is the same click-through against a
// provider that requires PKCE (S256), as Authentik does when a provider is
// created with "require PKCE", and as OAuth 2.1 mandates. The generic provider
// must send a code_challenge on the authorization request and the matching
// verifier on the token exchange, otherwise the sign-in cannot complete.
func TestGenericOAuth2LoginPKCEProvider(t *testing.T) {
	var mu sync.Mutex
	var authorizeQuery url.Values
	tokenRejected := ""

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/authorize":
			q := r.URL.Query()
			mu.Lock()
			authorizeQuery = q
			mu.Unlock()

			challenge := q.Get("code_challenge")
			if challenge == "" || q.Get("code_challenge_method") != "S256" {
				http.Error(w, "PKCE required: code_challenge missing", http.StatusBadRequest)
				return
			}
			redirect := q.Get("redirect_uri")
			state := q.Get("state")
			callback, err := url.Parse(redirect)
			if err != nil || redirect == "" {
				http.Error(w, "missing redirect_uri", http.StatusBadRequest)
				return
			}
			values := callback.Query()
			values.Set("code", "mock-authorization-code")
			values.Set("state", state)
			callback.RawQuery = values.Encode()
			http.Redirect(w, r, callback.String(), http.StatusFound)
		case "/token":
			_ = r.ParseForm()
			verifier := r.FormValue("code_verifier")
			mu.Lock()
			challenge := authorizeQuery.Get("code_challenge")
			mu.Unlock()
			if verifier == "" || s256(verifier) != challenge {
				mu.Lock()
				tokenRejected = "PKCE verification failed"
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"PKCE verification failed"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "mock-access-token",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
		case "/userinfo":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "generic-user-1",
				"username": "alice",
				"email":    "alice@example.com",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	s := test.Setup(t)
	gothic.Store = webcontext.NewStore(filepath.Join(config.GetHomeDir(), "sessions")).UserStore

	config.C.OAuth2ClientKey = "generic-client"
	config.C.OAuth2Secret = "generic-secret"
	config.C.OAuth2AuthUrl = provider.URL + "/authorize"
	config.C.OAuth2TokenUrl = provider.URL + "/token"
	config.C.OAuth2UserinfoUrl = provider.URL + "/userinfo"
	config.C.OAuth2Scopes = "openid profile email"
	require.NoError(t, settings.Set("oauth.oauth2.enabled", "1"), "Could not enable the generic OAuth 2.0 provider")

	base := s.StartHttpServer(t)

	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 15 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	resp, err := client.Get(base + "/oauth/oauth2")
	require.NoError(t, err)
	defer resp.Body.Close()

	mu.Lock()
	challenge := authorizeQuery.Get("code_challenge")
	method := authorizeQuery.Get("code_challenge_method")
	rejection := tokenRejected
	mu.Unlock()
	require.NotEmpty(t, challenge, "the authorization request carries no PKCE code_challenge, so a provider that requires PKCE rejects the sign-in")
	require.Equal(t, "S256", method, "the PKCE code_challenge must use S256")
	require.Empty(t, rejection, "the token exchange sent a code_verifier that does not match the challenge")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "/oauth/register", resp.Request.URL.Path,
		"a PKCE-protected provider must still complete the sign-in")
}

// does: click the button on /login, get sent to the provider, approve, and come
// back to the app. The provider is a minimal standards-compliant server (it does
// not demand PKCE). Before the fix this test documents whether the flow works
// at all and, when it does not, at which hop it stops.
// s256 is the PKCE S256 transform a provider applies to the verifier.
func s256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// TestGenericOAuth2Login drives the generic OAuth 2.0 sign-in the way a user
// does: click the button on /login, get sent to the provider, approve, and come
// back to the app. The provider is a minimal standards-compliant server (it
// does not demand PKCE). The test documents which hop fails when the flow breaks.
func TestGenericOAuth2Login(t *testing.T) {
	var mu sync.Mutex
	var authorizeQuery url.Values
	tokenCalls, userinfoCalls := 0, 0

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/authorize":
			q := r.URL.Query()
			mu.Lock()
			authorizeQuery = q
			mu.Unlock()

			redirect := q.Get("redirect_uri")
			state := q.Get("state")
			callback, err := url.Parse(redirect)
			if err != nil || redirect == "" {
				http.Error(w, "missing redirect_uri", http.StatusBadRequest)
				return
			}
			values := callback.Query()
			values.Set("code", "mock-authorization-code")
			values.Set("state", state)
			callback.RawQuery = values.Encode()
			http.Redirect(w, r, callback.String(), http.StatusFound)
		case "/token":
			mu.Lock()
			tokenCalls++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "mock-access-token",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
		case "/userinfo":
			mu.Lock()
			userinfoCalls++
			mu.Unlock()
			if r.Header.Get("Authorization") != "Bearer mock-access-token" {
				http.Error(w, "missing bearer token", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "generic-user-1",
				"username": "alice",
				"email":    "alice@example.com",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	s := test.Setup(t)

	// gothic's session store is a package global; a later test.Setup in this
	// package keeps the first store's directory. Point it at this test's home.
	gothic.Store = webcontext.NewStore(filepath.Join(config.GetHomeDir(), "sessions")).UserStore

	config.C.OAuth2ClientKey = "generic-client"
	config.C.OAuth2Secret = "generic-secret"
	config.C.OAuth2AuthUrl = provider.URL + "/authorize"
	config.C.OAuth2TokenUrl = provider.URL + "/token"
	config.C.OAuth2UserinfoUrl = provider.URL + "/userinfo"
	config.C.OAuth2Scopes = "openid profile email"
	config.C.OAuth2IdField = "id"
	config.C.OAuth2NameField = "username"
	config.C.OAuth2EmailField = "email"
	require.NoError(t, settings.Set("oauth.oauth2.enabled", "1"), "Could not enable the generic OAuth 2.0 provider")

	base := s.StartHttpServer(t)

	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	var authorizeURL string
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if strings.HasPrefix(req.URL.String(), provider.URL+"/authorize") {
				authorizeURL = req.URL.String()
			}
			if len(via) >= 15 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	resp, err := client.Get(base + "/oauth/oauth2")
	require.NoError(t, err)
	defer resp.Body.Close()

	require.NotEmpty(t, authorizeURL,
		"clicking the OAuth 2.0 button did not navigate to the provider's authorization endpoint")
	require.Equal(t, base+"/oauth/oauth2/callback", authorizeQuery.Get("redirect_uri"),
		"the authorization request carries the wrong callback address")

	require.Equal(t, 1, tokenCalls, "the callback did not exchange the authorization code for a token")
	require.Equal(t, 1, userinfoCalls, "the callback did not fetch the provider's user information")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "/oauth/register", resp.Request.URL.Path,
		"a new provider identity must land on the registration form")
}
