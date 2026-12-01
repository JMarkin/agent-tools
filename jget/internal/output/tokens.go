package output

import (
	"fmt"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

const markerFormat = "\n\n_[truncated: dropped %d of %d estimated tokens]_"

// Truncate cuts markdown to at most limit estimated tokens and appends a marker
// naming how much was dropped. A limit of zero or less means no cap.
func Truncate(markdown string, limit int) (string, bool) {
	if limit <= 0 {
		return markdown, false
	}
	total := textcap.Tokens(markdown)
	if total <= limit {
		return markdown, false
	}
	budget := limit * textcap.BytesPerToken
	marker := func(body string) string {
		return fmt.Sprintf(markerFormat, total-textcap.Tokens(body), total)
	}
	cut := min(budget-len(marker("")), len(markdown))
	body := trimToBoundary(markdown, cut)
	note := marker(body)
	for body != "" && textcap.Tokens(body+note) > limit {
		body = trimToBoundary(body, len(body)-1)
		note = marker(body)
	}
	if textcap.Tokens(note) > limit {
		return trimToBoundary(note, budget), true
	}
	return body + note, true
}

// trimToBoundary cuts s to at most n bytes without splitting a rune; markdown
// keeps no dangling carriage return.
func trimToBoundary(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if n >= len(s) {
		return s
	}
	body, _ := textcap.Cut(s, n)
	return strings.TrimRight(body, "\r")
}
