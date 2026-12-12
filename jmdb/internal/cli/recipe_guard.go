package cli

import (
	"fmt"
	"strings"
)

// readOnlyOpeners are the only keywords a recipe body may start with.
var readOnlyOpeners = map[string]bool{"SELECT": true, "WITH": true, "TABLE": true, "VALUES": true}

// mutationKeywords are refused at any nesting depth: on a connection that is not
// configured readonly nothing server-side blocks a write, so this scan is the only
// pre-execution guard.
var mutationKeywords = map[string]bool{
	"insert": true, "update": true, "delete": true, "merge": true, "into": true,
	"create": true, "alter": true, "drop": true, "grant": true, "revoke": true,
	"truncate": true, "copy": true, "call": true, "do": true, "refresh": true,
	"reindex": true, "vacuum": true, "cluster": true, "comment": true, "security": true,
}

// checkBody refuses a body that is not exactly one read-only statement. The check is
// statement-level: a write reached through a function call (nextval, dblink_exec) passes.
func checkBody(body string) error {
	code, err := codeOnly(body)
	if err != nil {
		return err
	}
	statements := 0
	for _, part := range strings.Split(code, ";") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		statements++
		if statements > 1 {
			return fmt.Errorf("body holds more than one statement")
		}
		if word := firstStatementWord(part); !readOnlyOpeners[word] {
			return fmt.Errorf("body must start with SELECT, WITH, TABLE or VALUES, not %q", word)
		}
	}
	if statements == 0 {
		return fmt.Errorf("body holds no statement")
	}
	for _, word := range codeWords(code) {
		if mutationKeyword(word) {
			return fmt.Errorf("body holds the write keyword %q", strings.ToLower(word))
		}
	}
	return nil
}

// firstStatementWord is the text's first bare word in upper case, empty when the text
// starts with something other than a word.
func firstStatementWord(text string) string {
	text = strings.TrimSpace(text)
	end := 0
	for end < len(text) && isWordByte(text[end]) {
		end++
	}
	return strings.ToUpper(text[:end])
}

// mutationKeyword reports whether a word is one the catalog never lets through.
func mutationKeyword(word string) bool {
	return mutationKeywords[strings.ToLower(word)]
}

// codeWords lists the bare words of code text, so the deny-list matches whole keywords
// and never part of a longer name.
func codeWords(code string) []string {
	return strings.FieldsFunc(code, func(r rune) bool { return !isWordRune(r) })
}

// isWordRune is isWordByte for FieldsFunc.
func isWordRune(r rune) bool {
	return r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

// codeOnly blanks strings, dollar-quoted bodies, quoted identifiers and comments, so a
// keyword or ';' scan sees code only. It refuses what a recipe may never carry at all: a
// psql meta-command, a bind placeholder or a psql variable.
func codeOnly(body string) (string, error) {
	var b strings.Builder
	line, atLineStart := 1, true
	for i := 0; i < len(body); {
		end, found, err := skipRegion(body, i)
		if err != nil {
			return "", err
		}
		if found {
			line += strings.Count(body[i:end], "\n")
			b.WriteByte(' ')
			atLineStart = false
			i = end
			continue
		}
		if err := refuseUnsupported(body, i, line, atLineStart); err != nil {
			return "", err
		}
		b.WriteByte(body[i])
		switch {
		case body[i] == '\n':
			line++
			atLineStart = true
		case !asciiSpace(body[i]):
			atLineStart = false
		}
		i++
	}
	return b.String(), nil
}

// refuseUnsupported refuses what the scan cannot see through: a psql meta-command at a
// line start, a bind placeholder and a psql variable outside a :: cast.
func refuseUnsupported(body string, i, line int, atLineStart bool) error {
	if body[i] == '\\' && atLineStart {
		return fmt.Errorf("line %d: psql meta-command is not allowed", line)
	}
	if atBindPlaceholder(body, i) {
		return fmt.Errorf("line %d: bind placeholder %s is not allowed", line, body[i:i+2])
	}
	if atPsqlVariable(body, i) {
		return fmt.Errorf("line %d: psql variable is not allowed", line)
	}
	return nil
}

// atBindPlaceholder reports a $ followed by a digit. A dollar-quoted body never reaches
// here: it is a region.
func atBindPlaceholder(body string, i int) bool {
	return body[i] == '$' && i+1 < len(body) && body[i+1] >= '0' && body[i+1] <= '9'
}

// atPsqlVariable reports a :name, but not the second colon of a :: cast.
func atPsqlVariable(body string, i int) bool {
	return body[i] == ':' && i+1 < len(body) && isTagStart(body[i+1]) && (i == 0 || body[i-1] != ':')
}

// skipRegion returns the index after a string, quoted identifier or comment starting at
// i. Block comments do not nest here, so a nested one refuses rather than passes.
func skipRegion(text string, i int) (end int, found bool, err error) {
	switch {
	case strings.HasPrefix(text[i:], "--"):
		return skipLineComment(text, i), true, nil
	case strings.HasPrefix(text[i:], "/*"):
		n := strings.Index(text[i+2:], "*/")
		if n < 0 {
			return 0, false, fmt.Errorf("unterminated block comment at byte %d", i)
		}
		return i + 2 + n + 2, true, nil
	case text[i] == '$':
		delim, ok := dollarDelimiter(text, i)
		if !ok {
			return 0, false, nil
		}
		n := strings.Index(text[i+len(delim):], delim)
		if n < 0 {
			return 0, false, fmt.Errorf("unterminated dollar-quoted string %s", delim)
		}
		return i + len(delim) + n + len(delim), true, nil
	case text[i] == '\'' || text[i] == '"' || text[i] == '[':
		end, err := endOfQuoted(text, i)
		return end, err == nil, err
	}
	return 0, false, nil
}

// endOfQuoted returns the index after a '...' literal, a "..." identifier or a [...]
// name, honoring the doubled delimiter that escapes the first two.
func endOfQuoted(text string, i int) (int, error) {
	open := text[i]
	last := open
	if open == '[' {
		last = ']'
	}
	for j := i + 1; j < len(text); j++ {
		if text[j] != last {
			continue
		}
		if last != ']' && j+1 < len(text) && text[j+1] == last {
			j++
			continue
		}
		return j + 1, nil
	}
	return 0, fmt.Errorf("unterminated %q at byte %d", string(open), i)
}
