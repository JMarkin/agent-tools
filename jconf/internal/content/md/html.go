package md

import (
	"bytes"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	mdbase "github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	stdhtml "golang.org/x/net/html"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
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
	md, err := toMarkdown(root, o.BaseURL)
	if err != nil {
		return Result{}, errs.Wrap(errs.Failure, err, "convert storage body to markdown")
	}
	return Result{Markdown: md, Dropped: dropped(root)}, nil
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

// toMarkdown renders a node with jget's converter, plugin set and link handling.
// shortcut: jget exposes no importable package; switch to it when it does.
func toMarkdown(n *stdhtml.Node, base *url.URL) (string, error) {
	conv := converter.NewConverter(converter.WithPlugins(
		mdbase.NewBasePlugin(),
		commonmark.NewCommonmarkPlugin(),
		table.NewTablePlugin(),
	))
	var opts []converter.ConvertOptionFunc
	if base != nil {
		// Scheme included: a bare host would render every relative link as http.
		opts = append(opts, converter.WithDomain(base.Scheme+"://"+base.Host))
	}
	out, err := conv.ConvertNode(n, opts...)
	if err != nil {
		return "", err
	}
	return tidy(string(out)), nil
}

// emptyLinkLine matches a line made only of links without text.
var emptyLinkLine = regexp.MustCompile(`^(?:\[\]\([^)]*\)[ \t]*)+$`)

// tidy trims blank edges and squeezes runs of blank lines.
func tidy(md string) string {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			blank++
			if blank > 1 {
				continue
			}
			out = append(out, "")
			continue
		}
		if emptyLinkLine.MatchString(line) {
			continue
		}
		blank = 0
		out = append(out, strings.TrimRight(line, " "))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// dropped collects the storage-only element names in the tree.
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
