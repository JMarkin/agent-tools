// Package htmlmd renders one DOM node as markdown, so every tool speaks the same
// markdown flavor and a table or entity fix lands in one place.
package htmlmd

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	mdplugbase "github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	stdhtml "golang.org/x/net/html"
)

// ToMarkdown converts node. base resolves relative links when it is set; the
// scheme travels with the host, because a bare host renders every relative link
// as http.
func ToMarkdown(node *stdhtml.Node, base *url.URL) (string, error) {
	conv := converter.NewConverter(converter.WithPlugins(
		mdplugbase.NewBasePlugin(), commonmark.NewCommonmarkPlugin(),
		table.NewTablePlugin(),
	))
	var opts []converter.ConvertOptionFunc
	if base != nil {
		opts = append(opts, converter.WithDomain(base.Scheme+"://"+base.Host))
	}
	out, err := conv.ConvertNode(node, opts...)
	if err != nil {
		return "", err
	}
	return Tidy(string(out)), nil
}

// emptyLinkLine matches a line made only of links without text.
var emptyLinkLine = regexp.MustCompile(`^(?:\[\]\([^)]*\)[ \t]*)+$`)

// Tidy trims blank edges, squeezes runs of blank lines and drops textless links.
func Tidy(md string) string {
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
