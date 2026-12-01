package site

import (
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// GitHub reads repositories, issues and blob pages from github.com.
type GitHub struct{}

// Name implements Provider.
func (GitHub) Name() string { return "github" }

// Match implements Provider.
func (GitHub) Match(u *url.URL) bool {
	return inDomain(u, "github.com")
}

// Extract implements Provider. A page whose known elements are all missing
// returns an error, so the registry falls back to the generic path.
func (GitHub) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	switch {
	case strings.Contains(u.Path, "/issues/"), strings.Contains(u.Path, "/pull/"):
		return githubIssue(doc, u)
	case strings.Contains(u.Path, "/blob/"):
		return githubBlob(doc)
	default:
		return githubReadme(doc, u)
	}
}

// githubDocument fills the GitHub fields common to every page kind.
func githubDocument(title, markdown string) content.Document {
	return content.Document{
		Title:    strings.TrimSpace(title),
		SiteName: "GitHub",
		Provider: "github",
		Markdown: strings.TrimSpace(markdown),
	}
}

// githubReadme converts the rendered README of a repository page.
func githubReadme(doc *goquery.Document, u *url.URL) (content.Document, error) {
	readme := first(doc, "article.markdown-body")
	if readme == nil {
		return content.Document{}, errs.New(errs.Unreadable, "no readme body")
	}
	md, err := convert(readme, u)
	if err != nil {
		return content.Document{}, err
	}
	return githubDocument(pageTitle(doc), md), nil
}

// githubIssue converts the issue title and its opening comment.
func githubIssue(doc *goquery.Document, u *url.URL) (content.Document, error) {
	title := text(doc, "h1 bdi", ".js-issue-title", "h1")
	if title == "" {
		return content.Document{}, errs.New(errs.Unreadable, "no issue title")
	}
	body := first(doc, `[data-testid="issue-body"]`, ".comment-body", ".markdown-body")
	if body == nil {
		return content.Document{}, errs.New(errs.Unreadable, "no issue body")
	}
	md, err := convert(body, u)
	if err != nil {
		return content.Document{}, err
	}
	return githubDocument(title, md), nil
}

// githubBlob turns the highlighted source lines into one fenced block.
func githubBlob(doc *goquery.Document) (content.Document, error) {
	lines := doc.Find("table.highlight td.blob-code")
	if lines.Length() == 0 {
		return content.Document{}, errs.New(errs.Unreadable, "no highlighted source")
	}
	var source strings.Builder
	lines.Each(func(_ int, s *goquery.Selection) {
		source.WriteString(strings.TrimSuffix(s.Text(), "\n"))
		source.WriteString("\n")
	})
	md := "```\n" + strings.TrimRight(source.String(), "\n") + "\n```"
	return githubDocument(pageTitle(doc), md), nil
}
