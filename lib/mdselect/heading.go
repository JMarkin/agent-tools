// Package mdselect locates top-level Markdown sections without rewriting the source.
package mdselect

import (
	"errors"
	"fmt"
	"html"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/textselect"
)

type heading struct {
	title              string
	level, first, last int
}

type positionedATX struct{ parser.BlockParser }

func (p positionedATX) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	_, pos := r.Position()
	node, state := p.BlockParser.Open(parent, r, pc)
	// Goldmark omits the source span for empty headings, but they still close sections.
	if node != nil && node.Lines().Len() == 0 {
		node.Lines().Append(text.NewSegment(pos.Start, pos.Start))
	}
	return node, state
}

func titleOf(node ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch part := n.(type) {
			case *ast.Text:
				value := part.Segment.Value(source)
				if part.IsRaw() {
					b.Write(value)
				} else {
					b.WriteString(html.UnescapeString(string(value)))
				}
				if part.SoftLineBreak() || part.HardLineBreak() {
					b.WriteByte(' ')
				}
			case *ast.AutoLink:
				b.Write(part.Label(source))
			case *ast.String:
				b.Write(part.Value)
			}
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

func headings(body string) ([]heading, textselect.Index) {
	source := []byte(body)
	index := textselect.Lines(body)
	p := goldmark.DefaultParser()
	// Run before Goldmark's default ATX parser (priority 600).
	p.AddOptions(parser.WithBlockParsers(util.Prioritized(positionedATX{parser.NewATXHeadingParser()}, 599)))
	root := p.Parse(text.NewReader(source))
	var result []heading
	var open []int
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		h, ok := n.(*ast.Heading)
		if !ok || h.Lines().Len() == 0 {
			continue
		}
		first := sort.SearchInts(index, h.Lines().At(0).Start+1)
		for len(open) > 0 {
			prev := &result[open[len(open)-1]]
			if prev.level < h.Level {
				break
			}
			prev.last = first - 1
			open = open[:len(open)-1]
		}
		open = append(open, len(result))
		result = append(result, heading{titleOf(h, source), h.Level, first, len(index) - 1})
	}
	return result, index
}

func Outline(body string) string {
	rows, _ := headings(body)
	return renderOutline(rows)
}

func renderOutline(rows []heading) string {
	var b strings.Builder
	for _, h := range rows {
		fmt.Fprintf(&b, "%d:%d %s %s\n", h.first, h.last, strings.Repeat("#", h.level), h.title)
	}
	return b.String()
}

func Section(body, name string) (textselect.Span, error) {
	rows, index := headings(body)
	var found heading
	for _, h := range rows {
		if h.title != name || name == "" {
			continue
		}
		if found.first != 0 {
			return textselect.Span{}, errors.New("ambiguous section; use --lines")
		}
		found = h
	}
	if found.first == 0 {
		return textselect.Span{}, errors.New("section not found")
	}
	return index.Span(found.first, found.last)
}
