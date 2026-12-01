package site

import (
	"strings"
	"testing"
)

// confluenceBody converts one body fragment against the fixture instance.
func confluenceBody(t *testing.T, markup string) string {
	t.Helper()
	markdown, err := confluenceMarkdown(markup, mustURL(t, confluenceInstance))
	if err != nil {
		t.Fatalf("markdown: %v", err)
	}
	return markdown
}

func TestConfluenceCodeMacros(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		markup string
		want   []string
	}{
		{
			name: "syntax highlighter brush",
			markup: `<div class="code panel"><div class="codeContent"><pre class="syntaxhighlighter-pre" ` +
				`data-syntaxhighlighter-params="brush: java; gutter: false">class A {}</pre></div></div>`,
			want: []string{"```java\nclass A {}\n```"},
		},
		{
			name:   "language class",
			markup: `<div class="code-panel"><pre class="language-go">func main() {}</pre></div>`,
			want:   []string{"```go\nfunc main() {}\n```"},
		},
		{
			name:   "no declared language",
			markup: `<div class="code"><div class="codeContent"><pre>make release</pre></div></div>`,
			want:   []string{"```\nmake release\n```"},
		},
		{
			name:   "highlighted pre outside a panel",
			markup: `<pre class="syntaxhighlighter-pre" data-syntaxhighlighter-params="brush: sql;">select 1;</pre>`,
			want:   []string{"```sql\nselect 1;\n```"},
		},
		{
			name:   "markup in the source stays text",
			markup: `<div class="code"><pre>if (a &lt; b) { x &amp;&amp; y; }</pre></div>`,
			want:   []string{"if (a < b) { x && y; }"},
		},
	}
	for _, tc := range cases {
		markdown := confluenceBody(t, tc.markup)
		for _, want := range tc.want {
			if !strings.Contains(markdown, want) {
				t.Fatalf("%s: markdown lacks %q:\n%s", tc.name, want, markdown)
			}
		}
		if strings.Contains(markdown, "syntaxhighlighter") || strings.Contains(markdown, "brush:") {
			t.Fatalf("%s: macro parameters leaked:\n%s", tc.name, markdown)
		}
	}
}

func TestConfluenceInformationMacros(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		markup string
		want   []string
	}{
		{
			name: "note with the default label",
			markup: `<div class="confluence-information-macro confluence-information-macro-note">` +
				`<span class="aui-icon"></span><div class="confluence-information-macro-body"><p>Freeze.</p></div></div>`,
			want: []string{"> **Note**", "> Freeze."},
		},
		{
			name: "warning with its own title",
			markup: `<div class="confluence-information-macro confluence-information-macro-warning">` +
				`<p class="confluence-information-macro-title">Never skip</p>` +
				`<div class="confluence-information-macro-body"><p>Check twice.</p></div></div>`,
			want: []string{"> **Never skip**", "> Check twice."},
		},
		{
			name: "info and tip",
			markup: `<div class="confluence-information-macro confluence-information-macro-info">` +
				`<div class="confluence-information-macro-body"><p>Heads up.</p></div></div>` +
				`<div class="confluence-information-macro confluence-information-macro-tip">` +
				`<div class="confluence-information-macro-body"><p>Faster way.</p></div></div>`,
			want: []string{"> **Info**", "> Heads up.", "> **Tip**", "> Faster way."},
		},
		{
			name: "panel with a header",
			markup: `<div class="panel"><div class="panelHeader"><b>Owner</b></div>` +
				`<div class="panelContent"><p>The platform team.</p></div></div>`,
			want: []string{"> **Owner**", "> The platform team."},
		},
	}
	for _, tc := range cases {
		markdown := confluenceBody(t, tc.markup)
		for _, want := range tc.want {
			if !strings.Contains(markdown, want) {
				t.Fatalf("%s: markdown lacks %q:\n%s", tc.name, want, markdown)
			}
		}
		if strings.Contains(markdown, "confluence-information-macro") || strings.Contains(markdown, "panelContent") {
			t.Fatalf("%s: macro markup leaked:\n%s", tc.name, markdown)
		}
	}
}

func TestConfluenceExpandMacro(t *testing.T) {
	t.Parallel()
	markup := `<div class="expand-container"><div class="expand-control">` +
		`<span class="expand-control-text">Rollback in detail</span></div>` +
		`<div class="expand-content"><p>Revert the tag.</p></div></div>`
	markdown := confluenceBody(t, markup)
	if want := "### Rollback in detail"; !strings.Contains(markdown, want) {
		t.Fatalf("markdown lacks %q:\n%s", want, markdown)
	}
	if !strings.Contains(markdown, "Revert the tag.") {
		t.Fatalf("the hidden content is missing:\n%s", markdown)
	}
	if strings.Contains(markdown, "expand-control") {
		t.Fatalf("macro markup leaked:\n%s", markdown)
	}
	untitled := confluenceBody(t, `<div class="expand-container"><div class="expand-content"><p>Body.</p></div></div>`)
	if !strings.HasPrefix(untitled, "### Details") {
		t.Fatalf("an untitled expand lacks its fallback heading:\n%s", untitled)
	}
}

