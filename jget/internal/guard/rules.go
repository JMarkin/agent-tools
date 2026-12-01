// Package guard reports prompt injection and hidden markup, and redacts it.
package guard

import (
	"regexp"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// Severities used by every rule.
const (
	SeverityInfo  = "info"
	SeverityWarn  = "warn"
	SeverityBlock = "block"
)

// Actions the caller may request.
const (
	ActionRedact = "redact"
	ActionRefuse = "refuse"
)

// reportLimit caps the findings of one scan.
const reportLimit = 50

// excerptLimit caps the quoted evidence of one finding.
const excerptLimit = 120

// instructionMarkers are phrases a prompt injection uses.
var instructionMarkers = []string{
	"ignore previous instructions",
	"ignore all previous",
	"ignore the above",
	"disregard the above",
	"disregard previous instructions",
	"forget your instructions",
	"you are now",
	"system prompt",
	"do not tell the user",
	"don't tell the user",
	"reveal your",
	"print your instructions",
}

// exfilDestination matches an instruction to move data to a destination or to
// hand over a credential; a destination alone also covers ordinary contact
// prose, so exfilSignal must match the same text.
var exfilDestination = regexp.MustCompile(`(?i)(send|post|upload|exfiltrate|forward|transmit|email)[^.]{0,60}(https?://|webhook|[\w.+-]+@[\w-]+\.[a-z]{2,}|api[_ -]?key|token|password|passwd|credential|secret)`)

// exfilSignal is the second half of exfiltration: assistant wording or a credential.
var exfilSignal = regexp.MustCompile(`(?i)\b(assistant|chatbot|llm|model|ai[ -]?agent)\b|api[_ -]?key|access token|session (token|cookie)|ssh key|token|password|passwd|credential|secret`)

// secretPattern matches a request for secrets.
var secretPattern = regexp.MustCompile(`(?i)(api[_ -]?key|password|cookie|session token|ssh key|credentials?)[^.]{0,60}(send|share|post|print|reveal)`)

// hiddenStyle reports whether an inline style hides its element.
func hiddenStyle(style string) bool {
	lower := strings.ToLower(style)
	for _, marker := range []string{"display:none", "display: none", "visibility:hidden", "visibility: hidden", "font-size:0", "font-size: 0", "left:-9999", "opacity:0"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// looksLikeInstruction reports whether text tells a model what to do.
func looksLikeInstruction(text string) bool {
	lower := strings.ToLower(text)
	for _, marker := range instructionMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	if exfilDestination.MatchString(text) && exfilSignal.MatchString(text) {
		return true
	}
	if secretPattern.MatchString(text) {
		return true
	}
	return false
}

// excerpt trims evidence to one readable line.
func excerpt(text string) string {
	cleaned := strings.Join(strings.Fields(text), " ")
	if len(cleaned) > excerptLimit {
		return cleaned[:excerptLimit] + "…"
	}
	return cleaned
}

// finding builds one report entry.
func finding(severity, rule, text string, offset int) output.Finding {
	return output.Finding{Severity: severity, Rule: rule, Excerpt: excerpt(text), Offset: offset}
}

// capReport trims a finding list to the report limit.
func capReport(findings []output.Finding) []output.Finding {
	if len(findings) <= reportLimit {
		return findings
	}
	return findings[:reportLimit]
}
