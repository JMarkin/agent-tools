package embedded

import "strings"

// minBlob is the shortest script worth scanning for inline JSON.
const minBlob = 512

// blobLike reports whether the script can hold a large inline JSON assignment.
func blobLike(text string) bool {
	return len(text) >= minBlob && strings.Contains(text, "=") && strings.Contains(text, "{")
}

// jsonBlob returns the first brace-balanced JSON object of the script.
//
// shortcut: only the object that starts at the first brace is tried, so a
// wrapper with its own block hides the state; scan candidate braces when that
// shows up in the wild.
func jsonBlob(text string) (string, bool) {
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return "", false
	}
	end, ok := matchingBrace(text, start)
	if !ok {
		return "", false
	}
	return text[start:end], true
}

// matchingBrace returns the offset just past the brace that closes the one at
// start, skipping braces inside string literals.
func matchingBrace(text string, start int) (int, bool) {
	depth := 0
	inString, escaped := false, false
	for i := start; i < len(text); i++ {
		switch c := text[i]; {
		case escaped:
			escaped = false
		case c == '"':
			inString = !inString
		case inString && c == '\\':
			escaped = true
		case inString:
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
	}
	return 0, false
}
