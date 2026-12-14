package log

import "net/url"

// URLTarget keeps only the origin; local and malformed targets disclose no input.
func URLTarget(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Hostname() == "" || u.Opaque != "" || u.Scheme == "file" || u.Scheme == "sqlite" {
		return "[redacted target]"
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
}
