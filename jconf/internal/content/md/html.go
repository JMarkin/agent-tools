package md

import (
	"bytes"
	"net/url"
	"slices"
	"sort"
	"strings"

	stdhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libhtmlmd "git.jmarkin.ru/jmarkin/agent-tools/lib/htmlmd"
)

// Options controls one storage → Markdown conversion.
type Options struct {
	// BaseURL, when set, turns relative links into absolute ones; nil leaves them alone.
	BaseURL *url.URL
}

// Result is one converted page body and what the conversion could not represent.
type Result struct {
	Markdown string
	// Dropped names the element names with no Markdown equivalent, deduplicated and sorted.
	Dropped []string
}

// ConvertStorage renders a Confluence storage body as Markdown.
func ConvertStorage(body []byte, o Options) (Result, error) {
	doc, err := stdhtml.Parse(bytes.NewReader(cdataAsText(body)))
	if err != nil {
		return Result{}, errs.Wrap(errs.Failure, err, "parse storage body")
	}
	root := contentRoot(doc)
	omitted := rewriteMacros(root)
	md, err := toMarkdown(root, o.BaseURL)
	if err != nil {
		return Result{}, errs.Wrap(errs.Failure, err, "convert storage body to markdown")
	}
	return Result{Markdown: md, Dropped: mergeDropped(dropped(root), omitted)}, nil
}

// rewriteMacros lowers the macros Markdown can express into plain HTML and
// returns the macro names it omitted entirely; it must run before toMarkdown.
func rewriteMacros(root *stdhtml.Node) []string {
	var omitted []string
	seen := map[string]struct{}{}
	var fix func(parent *stdhtml.Node)
	fix = func(parent *stdhtml.Node) {
		for n := parent.FirstChild; n != nil; {
			next := n.NextSibling
			if n.Type == stdhtml.ElementNode {
				fix(n)
				if name, ok := lowerMacro(parent, n); ok {
					if _, dup := seen[name]; !dup {
						seen[name] = struct{}{}
						omitted = append(omitted, name)
					}
				}
			}
			n = next
		}
	}
	fix(root)
	sort.Strings(omitted)
	return omitted
}

// lowerMacro rewrites one element in place under parent and names the macro it
// omitted, ok = false when the node stays as the generic renderer sees it.
func lowerMacro(parent, n *stdhtml.Node) (string, bool) {
	if n.Data == "ac:link" {
		return lowerLink(parent, n)
	}
	if n.Data != "ac:structured-macro" {
		return "", false
	}
	return lowerStructuredMacro(parent, n)
}

// lowerStructuredMacro handles one ac:structured-macro node.
func lowerStructuredMacro(parent, n *stdhtml.Node) (string, bool) {
	if macroName(n) == "code" {
		parent.InsertBefore(codeMacroToPre(n), n)
		parent.RemoveChild(n)
		return "", false
	}
	if hasMacroBody(n) {
		// info, expand, …: the generic renderer flattens the body.
		return "", false
	}
	if macroName(n) == "mermaid-cloud" {
		parent.InsertBefore(textPara("[diagram: "+or(macroParam(n, "filename"), "unnamed")+"]"), n)
		parent.RemoveChild(n)
		return "mermaid-cloud", true
	}
	// Parameter-only widgets (talk, toc, …) have no Markdown form.
	parent.RemoveChild(n)
	return macroName(n), true
}

// lowerLink rewrites an ac:link without a body so it keeps at least its target title.
func lowerLink(parent, n *stdhtml.Node) (string, bool) {
	if hasLinkBody(n) || linkTargetOf(n) == "" {
		return "", false
	}
	parent.InsertBefore(&stdhtml.Node{Type: stdhtml.TextNode, Data: linkTargetOf(n)}, n)
	parent.RemoveChild(n)
	return "", false
}

// macroName reads the ac:name attribute of a macro node.
func macroName(n *stdhtml.Node) string { return attrOf(n, "ac:name") }

// hasMacroBody reports whether the macro carries content beyond parameters.
func hasMacroBody(m *stdhtml.Node) bool {
	for c := m.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == stdhtml.ElementNode && c.Data != "ac:parameter" {
			return true
		}
	}
	return false
}

// macroParam returns the text of the ac:parameter named name, empty if absent.
func macroParam(m *stdhtml.Node, name string) string {
	for c := m.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == stdhtml.ElementNode && c.Data == "ac:parameter" && attrOf(c, "ac:name") == name {
			return textOf(c)
		}
	}
	return ""
}

