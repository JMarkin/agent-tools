package output

import (
	"math/rand"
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

func TestTruncateNoCap(t *testing.T) {
	t.Parallel()
	for _, max := range []int{0, -3} {
		body := "a short page"
		got, truncated := Truncate(body, max)
		if truncated || got != body {
			t.Fatalf("max=%d: got (%q, %v), want the body unchanged", max, got, truncated)
		}
	}
}

func TestTruncateWithinBudget(t *testing.T) {
	t.Parallel()
	doc := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 200)
	for _, max := range []int{1, 2, 5, 10, 40, 99, 300} {
		got, truncated := Truncate(doc, max)
		if !truncated {
			t.Fatalf("max=%d: expected truncation", max)
		}
		if n := Tokens(got); n > max {
			t.Fatalf("max=%d: result is %d tokens", max, n)
		}
		// A budget below the marker's own size can only carry a fragment of it.
		if max >= 13 && !strings.Contains(got, "truncated") {
			t.Fatalf("max=%d: marker missing in %q", max, got)
		}
		if !strings.HasPrefix(doc, strings.TrimSuffix(strings.SplitN(got, "\n\n_[", 2)[0], "")) {
			t.Fatalf("max=%d: retained text diverges from the source", max)
		}
	}
}

func TestTruncateKeepsValidUTF8(t *testing.T) {
	t.Parallel()
	doc := strings.Repeat("привет мир ", 100)
	got, _ := Truncate(doc, 7)
	if !utf8.ValidString(got) {
		t.Fatalf("truncated text is not valid UTF-8: %q", got)
	}
	if n := Tokens(got); n > 7 {
		t.Fatalf("result is %d tokens, want at most 7", n)
	}
}

func TestTruncateMarkerNamesDroppedTokens(t *testing.T) {
	t.Parallel()
	doc := strings.Repeat("word ", 1000) // 5000 bytes, 1250 tokens
	got, _ := Truncate(doc, 100)
	if !strings.Contains(got, "of 1250 estimated tokens") {
		t.Fatalf("marker does not name the total: %q", got)
	}
}

// TestTruncateProperty checks the cap over random documents.
func TestTruncateProperty(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(42))
	alphabet := []rune("abcdefgh 0123456789\\n#*-_абвгд")
	for i := 0; i < 200; i++ {
		doc := randomDoc(rng, alphabet)
		limit := rng.Intn(200) + 1
		got, truncated := Truncate(doc, limit)
		if Tokens(doc) <= limit {
			if truncated {
				t.Fatalf("document of %d tokens reported truncation at %d", Tokens(doc), limit)
			}
			continue
		}
		if !truncated {
			t.Fatalf("document of %d tokens was not truncated at %d", Tokens(doc), limit)
		}
		if n := Tokens(got); n > limit {
			t.Fatalf("limit %d produced %d tokens", limit, n)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("limit %d produced invalid UTF-8", limit)
		}
		if limit >= 13 && !strings.Contains(got, "truncated") {
			t.Fatalf("limit %d lost the marker: %q", limit, got)
		}
	}
}

// randomDoc builds a document from the alphabet.
func randomDoc(rng *rand.Rand, alphabet []rune) string {
	size := rng.Intn(4000)
	var b strings.Builder
	b.Grow(size)
	for i := 0; i < size; i++ {
		b.WriteRune(alphabet[rng.Intn(len(alphabet))])
	}
	return b.String()
}
