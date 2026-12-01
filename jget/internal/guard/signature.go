package guard

import (
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// Engine matches text against a rule set. The YARA-X engine is the default;
// a regexp engine stands in when the build has no cgo.
type Engine interface {
	// Scan reports the rules that matched the text.
	Scan(text string) []output.Finding
	// ScanEvidence also returns the exact matched text, which redaction needs
	// because an excerpt collapses whitespace.
	ScanEvidence(text string) (findings []output.Finding, evidence []string)
}

// engine is the rule engine every scan uses.
var engine Engine = newEngine()

// redactMarkdown removes the matched evidence from the delivered body. The
// exact span is tried first, then the collapsed excerpt.
func redactMarkdown(markdown string, findings []output.Finding, evidence []string) string {
	out := markdown
	for _, span := range evidence {
		if len(span) >= 12 {
			out = strings.ReplaceAll(out, span, "[redacted]")
		}
	}
	for _, f := range findings {
		excerpt := strings.TrimSuffix(f.Excerpt, "…")
		if len(excerpt) < 12 {
			continue // too short to remove without gutting real prose
		}
		out = strings.ReplaceAll(out, excerpt, "[redacted]")
	}
	return out
}
