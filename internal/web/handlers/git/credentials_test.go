package git_test

import webtest "github.com/qingyu-org/Gist/internal/web/test"

// testCreds returns the HTTP Basic credentials of a test account. The web test
// helpers assign each account a password derived from its username, because
// registration enforces a minimum length.
func testCreds(user string) string {
	return user + ":" + webtest.Password(user)
}
