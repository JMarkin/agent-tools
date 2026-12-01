// Package pageref turns a page reference argument into a page id or a space+title pair.
package pageref

import (
	"encoding/base64"
	"encoding/binary"
	"net/url"
	"strconv"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// Ref is a page reference: either an id, or the space key and exact title looked up by the client.
type Ref struct {
	PageID   string
	SpaceKey string
	Title    string
}

// Empty reports whether the reference carries neither an id nor a title.
func (r Ref) Empty() bool { return r.PageID == "" && r.SpaceKey == "" && r.Title == "" }

// Parse resolves a reference argument. An empty arg yields a zero Ref and no error, so the caller
// can supply --space with --title instead; pairing is validated there.
func Parse(arg string) (Ref, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return Ref{}, nil
	}
	if isDigits(arg) {
		return Ref{PageID: arg}, nil
	}
	parsed, err := url.Parse(arg)
	if err != nil {
		return Ref{}, reject(arg)
	}
	if id := parsed.Query().Get("pageId"); isDigits(id) {
		return Ref{PageID: id}, nil
	}
	if ref, ok := parsePath(parsed.Path); ok {
		return ref, nil
	}
	return Ref{}, reject(arg)
}

// parsePath reads the two URL shapes: .../pages/<id>/<Title> and .../x/<tiny token>.
func parsePath(path string) (Ref, bool) {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for i, segment := range segments {
		switch {
		case segment == "pages" && i+1 < len(segments) && isDigits(segments[i+1]):
			return Ref{PageID: segments[i+1]}, true
		case segment == "x" && i+2 == len(segments):
			if id, ok := decodeTiny(segments[i+1]); ok {
				return Ref{PageID: id}, true
			}
		}
	}
	return Ref{}, false
}

// decodeTiny turns a tiny-link token into the little-endian id; re-encoding rejects a forged token.
func decodeTiny(token string) (string, bool) {
	mapped := strings.NewReplacer("-", "+", "_", "/").Replace(token)
	if mapped == "" || len(mapped) > 11 {
		return "", false
	}
	mapped += strings.Repeat("A", 11-len(mapped))
	raw, err := base64.StdEncoding.DecodeString(mapped + "=")
	if err != nil || len(raw) != 8 {
		return "", false
	}
	if base64.StdEncoding.EncodeToString(raw)[:11] != mapped {
		return "", false
	}
	return strconv.FormatUint(binary.LittleEndian.Uint64(raw), 10), true
}

// isDigits reports whether s is a non-empty run of ASCII digits.
func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// reject reports an arg that matches no supported reference shape.
func reject(arg string) error {
	return errs.New(errs.Usage, "unrecognized page reference %q", arg).
		WithHint("pass a page id, a page URL, or --space with --title")
}
