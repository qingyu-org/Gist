package auth

import (
	"strconv"
	"strings"
	"time"

	"github.com/qingyu-org/Gist/internal/ratelimit"
	"github.com/qingyu-org/Gist/internal/web/context"
)

// Credential-guessing limits. A failed sign-in is counted per account and per
// client address: the account limit is the primary defense, and the address
// limit stops one client from walking through many accounts. The second factor
// uses the same shape with a shorter account allowance.
const credentialWindow = 15 * time.Minute

var (
	loginFailuresByIP   = ratelimit.New(30, credentialWindow)
	loginFailuresByUser = ratelimit.New(5, credentialWindow)

	totpFailuresByIP   = ratelimit.New(20, credentialWindow)
	totpFailuresByUser = ratelimit.New(5, credentialWindow)

	// Registrations are counted after the account is created, so fixing a
	// validation error does not use up the allowance.
	registrationsByIP = ratelimit.New(20, time.Hour)
)

// ipLimitKey keys a window by the client address RealIP resolves.
func ipLimitKey(ctx *context.Context) string {
	return "ip:" + ctx.RealIP()
}

// userLimitKey keys a window by an account name. Names are looked up
// case-insensitively, so the key is normalized the same way.
func userLimitKey(username string) string {
	return "user:" + strings.ToLower(strings.TrimSpace(username))
}

// userIDLimitKey keys a window by a numeric account ID, used where only the
// authenticated account is known.
func userIDLimitKey(id uint) string {
	return "user:" + strconv.FormatUint(uint64(id), 10)
}
