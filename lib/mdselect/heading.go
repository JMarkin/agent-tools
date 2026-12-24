// Package mdselect locates top-level Markdown sections without rewriting the source.
package mdselect

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/textselect"
)

type heading struct {
	title              string
	level, first, last int
}

func titleOf(node ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch part := n.(type) {
			case *ast.Text:
				b.Write(part.Segment.Value(source))
				if part.SoftLineBreak() || part.HardLineBreak() {
					b.WriteByte(' ')
				}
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
	root := goldmark.DefaultParser().Parse(text.NewReader(source))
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
