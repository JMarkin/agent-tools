// Package textselect maps one-based line ranges to exact byte spans.
package textselect

import (
	"errors"
	"strconv"
	"strings"
)

type Range struct{ first, last int }

type Span struct {
	First, Last, Total int
	Start, End         int
}

var (
	errSyntax = errors.New("expected a positive line number or range A:B, A: or :B")
	errBounds = errors.New("line range outside document")
)

func Parse(value string) (Range, error) {
	a, b, pair := strings.Cut(value, ":")
	if !pair {
		b = a
	}
	if a == "" && b == "" {
		return Range{}, errSyntax
	}
	first, err := number(a, 1)
	if err != nil {
		return Range{}, err
	}
	last, err := number(b, 0)
	if err != nil || last != 0 && last < first {
		return Range{}, errSyntax
	}
	return Range{first, last}, nil
}

func number(s string, fallback int) (int, error) {
	if s == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 || s[0] == '+' {
		return 0, errSyntax
	}
	return n, nil
}

// Index retains the original delimiters, with an EOF sentinel after the last line.
type Index []int

func Lines(body string) Index {
	offsets := Index{0}
	for i := range len(body) {
		if body[i] == '\n' {
			offsets = append(offsets, i+1)
		}
	}
	if offsets[len(offsets)-1] != len(body) {
		offsets = append(offsets, len(body))
	}
	return offsets
}

func (idx Index) Span(first, last int) (Span, error) {
	total := len(idx) - 1
	if first < 1 || last < first || last > total {
		return Span{}, errBounds
	}
	return Span{first, last, total, idx[first-1], idx[last]}, nil
}

func (r Range) Resolve(body string) (Span, error) {
	idx := Lines(body)
	if r.last == 0 {
		r.last = len(idx) - 1
	}
	return idx.Span(r.first, r.last)
}
