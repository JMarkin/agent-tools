package md

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// expected is what a case asserts about one section.
type expected struct {
	heading string
	level   int
	body    string
}

func TestSplit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		want []expected
	}{
		{
			name: "two sections",
			body: `<h1>One</h1><p>first</p><h1>Two</h1><p>second</p>`,
			want: []expected{
				{heading: "One", level: 1, body: `<p>first</p>`},
				{heading: "Two", level: 1, body: `<p>second</p>`},
			},
		},
		{
			name: "nested headings keep their parent body whole",
			body: `<h1>A</h1><h2>B</h2><p>b</p><h2>C</h2><h1>D</h1>`,
			want: []expected{
				{heading: "A", level: 1, body: `<h2>B</h2><p>b</p><h2>C</h2>`},
				{heading: "B", level: 2, body: `<p>b</p>`},
				{heading: "C", level: 2, body: ``},
				{heading: "D", level: 1, body: ``},
			},
		},
		{
			name: "no headings",
			body: `<p>only text</p>`,
			want: nil,
		},
		{
			name: "heading inside a macro is not a boundary",
			body: `<ac:structured-macro ac:name="info"><ac:rich-text-body><h2>Inside</h2></ac:rich-text-body></ac:structured-macro><h2>Real</h2><p>t</p>`,
			want: []expected{
				{heading: "Real", level: 2, body: `<p>t</p>`},
			},
		},
		{
			name: "heading inside a div or layout is not a boundary",
			body: `<div><h3>Hidden</h3></div><ac:layout><ac:layout-cell><h2>Cell</h2></ac:layout-cell></ac:layout><h2>Shown</h2>`,
			want: []expected{
				{heading: "Shown", level: 2, body: ``},
			},
		},
		{
			name: "attributes are kept out of the heading text",
			body: `<h2 id="x" class="y">Title</h2><p>t</p>`,
			want: []expected{
				{heading: "Title", level: 2, body: `<p>t</p>`},
			},
		},
		{
			name: "inline markup inside the heading is flattened",
			body: `<h2>Foo <code>bar</code> baz</h2><p>t</p>`,
			want: []expected{
				{heading: "Foo bar baz", level: 2, body: `<p>t</p>`},
			},
		},
		{
			name: "empty heading",
			body: `<h2></h2><p>x</p>`,
			want: []expected{
				{heading: "", level: 2, body: `<p>x</p>`},
			},
		},
		{
			name: "heading left open by a truncated body",
			body: `<h2>Open`,
			want: []expected{
				{heading: "Open", level: 2, body: ``},
			},
		},
		{
			name: "utf-8 offsets stay on rune boundaries",
			body: `<h2>Заголовок 🚀</h2><p>текст</p><h2>Второй</h2>`,
			want: []expected{
				{heading: "Заголовок 🚀", level: 2, body: `<p>текст</p>`},
				{heading: "Второй", level: 2, body: ``},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Split([]byte(tc.body))
			if err != nil {
				t.Fatalf("split: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d sections, want %d: %+v", len(got), len(tc.want), got)
			}
			checkSections(t, tc.body, got, tc.want)
		})
	}
}

// checkSections compares every result with its expectation and checks the offsets.
func checkSections(t *testing.T, body string, got []Section, want []expected) {
	t.Helper()
	if len(got) == 0 {
		return
	}
	for i, w := range want {
		s := got[i]
		if s.Heading != w.heading || s.Level != w.level {
			t.Fatalf("section %d = level %d %q, want level %d %q", i, s.Level, s.Heading, w.level, w.heading)
		}
		if string(s.Body) != w.body {
			t.Fatalf("section %q body = %q, want %q", s.Heading, s.Body, w.body)
		}
		checkOffsets(t, body, got, i)
		checkOrder(t, got, i)
	}
	if last := got[len(got)-1]; last.End != len(body) {
		t.Fatalf("last section ends at %d, want %d", last.End, len(body))
	}
}

// checkOffsets asserts a section's span is inside the body and lands on rune boundaries.
func checkOffsets(t *testing.T, body string, sections []Section, i int) {
	t.Helper()
	s := sections[i]
	if s.Start < 0 || s.End < s.Start || s.End > len(body) {
		t.Fatalf("section %d offsets [%d:%d] outside [0:%d]", i, s.Start, s.End, len(body))
	}
	for _, off := range []int{s.Start, s.End} {
		if off < len(body) && !utf8.RuneStart(body[off]) {
			t.Fatalf("section %d offset %d splits a rune", i, off)
		}
	}
}

// checkOrder asserts the spans line up: a section ends where the next same-level one starts.
func checkOrder(t *testing.T, sections []Section, i int) {
	t.Helper()
	s := sections[i]
	if i == 0 {
		return
	}
	prev := sections[i-1]
	if prev.End < s.Start {
		t.Fatalf("section %d starts before section %d ends", i, i-1)
	}
	if s.Level <= prev.Level && prev.End != s.Start {
		t.Fatalf("section %d ends at %d, expected %d", i-1, prev.End, s.Start)
	}
}

func TestSplitReplacesOneSection(t *testing.T) {
	t.Parallel()
	body := `<h1>Keep</h1><p>untouched</p><h1>Change</h1><p>old</p><h2>Sub</h2><p>tail</p><h1>Keep too</h1>`
	sections, err := Split([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var target *Section
	for i := range sections {
		if sections[i].Heading == "Change" {
			target = &sections[i]
		}
	}
	if target == nil {
		t.Fatalf("no Change section in %+v", sections)
	}
	replacement := "<p>new</p>"
	bodyStart := target.End - len(target.Body)
	got := body[:bodyStart] + replacement + body[target.End:]
	if !strings.HasPrefix(got, `<h1>Keep</h1><p>untouched</p><h1>Change</h1><p>new</p>`) {
		t.Fatalf("prefix mangled: %s", got)
	}
	if !strings.HasSuffix(got, `<h1>Keep too</h1>`) {
		t.Fatalf("suffix mangled: %s", got)
	}
	if strings.Contains(got, "old") || strings.Contains(got, "Sub") {
		t.Fatalf("old section survived: %s", got)
	}
}
