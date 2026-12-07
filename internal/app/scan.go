package app

import "regexp"

var (
	jsonWebToken   = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)
	slackToken     = regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)
	urlCredentials = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^/\s:@]+:[^/\s@]+@`)
)

// secretLike reports a high-confidence secret: a well-known token format, a
// private key, a JSON Web Token or a URL with an embedded password. It is a
// guardrail against pasting secrets into plaintext synced records, not a
// complete detector.
func secretLike(s string) bool {
	return credentialToken.MatchString(s) || privateKey.MatchString(s) || jsonWebToken.MatchString(s) ||
		slackToken.MatchString(s) || urlCredentials.MatchString(s)
}
