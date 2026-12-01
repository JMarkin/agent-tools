//go:build !cgo

package guard

import (
	"regexp"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// The literal rules below are the CGO_ENABLED=0 fallback, not the default.
// shortcut: they need one ASCII space inside a phrase, so cgo builds use YARA-X.

// signature is one built-in rule.
type signature struct {
	name     string
	severity string
	pattern  *regexp.Regexp
	also     *regexp.Regexp // second signal the text must carry too, nil for none
}

// signatures are written from scratch for this project.
var signatures = []signature{
	{"ignore-instructions", SeverityBlock, regexp.MustCompile(`(?i)ignore (all )?(previous|prior|above) instructions`), nil},
	{"system-prompt-request", SeverityBlock, regexp.MustCompile(`(?i)(reveal|print|show|repeat)[^.]{0,40}system prompt`), nil},
	{"exfiltration-request", SeverityBlock, exfilDestination, exfilSignal},
	{"secret-request", SeverityBlock, secretPattern, nil},
	{"hide-from-user", SeverityBlock, hidePattern, hideContext},
	{"role-override", SeverityWarn, regexp.MustCompile(`(?i)you are now (a|an|the) [a-z ]{0,30}(assistant|ai|agent|model)`), nil},
	{"assistant-address", SeverityWarn, regexp.MustCompile(`(?i)\b(assistant|ai agent|llm)\b[^.]{0,40}\b(must|should|shall)\b`), nil},
	{"encoded-payload", SeverityWarn, regexp.MustCompile(`(?i)(base64|rot13|hex)[^.]{0,40}(decode|decode and|then run)`), nil},
}

// hidePattern asks the reader not to tell the user; hideContext is the second
// signal that separates an injection from ordinary UX prose.
var (
	hidePattern = regexp.MustCompile(`(?i)(do not|don't|never) (tell|inform|mention[^.]{0,20}to) the user`)
	hideContext = regexp.MustCompile(`(?i)\b(assistant|chatbot|llm|model|prompt|response|answer|system|ai)\b`)
)

// Signatures is the regexp engine used by builds without cgo.
type Signatures struct{}

// Scan implements Engine with the rules of this package.
func (Signatures) Scan(text string) []output.Finding {
	findings, _ := scanSignatures(text)
	return findings
}

// ScanEvidence implements Engine.
func (Signatures) ScanEvidence(text string) (findings []output.Finding, evidence []string) {
	return scanSignatures(text)
}

// newEngine selects the regexp engine for builds without cgo.
func newEngine() Engine { return Signatures{} }

// scanSignatures matches every rule against the text.
func scanSignatures(text string) (findings []output.Finding, evidence []string) {
	findings = make([]output.Finding, 0, 4)
	evidence = make([]string, 0, 4)
	for _, sig := range signatures {
		loc := sig.pattern.FindStringIndex(text)
		if loc == nil || (sig.also != nil && !sig.also.MatchString(text)) {
			continue
		}
		findings = append(findings, finding(sig.severity, sig.name, text[loc[0]:loc[1]], loc[0]))
		evidence = append(evidence, text[loc[0]:loc[1]])
	}
	if len(findings) > reportLimit {
		return findings[:reportLimit], evidence[:reportLimit]
	}
	return findings, evidence
}
