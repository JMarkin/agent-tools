package textselect

import "testing"

func TestRanges(t *testing.T) {
	const body = "あ\r\n\nend"
	for input, want := range map[string]string{
		"1": "あ\r\n", "2": "\n", "3": "end", "1:2": "あ\r\n\n", ":2": "あ\r\n\n", "2:": "\nend", "01:03": body,
	} {
		r, err := Parse(input)
		if err != nil {
			t.Fatal(err)
		}
		span, err := r.Resolve(body)
		if err != nil {
			t.Fatal(err)
		}
		if got := body[span.Start:span.End]; got != want || span.Total != 3 || span.First < 1 || span.Last > 3 {
			t.Errorf("%q: %+v gives %q, want %q", input, span, got, want)
		}
	}
}

func TestInvalidRanges(t *testing.T) {
	for _, s := range []string{"", ":", "0", "0:", "1:0", "3:2", "1:2:3", "-1", "+2", "2 ", " 2", "1:+3", "abc", "999999999999999999999999999999"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{"1", "1:2", "2:", "2", ":3"} {
		r, err := Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Resolve(""); err == nil {
			t.Fatalf("accepted %q on empty text", s)
		}
		span, err := r.Resolve("x\n")
		if s == "1" {
			if err != nil || span.End != 2 || span.Total != 1 || span.First != 1 || span.Last != 1 {
				t.Fatal(span, err)
			}
		} else if err == nil {
			t.Errorf("accepted %q on one line", s)
		}
	}
}
