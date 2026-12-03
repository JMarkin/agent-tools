package driver

import "strings"

// Redact hides a URL's password as *** for stdout and error text; the user and
// host stay, so the connection is still recognizable.
func Redact(rawURL string) string { return rewritePassword(rawURL, "***") }

// WithoutPassword drops the password for a file git may publish: a stored *** is
// a real password no server accepts.
func WithoutPassword(rawURL string) string { return rewritePassword(rawURL, "") }

// rewritePassword edits the userinfo in place: url.String() would percent-encode
// the *** and rewrite the rest of the DSN.
func rewritePassword(rawURL, password string) string {
	scheme, rest, ok := strings.Cut(rawURL, "://")
	if !ok {
		return rawURL
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	authority, tail := rest[:end], rest[end:]
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		return rawURL
	}
	userinfo := authority[:at]
	colon := strings.Index(userinfo, ":")
	if colon < 0 {
		return rawURL
	}
	// The username stays byte for byte; a ':' inside it arrives as %3A.
	user := userinfo[:colon]
	if password == "" {
		return scheme + "://" + user + authority[at:] + tail
	}
	return scheme + "://" + user + ":" + password + authority[at:] + tail
}