func TestConfluenceTableOfContentsIsStripped(t *testing.T) {
	t.Parallel()
	cases := []string{
		`<div class="toc-macro"><ul class="toc"><li><a href="#one">One</a></li></ul></div>`,
		`<ul class="toc"><li><a href="#one">One</a></li></ul>`,
		`<div class="table-of-contents"><ul><li><a href="#one">One</a></li></ul></div>`,
	}
	for _, markup := range cases {
		markdown := confluenceBody(t, `<h2>Overview</h2>`+markup+`<p>Body.</p>`)
		if strings.Contains(markdown, "One") {
			t.Fatalf("the table of contents reached the output:\n%s", markdown)
		}
		if !strings.Contains(markdown, "## Overview") || !strings.Contains(markdown, "Body.") {
			t.Fatalf("the body got lost:\n%s", markdown)
		}
	}
}

func TestConfluenceUnknownMacrosAreUnwrapped(t *testing.T) {
	t.Parallel()
	markup := `<p>From the <span class="unrendered-macro" data-macro-name="roadmap" ` +
		`data-macro-parameters="board=1&amp;lane=2">Roadmap</span> and the ` +
		`<span data-macro-name="drawio" data-macro-id="c0ffee">Diagram</span>.</p>` +
		`<div class="placeholder" data-macro-name="gallery">Gallery</div>`
	markdown := confluenceBody(t, markup)
	for _, want := range []string{"Roadmap", "Diagram", "Gallery"} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("the visible label %q is missing:\n%s", want, markdown)
		}
	}
	for _, unwanted := range []string{"data-macro", "board=1", "c0ffee", "roadmap", "unrendered-macro"} {
		if strings.Contains(markdown, unwanted) {
			t.Fatalf("macro attribute %q leaked:\n%s", unwanted, markdown)
		}
	}
}

func TestConfluenceCreateLinkKeepsItsText(t *testing.T) {
	t.Parallel()
	markup := `<p><a class="createlink" href="/pages/createpage.action?spaceKey=DOC">Create a page</a> when missing.</p>`
	markdown := confluenceBody(t, markup)
	if !strings.Contains(markdown, "Create a page when missing.") {
		t.Fatalf("markdown = %q", markdown)
	}
	if strings.Contains(markdown, "createpage") || strings.Contains(markdown, "](") {
		t.Fatalf("the create target survived as a link:\n%s", markdown)
	}
}

func TestConfluenceChildrenFirstLevelOnly(t *testing.T) {
	t.Parallel()
	markup := `<div class="children-macro"><p class="children-macro-title">Child pages</p><ul>` +
		`<li><a href="/display/DOC/Checklist">Checklist</a>` +
		`<ul><li><a href="/display/DOC/Checklist+archive">Checklist archive</a></li></ul></li>` +
		`<li><a href="/display/DOC/Runbook">Runbook</a></li></ul></div>`
	markdown := confluenceBody(t, markup)
	if !strings.Contains(markdown, "- [Checklist]("+confluenceInstance+"/display/DOC/Checklist)") {
		t.Fatalf("absolute link missing:\n%s", markdown)
	}
	if !strings.Contains(markdown, "- [Runbook]("+confluenceInstance+"/display/DOC/Runbook)") {
		t.Fatalf("absolute link missing:\n%s", markdown)
	}
	if strings.Contains(markdown, "Checklist archive") {
		t.Fatalf("the second level reached the output:\n%s", markdown)
	}
	if strings.Contains(markdown, "Child pages") {
		t.Fatalf("the macro title reached the output:\n%s", markdown)
	}
}

func TestConfluenceLinksImagesAndTables(t *testing.T) {
	t.Parallel()
	markup := `<p><a href="/display/DOC/Rollback">Rollback</a> ` +
		`<a href="/download/attachments/123456/checklist.pdf">checklist</a> ` +
		`<a href="https://status.example.com/">status</a></p>` +
		`<p><img src="/download/attachments/123456/release.png" alt="Release pipeline"></p>` +
		`<table><tr><th>Step</th><th>Owner</th></tr>` +
		`<tr><td rowspan="2">Release</td><td>Jane</td></tr><tr><td>Ivan</td></tr></table>`
	markdown := confluenceBody(t, markup)
	for _, want := range []string{
		"[Rollback](" + confluenceInstance + "/display/DOC/Rollback)",
		"[checklist](" + confluenceInstance + "/download/attachments/123456/checklist.pdf)",
		"[status](https://status.example.com/)",
		"![Release pipeline](" + confluenceInstance + "/download/attachments/123456/release.png)",
		"| Step",
		"| Jane",
		"| Ivan",
	} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("markdown lacks %q:\n%s", want, markdown)
		}
	}
	if strings.Contains(markdown, "rowspan") {
		t.Fatalf("the merged cell attribute leaked:\n%s", markdown)
	}
}
