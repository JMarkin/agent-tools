// Package archive derives paths and writes append-only fetch versions.
package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/url"
	"path/filepath"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Layout limits from data-model.md.
const (
	maxSegment  = 40
	maxDepth    = 6
	anonCreds   = "anon"
	defaultTail = "index"
	// keySuffix is 64 bits: a birthday collision needs ~4e9 entries.
	keySuffix = 16
)

// Entry locates one credential-scoped URL inside the archive.
type Entry struct {
	Dir  string
	Key  string
	URL  string
	Cred string
}

// NormalizeURL lowercases scheme and host, drops the default port and the
// fragment, and sorts the query keys.
func NormalizeURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", errs.Wrap(errs.Usage, err, "bad URL %q", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errs.New(errs.Usage, "unsupported scheme %q in %q", u.Scheme, raw)
	}
	if u.Host == "" {
		return "", errs.New(errs.Usage, "no host in %q", raw)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = normalHost(u)
	u.Fragment, u.RawFragment = "", ""
	if u.RawQuery != "" {
		u.RawQuery = u.Query().Encode()
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

// normalHost lowercases the host and drops the scheme's default port.
func normalHost(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if port == "" {
		return host
	}
	return net.JoinHostPort(host, port)
}

// Key hashes the normalised URL and the credential fingerprint.
func Key(normalizedURL, credFP string) string {
	if credFP == "" {
		credFP = anonCreds
	}
	sum := sha256.Sum256([]byte(normalizedURL + "\n" + credFP))
	return hex.EncodeToString(sum[:])
}

// Derive computes the entry directory of one URL. It is a pure function: two
// different URLs share a directory only on a 64-bit hash collision.
func Derive(root, rawURL, credFP string) (Entry, error) {
	norm, err := NormalizeURL(rawURL)
	if err != nil {
		return Entry{}, err
	}
	u, err := url.Parse(norm)
	if err != nil {
		return Entry{}, errs.Wrap(errs.Usage, err, "parse %q", norm)
	}
	key := Key(norm, credFP)
	dirs := segments(u.Path)
	tail := defaultTail
	if len(dirs) > 0 {
		tail = dirs[len(dirs)-1]
	}
	parts := append([]string{root, sanitize(u.Hostname())}, dirs...)
	parts = append(parts, tail+"__"+key[:keySuffix])
	return Entry{Dir: filepath.Join(parts...), Key: key, URL: norm, Cred: credOrAnon(credFP)}, nil
}

// credOrAnon normalises an empty fingerprint.
func credOrAnon(credFP string) string {
	if credFP == "" {
		return anonCreds
	}
	return credFP
}

// segments turns a URL path into at most maxDepth directory names.
func segments(p string) []string {
	raw := strings.Split(strings.Trim(p, "/"), "/")
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if item == "" {
			continue
		}
		out = append(out, sanitize(percentDecode(item)))
	}
	if len(out) > maxDepth {
		head := out[:maxDepth-1]
		return append(head, sanitize(strings.Join(out[maxDepth-1:], "-")))
	}
	return out
}

// percentDecode decodes a path segment, keeping the input on failure.
func percentDecode(s string) string {
	if decoded, err := url.PathUnescape(s); err == nil {
		return decoded
	}
	return s
}

// sanitize keeps [a-z0-9._-] and replaces everything else with a dash.
func sanitize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if len(out) > maxSegment {
		out = strings.TrimRight(out[:maxSegment], "-")
	}
	if out == "" {
		return "x"
	}
	return out
}
