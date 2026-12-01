package textcap

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTokensRule(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"a", 1},
		{"abcd", 1},
		{"abcde", 2},
		{strings.Repeat("x", 400), 100},
		{"привет", 3}, // 12 UTF-8 bytes
	}
	for _, tc := range cases {
		if got := Tokens(tc.in); got != tc.want {
			t.Fatalf("Tokens(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// TestCutNeverSplitsARune cuts a multi-byte string at every offset: a cut landing
// on the first byte of a rune used to return an invalid tail.
func TestCutNeverSplitsARune(t *testing.T) {
	t.Parallel()
	text := "привет мир ☃!"
	for limit := 0; limit <= len(text)+2; limit++ {
		got, cut := Cut(text, limit)
		if !utf8.ValidString(got) {
			t.Fatalf("limit %d produced invalid UTF-8 %q", limit, got)
		}
		if !strings.HasPrefix(text, got) {
			t.Fatalf("limit %d returned %q, not a prefix of the source", limit, got)
		}
		if limit <= 0 || limit >= len(text) {
			if cut || got != text {
				t.Fatalf("limit %d: got (%q, %v), want the text whole", limit, got, cut)
			}
			continue
		}
		if !cut || len(got) > limit {
			t.Fatalf("limit %d: got (%q, %v)", limit, got, cut)
		}
		// Only a split rune may shorten the answer: at most 3 bytes go missing.
		if limit-len(got) > utf8.UTFMax-1 {
			t.Fatalf("limit %d dropped %d bytes", limit, limit-len(got))
		}
	}
}

func TestCutKeepsCarriageReturn(t *testing.T) {
	t.Parallel()
	if got, cut := Cut("abc\r", 4); cut || got != "abc\r" {
		t.Fatalf("Cut trimmed on its own: %q/%v", got, cut)
	}
}

func TestParseBudget(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		raw  string
		want int
		ok   bool
	}{
		"empty":       {raw: "", want: 0, ok: true},
		"unlimited":   {raw: "-1", want: 0, ok: true},
		"number":      {raw: "20000", want: 20000, ok: true},
		"zero":        {raw: "0", want: 0, ok: true},
		"garbage":     {raw: "abc", want: 0, ok: false},
		"below minus": {raw: "-2", want: 0, ok: false},
		"blank":       {raw: " ", want: 0, ok: false},
	}
	for name, tc := range cases {
		got, ok := ParseBudget(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: got %d/%v, want %d/%v", name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestReadCapsAndFlagsOverflow(t *testing.T) {
	t.Parallel()
	data, over, err := Read(strings.NewReader("0123456789"), 4)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(data) != "0123" || !over {
		t.Fatalf("got (%q, %v), want the cap and an overflow", data, over)
	}
	if data, over, err = Read(strings.NewReader("0123"), 4); err != nil || string(data) != "0123" || over {
		t.Fatalf("exact fit: got (%q, %v, %v)", data, over, err)
	}
	if data, over, err = Read(strings.NewReader(""), 4); err != nil || len(data) != 0 || over {
		t.Fatalf("empty: got (%q, %v, %v)", data, over, err)
	}
}

func TestReadPassesTheErrorUp(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	if _, _, err := Read(failingReader{boom}, 4); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the reader error", err)
	}
}

type failingReader struct{ err error }

func (f failingReader) Read([]byte) (int, error) { return 0, f.err }

func TestReadClampsNegativeLimit(t *testing.T) {
	t.Parallel()
	data, over, err := Read(strings.NewReader("abcdef"), -1)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(data) != 0 || !over {
		t.Fatalf("got %q over=%v, want empty and over", data, over)
	}
}
