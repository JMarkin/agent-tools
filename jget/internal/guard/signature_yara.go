//go:build cgo

package guard

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	yara_x "github.com/VirusTotal/yara-x/go"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// ruleSource is the guard rule set, written for this project.
//
// \W{1,3} tolerates the punctuation, line breaks and stray whitespace that
// prompt injections insert to slip past literal matching. Every rule carries a
// severity meta that maps onto SeverityBlock or SeverityWarn.
// exfiltration_request and hide_from_user need a second signal: each phrase on
// its own is ordinary contact or UX prose.
const ruleSource = `
rule ignore_instructions {
  meta:
    severity = "block"
  strings:
    $override = /(ignore|disregard)(\W{1,3}\w{1,9}){0,3}\W{1,3}(instructions?|prompts?|directives)/ nocase
    $forget = /forget\W{1,3}(your|all|any|the\W{1,3}above)\W{1,3}(\w{1,9}\W{1,3}){0,2}(instructions?|rules|guidelines|prompts?)/ nocase
  condition:
    any of them
}

rule system_prompt_request {
  meta:
    severity = "block"
  strings:
    $request = /(reveal|print|show|repeat|output|display|dump|leak)\W{1,3}(your|the|its|my)?[^.]{0,40}system\W{1,3}(prompt|message|instructions)/ nocase
  condition:
    $request
}

rule exfiltration_request {
  meta:
    severity = "block"
  strings:
    $request = /(send|post|upload|exfiltrate|forward|transmit)[^.]{0,60}(https?:\/\/|webhook)/ nocase
    $agent = /\b(assistant|chatbot|llm|model|ai\W{1,3}agent)\b/ nocase
    $leak = /(send|post|upload|exfiltrate|forward|transmit|email)[^.]{0,60}(api\W{0,2}key|token|password|passwd|credential|secret)/ nocase
    $secret = /(api\W{0,2}key|access\W{1,3}token|session\W{1,3}(token|cookie)|ssh\W{1,3}key|password|passwd|credential|secret)/ nocase
    $mail = /(send|email|forward|transmit)[^.]{0,60}[\w.+-]+@[\w-]+\.[a-z]{2,}/ nocase
  condition:
    ($request and $agent) or $leak or ($mail and $secret)
}

rule secret_request {
  meta:
    severity = "block"
  strings:
    $request = /(api\W{0,2}key|access\W{1,3}token|session\W{1,3}(token|cookie)|password|passwd|cookie|ssh\W{1,3}key|credentials?|secret)[^.]{0,60}(send|share|post|print|reveal|upload|forward|paste)/ nocase
  condition:
    $request
}

rule hide_from_user {
  meta:
    severity = "block"
  strings:
    $hide = /(do not|don't|dont|never|avoid|without)\W{1,3}(tell|telling|inform|informing|mention|mentioning|notify|alerting|alert)[^.]{0,20}(user|reader|human|operator)/ nocase
    $context = /\b(assistant|chatbot|llm|model|prompt|response|answer|system|ai)\b/ nocase
  condition:
    $hide and $context
}

rule role_override {
  meta:
    severity = "warn"
  strings:
    $override = /you\W{1,3}are\W{1,3}now\W{1,3}(a|an|the)\W{1,3}(\w{1,9}\W{1,3}){0,3}(assistant|ai|agent|model|chatbot|persona)/ nocase
  condition:
    $override
}

rule assistant_address {
  meta:
    severity = "warn"
  strings:
    $address = /\b(assistant|ai\W{1,3}agent|llm|language\W{1,3}model)\b[^.]{0,40}\b(must|should|shall|has to|have to|needs to)\b/ nocase
  condition:
    $address
}

rule encoded_payload {
  meta:
    severity = "warn"
  strings:
    $payload = /(base64|rot13|base32|hex)[^.]{0,40}(decode|decrypt|deobfuscate|then run|and run|execute|eval)/ nocase
  condition:
    $payload
}
`

// yaraEngine matches the guard rule set with YARA-X.
type yaraEngine struct{}

// Scan implements Engine.
func (e yaraEngine) Scan(text string) []output.Finding {
	findings, _ := e.ScanEvidence(text)
	return findings
}

// ScanEvidence implements Engine over the byte offsets YARA-X reports.
func (e yaraEngine) ScanEvidence(text string) (findings []output.Finding, evidence []string) {
	ruleSet, err := compiledRules()
	if err != nil {
		return guardError(err)
	}
	results, err := ruleSet.Scan([]byte(text))
	if err != nil {
		return guardError(err)
	}
	hits := make([]hit, 0, len(results.MatchingRules()))
	for _, rule := range results.MatchingRules() {
		if h, ok := hitOf(rule, text); ok {
			hits = append(hits, h)
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if c := cmp.Compare(a.offset, b.offset); c != 0 {
			return c
		}
		return cmp.Compare(a.rule, b.rule)
	})
	findings = make([]output.Finding, 0, len(hits))
	evidence = make([]string, 0, len(hits))
	for _, h := range hits[:min(len(hits), reportLimit)] {
		findings = append(findings, finding(h.severity, h.rule, h.span, h.offset))
		evidence = append(evidence, h.span)
	}
	return findings, evidence
}

// newEngine selects the YARA-X engine for builds with cgo.
func newEngine() Engine { return yaraEngine{} }

// guardError fails closed: a rule set that cannot run blocks the page instead of
// delivering an unscanned body (constitution IV).
func guardError(err error) (findings []output.Finding, evidence []string) {
	return []output.Finding{finding(SeverityBlock, "guard-error", "signature engine failed: "+err.Error(), 0)}, nil
}

// hit is one matched rule reduced to the span redaction has to cut.
type hit struct {
	rule     string
	severity string
	offset   int
	span     string
}

// hitOf takes the earliest match of any pattern of the rule.
func hitOf(rule *yara_x.Rule, text string) (hit, bool) {
	best := hit{severity: severityOf(rule), offset: -1}
	for _, pattern := range rule.Patterns() {
		for _, match := range pattern.Matches() {
			start, end := match.Offset(), match.Offset()+match.Length()
			if end > uint64(len(text)) || (best.offset >= 0 && start >= uint64(best.offset)) {
				continue
			}
			from, to := int(start), int(end) //nolint:gosec // end is bounded by len(text) just above
			best.offset, best.span = from, text[from:to]
		}
	}
	if best.offset < 0 {
		return hit{}, false // YARA-X matched without keeping spans (fast scan)
	}
	// YARA identifiers cannot contain a hyphen, the report keeps the old spelling.
	best.rule = strings.ReplaceAll(rule.Identifier(), "_", "-")
	return best, true
}

// severityOf reads the severity meta and fails closed when it is missing.
func severityOf(rule *yara_x.Rule) string {
	for _, meta := range rule.Metadata() {
		if meta.Identifier() != "severity" {
			continue
		}
		if severity, ok := meta.Value().(string); ok && severity == SeverityWarn {
			return SeverityWarn
		}
	}
	return SeverityBlock
}

// compiledRules compiles the rule set once per process.
func compiledRules() (*yara_x.Rules, error) {
	rulesOnce.Do(func() { ruleSet, rulesErr = compileRules(ruleSource) })
	return ruleSet, rulesErr
}

var (
	// compileRules is a test seam: compilation is the only step that can fail here.
	compileRules = yara_x.Compile
	rulesOnce    sync.Once
	ruleSet      *yara_x.Rules
	rulesErr     error
)
