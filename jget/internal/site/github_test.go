package site

import (
	"strings"
	"testing"
)

func TestGitHubGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, GitHub{}, "github", "https://github.com/jget-dev/jget")
	if doc.Title != "jget-dev/jget" {
		t.Fatalf("title = %q", doc.Title)
	}
}

func TestGitHubReadmeDecorations(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, GitHub{}, "github_readme", "https://github.com/virustotal/yara-x")
	for _, unwanted := range []string{"[!", "[](http://github.com#"} {
		if strings.Contains(doc.Markdown, unwanted) {
			t.Fatalf("decoration %q survived:\n%s", unwanted, doc.Markdown)
		}
	}
	if first, _, _ := strings.Cut(doc.Markdown, "\n"); first != "## YARA-X" {
		t.Fatalf("first line = %q, want the README heading", first)
	}
}

func TestGitHubIssue(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head><title>Error on redirect chain · Issue #12 · jget-dev/jget</title></head><body>
<h1><bdi class="js-issue-title">Error on redirect chain</bdi></h1>
<div class="d-block comment-body markdown-body js-comment-body">
  <p>A 302 chain ends in an empty markdown.</p>
</div>
</body></html>`)
	doc, err := GitHub{}.Extract(body, mustURL(t, "https://github.com/jget-dev/jget/issues/12"))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Title != "Error on redirect chain" {
		t.Fatalf("title = %q", doc.Title)
	}
	if doc.Markdown != "A 302 chain ends in an empty markdown." {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
}

func TestGitHubBlob(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head><title>jget/main.go at main · jget-dev/jget</title></head><body>
<table class="highlight"><tr>
  <td class="blob-num">1</td><td class="blob-code"><span class="blob-code-inner">package main</span></td>
</tr><tr>
  <td class="blob-num">2</td><td class="blob-code"><span class="blob-code-inner">func main() {}</span></td>
</tr></table>
</body></html>`)
	doc, err := GitHub{}.Extract(body, mustURL(t, "https://github.com/jget-dev/jget/blob/main/main.go"))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Markdown != "```\npackage main\nfunc main() {}\n```" {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
}

func TestGitHubUnknownPage(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head><title>Explore</title></head><body><div>trending</div></body></html>`)
	if _, err := (GitHub{}).Extract(body, mustURL(t, "https://github.com/explore")); err == nil {
		t.Fatal("page without a known element accepted")
	}
}
