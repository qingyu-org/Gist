package auth_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	ogtotp "github.com/qingyu-org/Gist/internal/auth/totp"
	"github.com/qingyu-org/Gist/internal/db"
	webtest "github.com/qingyu-org/Gist/internal/web/test"
	"github.com/stretchr/testify/require"
)

// TestAssertTotpThrottlesFailures gives the second factor its own limit: a
// known password must not turn the five-minute MFA session into an unlimited
// code-guessing window.
func TestAssertTotpThrottlesFailures(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	user, err := db.GetUserByUsername("thomas")
	require.NoError(t, err)

	secret, _, _, err := ogtotp.GenerateQRCode(user.Username, "qingyugist.test", nil)
	require.NoError(t, err)
	userTotp := &db.TOTP{UserID: user.ID}
	require.NoError(t, userTotp.StoreSecret(secret))
	require.NoError(t, userTotp.Create())

	s.Logout()
	resp := s.Request(t, "POST", "/login", db.UserDTO{Username: "thomas", Password: webtest.Password("thomas")}, 302)
	require.Equal(t, "/mfa", resp.Header.Get("Location"))

	for i := 0; i < 5; i++ {
		s.Request(t, "POST", "/mfa/totp/assertion", url.Values{"code": {"000000"}}, 302)
	}

	// The next attempt ends the MFA session instead of validating another code.
	resp = s.Request(t, "POST", "/mfa/totp/assertion", url.Values{"code": {"000000"}}, 302)
	require.Equal(t, "/login", resp.Header.Get("Location"))
	require.Nil(t, s.User())
}

// TestAssertTotpRejectsReplay consumes a passcode once and then presents the
// same code in a fresh login: the second attempt must be refused, because the
// step that produced the code is already recorded as used.
func TestAssertTotpRejectsReplay(t *testing.T) {
	s := webtest.Setup(t)
	defer webtest.Teardown(t)

	s.Register(t, "thomas")
	user, err := db.GetUserByUsername("thomas")
	require.NoError(t, err)

	secret, _, _, err := ogtotp.GenerateQRCode(user.Username, "example.test", nil)
	require.NoError(t, err)
	userTotp := &db.TOTP{UserID: user.ID}
	require.NoError(t, userTotp.StoreSecret(secret))
	require.NoError(t, userTotp.Create())

	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)

	s.Logout()
	resp := s.Request(t, "POST", "/login", db.UserDTO{Username: "thomas", Password: webtest.Password("thomas")}, 302)
	require.Equal(t, "/mfa", resp.Header.Get("Location"))
	resp = s.Request(t, "POST", "/mfa/totp/assertion", url.Values{"code": {code}}, 302)
	require.Equal(t, "/", resp.Header.Get("Location"))
	require.NotNil(t, s.User())

	// Start a new sign-in and replay the exact same code.
	s.Logout()
	resp = s.Request(t, "POST", "/login", db.UserDTO{Username: "thomas", Password: webtest.Password("thomas")}, 302)
	require.Equal(t, "/mfa", resp.Header.Get("Location"))
	resp = s.Request(t, "POST", "/mfa/totp/assertion", url.Values{"code": {code}}, 302)
	require.Equal(t, "/mfa", resp.Header.Get("Location"), "a replayed passcode must not complete sign-in")
	require.Nil(t, s.User())

	stored, err := db.GetTOTPByUserID(user.ID)
	require.NoError(t, err)
	require.Greater(t, stored.LastUsedStep, int64(0))
}
