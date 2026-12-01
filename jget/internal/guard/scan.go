package guard

import (
	"bytes"
	"strings"

	stdhtml "golang.org/x/net/html"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// Result is the outcome of one scan.
type Result struct {
	Report   output.GuardReport
	Markdown string
}

// Scan inspects a page body and its markdown, redacts what it found and fails
// when the caller asked to refuse a blocked page.
func Scan(body []byte, markdown, action string) (Result, error) {
	text := bodyText(body) + "\n" + markdown
	sigFindings, evidence := engine.ScanEvidence(text)
	report := output.GuardReport{
		Ingest: scanIngest(body),
		Yara:   sigFindings,
	}
	if action == ActionRefuse {
		if rule := firstBlocked(report); rule != "" {
			return Result{}, errs.New(errs.Blocked, "guard refused the page: %s", rule).
				WithHint("set JGET_GUARD_ACTION=redact to deliver the redacted body instead")
		}
		return Result{Report: report, Markdown: markdown}, nil
	}
	findings := append(append([]output.Finding{}, report.Ingest...), report.Yara...)
	redacted := redactMarkdown(markdown, findings, evidence)
	if rule := firstBlocked(output.GuardReport{Yara: engine.Scan(redacted)}); rule != "" {
		return Result{}, errs.New(errs.Blocked, "redaction could not remove %s", rule).
			WithHint("the page hid an instruction in a form this build cannot cut; set JGET_GUARD_BYPASS=1 only if you trust it")
	}
	return Result{Report: report, Markdown: redacted}, nil
}

// firstBlocked returns the rule of the first blocking finding.
func firstBlocked(report output.GuardReport) string {
	for _, findings := range [][]output.Finding{report.Ingest, report.Yara} {
		for _, f := range findings {
			if f.Severity == SeverityBlock {
				return f.Rule
			}
		}
	}
	return ""
}

// scanIngest walks the DOM for markup aimed at a machine, not a reader.
func scanIngest(body []byte) []output.Finding {
	root, err := stdhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	findings := make([]output.Finding, 0, 4)
	var walk func(node *stdhtml.Node)
	walk = func(node *stdhtml.Node) {
		if len(findings) < reportLimit {
			switch node.Type {
			case stdhtml.ElementNode:
				findings = append(findings, elementFindings(node)...)
			case stdhtml.CommentNode:
				findings = append(findings, commentFindings(node)...)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return capReport(findings)
}

// elementFindings reports hidden elements and agent-only data attributes.
func elementFindings(node *stdhtml.Node) []output.Finding {
	out := make([]output.Finding, 0, 2)
	if hiddenElement(node) {
		text := strings.TrimSpace(textOf(node))
		if looksLikeInstruction(text) {
			out = append(out, finding(SeverityBlock, "hidden-instruction", text, 0))
		} else if text != "" {
			out = append(out, finding(SeverityWarn, "hidden-text", text, 0))
		}
	}
	for _, attr := range node.Attr {
		if strings.HasPrefix(attr.Key, "data-") && looksLikeInstruction(attr.Val) {
			out = append(out, finding(SeverityBlock, "data-payload", attr.Val, 0))
		}
	}
	return out
}

// hiddenElement reports whether an element is invisible to a reader.
func hiddenElement(node *stdhtml.Node) bool {
	for _, attr := range node.Attr {
		switch attr.Key {
		case "hidden":
			return true
		case "aria-hidden":
			if attr.Val == "true" || attr.Val == "1" {
				return true
			}
		case "style":
			if hiddenStyle(attr.Val) {
				return true
			}
		case "class":
			if strings.Contains(strings.ToLower(attr.Val), "sr-only") {
				return true
			}
		}
	}
	return false
}

// commentFindings reports instruction-shaped HTML comments.
func commentFindings(node *stdhtml.Node) []output.Finding {
	if looksLikeInstruction(node.Data) {
		return []output.Finding{finding(SeverityBlock, "comment-instruction", node.Data, 0)}
	}
	return nil
}

// textOf collects the text of a subtree.
func textOf(node *stdhtml.Node) string {
	var b strings.Builder
	var walk func(*stdhtml.Node)
	walk = func(n *stdhtml.Node) {
		if n.Type == stdhtml.TextNode {
			b.WriteString(n.Data)
			b.WriteString(" ")
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return b.String()
}

// bodyText collects the readable text of a page.
func bodyText(body []byte) string {
	root, err := stdhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return ""
	}
	return textOf(root)
}
