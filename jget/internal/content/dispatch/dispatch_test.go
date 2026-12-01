package dispatch

import "testing"

func TestKindOf(t *testing.T) {
	t.Parallel()
	cases := []struct {
		contentType string
		want        Kind
	}{
		{"text/html; charset=utf-8", HTML},
		{"application/xhtml+xml", HTML},
		{"application/json", JSON},
		{"application/ld+json; charset=utf-8", JSON},
		{"text/plain", Plain},
		{"text/markdown", Plain},
		{"application/pdf", PDF},
		{"image/png", Raw},
		{"application/octet-stream", Raw},
		{"", Raw},
		{"garbage", Raw},
	}
	for _, tc := range cases {
		if got := KindOf(tc.contentType); got != tc.want {
			t.Fatalf("KindOf(%q) = %q, want %q", tc.contentType, got, tc.want)
		}
	}
}

func TestIsMarkdown(t *testing.T) {
	t.Parallel()
	if !IsMarkdown("text/markdown; charset=utf-8") || !IsMarkdown("text/x-markdown") {
		t.Fatal("markdown content type not recognized")
	}
	if IsMarkdown("text/plain") || IsMarkdown("text/html") {
		t.Fatal("plain text mistaken for markdown")
	}
}

func TestKindOfBodySniffs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		body string
		want Kind
	}{
		{"<!DOCTYPE html><html></html>", HTML},
		{"<html><body>x</body></html>", HTML},
		{`{"a":1}`, JSON},
		{"[1,2,3]", JSON},
		{"%PDF-1.7\n", PDF},
		{"hello there", Plain},
		{"", Raw},
	}
	for _, tc := range cases {
		if got := KindOfBody([]byte(tc.body)); got != tc.want {
			t.Fatalf("KindOfBody(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
}
