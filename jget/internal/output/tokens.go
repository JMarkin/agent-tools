package output

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// bytesPerToken is the documented estimate: one token per four UTF-8 bytes.
const bytesPerToken = 4

const markerFormat = "\n\n_[truncated: dropped %d of %d estimated tokens]_"

// Tokens estimates the token count of s.
//
// shortcut: the count is an estimate, add a real tokenizer when a caller needs
// exactness.
func Tokens(s string) int {
	return (len(s) + bytesPerToken - 1) / bytesPerToken
}

// Truncate cuts markdown to at most limit estimated tokens and appends a marker
// naming how much was dropped. A limit of zero or less means no cap.
func Truncate(markdown string, limit int) (string, bool) {
	if limit <= 0 {
		return markdown, false
	}
	total := Tokens(markdown)
	if total <= limit {
		return markdown, false
	}
	budget := limit * bytesPerToken
	marker := func(body string) string {
		return fmt.Sprintf(markerFormat, total-Tokens(body), total)
	}
	cut := min(budget-len(marker("")), len(markdown))
	body := trimToBoundary(markdown, cut)
	note := marker(body)
	for body != "" && Tokens(body+note) > limit {
		body = trimToBoundary(body, len(body)-1)
		note = marker(body)
	}
	if Tokens(note) > limit {
		return trimToBoundary(note, budget), true
	}
	return body + note, true
}

// trimToBoundary cuts s to at most n bytes without splitting a rune.
func trimToBoundary(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimRight(s[:n], "\r")
}
