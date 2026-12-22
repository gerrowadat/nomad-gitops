package gitwatch

import "regexp"

var (
	// httpUserinfoRe matches the userinfo of an http(s) URL. All of it is
	// removed, username included: git hosts accept a bare token there
	// (https://<token>@host/repo), which url.URL.Redacted would leave visible.
	httpUserinfoRe = regexp.MustCompile(`(?i)(https?://)[^/\s"]*@`)
	// sshPasswordRe matches the password of an ssh URL. The username (usually
	// "git") is not a secret and is kept.
	sshPasswordRe = regexp.MustCompile(`(?i)(ssh://[^:/@\s"]*):[^/\s"]*@`)
)

// redactURLCredentials removes credentials from any URL in s, which may be a
// bare URL or a message containing one.
func redactURLCredentials(s string) string {
	s = httpUserinfoRe.ReplaceAllString(s, "$1")
	return sshPasswordRe.ReplaceAllString(s, "$1@")
}

// redactedError is an error whose message has had URL credentials removed.
// Unwrap keeps errors.Is and errors.As working on the original.
type redactedError struct{ err error }

func (e redactedError) Error() string { return redactURLCredentials(e.err.Error()) }
func (e redactedError) Unwrap() error { return e.err }

// redactError wraps err so its message carries no URL credentials: go-git and
// net/http errors quote the URL they were fetching.
func redactError(err error) error {
	if err == nil {
		return nil
	}
	return redactedError{err}
}