// codeMacroToPre rewrites a code macro into pre>code, which the converter
// renders as a fenced block; the language parameter becomes the class.
func codeMacroToPre(m *stdhtml.Node) *stdhtml.Node {
	code := &stdhtml.Node{Type: stdhtml.ElementNode, Data: "code", DataAtom: atom.Code}
	if lang := macroParam(m, "language"); lang != "" {
		code.Attr = []stdhtml.Attribute{{Key: "class", Val: "language-" + lang}}
	}
	code.AppendChild(&stdhtml.Node{Type: stdhtml.TextNode, Data: textOf(childOf(m, "ac:plain-text-body"))})
	pre := &stdhtml.Node{Type: stdhtml.ElementNode, Data: "pre", DataAtom: atom.Pre}
	pre.AppendChild(code)
	return pre
}

// linkTargetOf names the page or attachment an ac:link points at, empty if none.
func linkTargetOf(l *stdhtml.Node) string {
	if t := childOf(l, "ri:page"); t != nil {
		return attrOf(t, "ri:content-title")
	}
	if t := childOf(l, "ri:attachment"); t != nil {
		return attrOf(t, "ri:filename")
	}
	return ""
}

// hasLinkBody reports whether the link carries text of its own; descendants,
// because the HTML parser nests siblings under an unclosed self-closed ri: tag.
func hasLinkBody(l *stdhtml.Node) bool {
	return hasDesc(l, "ac:plain-text-link-body") || hasDesc(l, "ac:rich-text-link-body")
}

// hasDesc reports whether any descendant element is named name.
func hasDesc(n *stdhtml.Node, name string) bool {
	found := false
	for c := n.FirstChild; c != nil && !found; c = c.NextSibling {
		if c.Type == stdhtml.ElementNode && c.Data == name {
			return true
		}
		found = hasDesc(c, name)
	}
	return found
}

// childOf returns the first child element named name, nil if absent.
func childOf(n *stdhtml.Node, name string) *stdhtml.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == stdhtml.ElementNode && c.Data == name {
			return c
		}
	}
	return nil
}

// attrOf reads one attribute value, empty if absent.
func attrOf(n *stdhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// textOf concatenates every text node under n, empty for nil.
func textOf(n *stdhtml.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	walk(n, func(x *stdhtml.Node) {
		if x.Type == stdhtml.TextNode {
			b.WriteString(x.Data)
		}
	})
	return b.String()
}

// textPara wraps one line of text into a paragraph node.
func textPara(s string) *stdhtml.Node {
	p := &stdhtml.Node{Type: stdhtml.ElementNode, Data: "p", DataAtom: atom.P}
	p.AppendChild(&stdhtml.Node{Type: stdhtml.TextNode, Data: s})
	return p
}

// or returns fallback when s is empty.
func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// mergeDropped unions the tree leftovers with the macros rewriteMacros omitted.
func mergeDropped(inTree, omitted []string) []string {
	out := append(slices.Clone(inTree), omitted...)
	sort.Strings(out)
	return slices.Compact(out)
}

var (
	cdataOpen  = []byte("<![CDATA[")
	cdataClose = []byte("]]>")
)

// cdataAsText turns CDATA sections into escaped text: the HTML parser drops them.
func cdataAsText(body []byte) []byte {
	if !bytes.Contains(body, cdataOpen) {
		return body
	}
	var out bytes.Buffer
	for {
		i := bytes.Index(body, cdataOpen)
		if i < 0 {
			out.Write(body)
			return out.Bytes()
		}
		out.Write(body[:i])
		rest := body[i+len(cdataOpen):]
		j := bytes.Index(rest, cdataClose)
		if j < 0 {
			out.Write(body[i:])
			return out.Bytes()
		}
		out.WriteString(stdhtml.EscapeString(string(rest[:j])))
		body = rest[j+len(cdataClose):]
	}
}

// contentRoot returns the body element; a storage fragment parses into one.
func contentRoot(doc *stdhtml.Node) *stdhtml.Node {
	for n := doc.FirstChild; n != nil; n = n.NextSibling {
		if n.Type != stdhtml.ElementNode {
			continue
		}
		if n.Data == "body" {
			return n
		}
	}
	return doc
}

// toMarkdown renders a node with the shared converter, plugin set and cleanup.
func toMarkdown(n *stdhtml.Node, base *url.URL) (string, error) {
	return libhtmlmd.ToMarkdown(n, base)
}

// dropped collects the storage-only element names left in the tree.
func dropped(root *stdhtml.Node) []string {
	seen := make(map[string]struct{})
	walk(root, func(n *stdhtml.Node) {
		if n.Type == stdhtml.ElementNode && storageOnly(n.Data) {
			seen[n.Data] = struct{}{}
		}
	})
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// storageOnly reports whether an element is Confluence storage without a Markdown
// equivalent: macros, layouts, tasks and references to other pages or attachments.
func storageOnly(name string) bool {
	return strings.HasPrefix(name, "ac:") || strings.HasPrefix(name, "ri:")
}

// walk calls fn for n and every descendant.
func walk(n *stdhtml.Node, fn func(*stdhtml.Node)) {
	fn(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}
