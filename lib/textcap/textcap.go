// Package textcap holds the byte and token caps every CLI puts on agent-visible
// output: one estimate, one rune-safe cut, one budget parser, one capped read.
package textcap

import (
	"io"
	"strconv"
	"unicode/utf8"
)

// BytesPerToken is the documented estimate: one token per four UTF-8 bytes.
const BytesPerToken = 4

// Tokens estimates the token count of s.
//
// shortcut: the count is an estimate, add a real tokenizer when a caller needs
// exactness.
func Tokens(s string) int {
	return (len(s) + BytesPerToken - 1) / BytesPerToken
}

// Cut keeps at most limit bytes of s and drops the rune the cut would split. A
// limit of zero or less keeps s whole: an unset cap is not a cap of nothing.
func Cut(s string, limit int) (string, bool) {
	if limit <= 0 || len(s) <= limit {
		return s, false
	}
	// The byte after the last kept one decides: a rune start there means the cut
	// already fell on a boundary.
	end := limit
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end], true
}

// ParseBudget reads a byte or token budget: empty and -1 mean unlimited, which
// comes back as (0, true). Anything below -1 or not a number is (0, false); the
// caller owns the message.
func ParseBudget(raw string) (int, bool) {
	if raw == "" || raw == "-1" {
		return 0, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < -1 {
		return 0, false
	}
	return value, true
}

// Read reads at most limit bytes and reports whether the reader had more: the
// extra byte detects the overflow and is dropped from the answer.
func Read(r io.Reader, limit int64) (data []byte, over bool, err error) {
	if limit < 0 { // Cut treats a non-positive limit as no cap; keep them consistent
		limit = 0
	}
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(raw)) > limit {
		return raw[:limit], true, nil
	}
	return raw, false, nil
}
