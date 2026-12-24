package mdselect

import (
	"strings"
	"testing"
)

const document = "intro\n# Deploy\n## **Run** [now](https://example.com)\n\n~~~text\n# hidden\n~~~\n> # quote\n\n- # list\n\nNext\n====\ntext\n"

func TestOutline(t *testing.T) {
	got := Outline(document)
	want := "2:11 # Deploy\n3:11 ## Run now\n12:14 # Next\n"
	if got != want {
		t.Fatalf("outline %q, want %q", got, want)
	}
	if Outline("plain text") != "" {
		t.Fatal("unexpected heading")
	}
	if got := Outline("# A\n# A"); got != "1:1 # A\n2:2 # A\n" {
		t.Fatal(got)
	}
}

func TestSection(t *testing.T) {
	for _, name := range []string{"", "deploy", "absent"} {
		if _, err := Section(document, name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if _, err := Section("# A\n# A", "A"); err == nil {
		t.Fatal("accepted ambiguous heading")
	}
	span, err := Section(document, "Deploy")
	if err != nil || span.First != 2 || span.Last != 11 || span.Total != 14 || document[span.Start:span.End] != document[6:len(document)-len("Next\n====\ntext\n")] {
		t.Fatalf("%+v %v", span, err)
	}
	span, err = Section(document, "Next")
	if err != nil || document[span.Start:span.End] != "Next\n====\ntext\n" {
		t.Fatalf("%+v %v", span, err)
	}
	if got := Outline("  # Hello `world`\r\nbody"); got != "1:2 # Hello world\n" {
		t.Fatal(got)
	}
}

func TestSelector(t *testing.T) {
	for _, kind := range []string{"lines", "section", "toc"} {
		var sel Selector
		bind := map[string]func(string) error{"lines": sel.Lines, "section": sel.Heading, "toc": sel.TOC}
		arg := map[string]string{"lines": "2", "section": "Deploy", "toc": "true"}[kind]
		if err := bind[kind](arg); err != nil || !sel.Active() {
			t.Fatal(kind, err)
		}
		if err := bind[kind](arg); err == nil {
			t.Fatal("duplicate accepted")
		}
		view, span, err := sel.Apply(document)
		if err != nil || span.Total != 14 || !strings.Contains(view, "Deploy") {
			t.Error(kind, span, err)
		}
	}
	var s Selector
	if s.Lines("0") == nil || s.Heading(" ") == nil || s.TOC("bad") == nil {
		t.Error("invalid selector accepted")
	}
	if _, _, err := s.Apply(document); err != nil {
		t.Fatal(err)
	}
	if err := s.Lines("100"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Apply(document); err == nil {
		t.Error("invalid range")
	}
}

func TestVisibleHeading(t *testing.T) {
	body := "# <https://example.org> <a@example.org>\n## A &amp; B &#43; `&amp;`"
	want := "1:2 # https://example.org a@example.org\n2:2 ## A & B + &amp;\n"
	if got := Outline(body); got != want {
		t.Errorf("outline %q, want %q", got, want)
	}
	if _, err := Section(body, "A & B + &amp;"); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyHeadingBoundary(t *testing.T) {
	for _, body := range []string{"# A\ntext\n#\nother", "# A\n```\n#\n```\n  #\nother"} {
		span, err := Section(body, "A")
		if err != nil || span.Last != span.Total-2 {
			t.Errorf("%q: %+v %v", body, span, err)
		}
	}
}
