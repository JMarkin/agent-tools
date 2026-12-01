package quality

import (
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
)

// body is a realistic article long enough to pass the thin threshold.
var body = "The release fixes three long-standing bugs and the compiler is faster." +
	" Existing code keeps compiling, and the release notes list every change." +
	" This paragraph is deliberately long enough to clear the thin threshold."

func TestClassify(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		in     Input
		want   string
		reason string
	}{
		{
			name: "article",
			in:   Input{Status: 200, Document: content.Document{Markdown: body}},
			want: content.ClassContent,
		},
		{
			name: "short body",
			in:   Input{Status: 200, Document: content.Document{Markdown: "Loading…"}},
			want: content.ClassThin,
		},
		{
			name: "empty body",
			in:   Input{Status: 200},
			want: content.ClassThin,
		},
		{
			name: "http error",
			in:   Input{Status: 404, Document: content.Document{Markdown: body}},
			want: content.ClassErrorPage,
		},
		{
			name: "cloudflare interstitial",
			in:   Input{Status: 200, HTML: []byte("<html><body><h1>Just a moment...</h1></body></html>")},
			want: content.ClassChallenge,
		},
		{
			name: "challenge in markdown",
			in:   Input{Status: 200, Document: content.Document{Markdown: body + " Checking your browser before accessing."}},
			want: content.ClassChallenge,
		},
		{
			name: "block page",
			in:   Input{Status: 200, HTML: []byte(`<html><body><p>Access denied</p></body></html>`)},
			want: content.ClassChallenge,
		},
		{
			name: "password form",
			in: Input{
				Status:   200,
				HTML:     []byte(`<html><body><form><input type="password"></form></body></html>`),
				Document: content.Document{Markdown: body},
			},
			want: content.ClassLoginWall,
		},
		{
			name: "signin wording",
			in:   Input{Status: 200, Document: content.Document{Markdown: body + " Please log in to continue reading."}},
			want: content.ClassLoginWall,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Classify(tc.in)
			if got.Class != tc.want {
				t.Fatalf("Classify = %q (%v), want %q", got.Class, got.Reasons, tc.want)
			}
		})
	}
}

func TestRejectedCoversEveryFailureClass(t *testing.T) {
	t.Parallel()
	for _, class := range []string{content.ClassThin, content.ClassLoginWall, content.ClassErrorPage, content.ClassChallenge} {
		if !content.Rejected(class) {
			t.Fatalf("%q is not rejected", class)
		}
	}
	if content.Rejected(content.ClassContent) {
		t.Fatal("content is rejected")
	}
}

func TestOrdinaryProseIsNeverFlagged(t *testing.T) {
	t.Parallel()
	ordinary := strings.Repeat("Ordinary prose about garden tools and the weather. ", 20)
	got := Classify(Input{Status: 200, Document: content.Document{Markdown: ordinary}})
	if got.Class != content.ClassContent {
		t.Fatalf("ordinary prose classified as %q: %v", got.Class, got.Reasons)
	}
}
