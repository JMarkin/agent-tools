package md

import (
	"slices"
	"strings"
	"testing"
)

func TestMarkdownToStorage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		md   string
		want string
	}{
		{
			name: "headings",
			md:   "# Top\n\n## Sub\n\n### Deep\n",
			want: "<h1>Top</h1>\n<h2>Sub</h2>\n<h3>Deep</h3>\n",
		},
		{
			name: "lists",
			md:   "- one\n- two\n\n1. first\n2. second\n",
			want: "<ul>\n<li>one</li>\n<li>two</li>\n</ul>\n<ol>\n<li>first</li>\n<li>second</li>\n</ol>\n",
		},
		{
			name: "table",
			md:   "| a | b |\n|---|---|\n| 1 | 2 |\n",
			want: "<table>\n<thead>\n<tr>\n<th>a</th>\n<th>b</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>1</td>\n<td>2</td>\n</tr>\n</tbody>\n</table>\n",
		},
		{
			name: "fenced code",
			md:   "```go\nfmt.Println(1)\n```\n",
			want: "<pre><code class=\"language-go\">fmt.Println(1)\n</code></pre>\n",
		},
		{
			name: "links",
			md:   "see [docs](https://example.com/a) and <https://example.com>\n",
			want: "<p>see <a href=\"https://example.com/a\">docs</a> and <a href=\"https://example.com\">https://example.com</a></p>\n",
		},
		{
			name: "emphasis and inline code",
			md:   "**bold** and *italic* and `code`\n",
			want: "<p><strong>bold</strong> and <em>italic</em> and <code>code</code></p>\n",
		},
		{
			name: "paragraph and blockquote",
			md:   "plain text\n\n> quoted\n",
			want: "<p>plain text</p>\n<blockquote>\n<p>quoted</p>\n</blockquote>\n",
		},
		{
			name: "hard break self-closes",
			md:   "line one  \nline two\n",
			want: "<p>line one<br />\nline two</p>\n",
		},
		{
			name: "raw html passes through",
			md:   "<div class=\"callout\"><p>hi</p></div>\n",
			want: "<div class=\"callout\"><p>hi</p></div>\n",
		},
		{
			name: "storage macro is escaped, not dropped",
			md:   `<ac:structured-macro ac:name="info"/>` + "\n",
			want: "<p>&lt;ac:structured-macro ac:name=&quot;info&quot;/&gt;</p>\n",
		},
		{
			name: "empty",
			md:   "",
			want: "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := MarkdownToStorage([]byte(tc.md))
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

// TestMarkdownToStorageWithDrops covers D5: the write direction reports what it can only escape.
func TestMarkdownToStorageWithDrops(t *testing.T) {
	t.Parallel()
	source := `<ac:structured-macro ac:name="info"/>` + "\n\n" +
		`<ri:page ri:content-title="X"/>` + "\n\n" + `<ac:structured-macro ac:name="note"/>` + "\n"
	storage, dropped, err := MarkdownToStorageWithDrops([]byte(source))
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if !strings.Contains(string(storage), "&lt;ac:structured-macro") {
		t.Fatalf("storage = %q, want the macro escaped into text", storage)
	}
	want := []string{"ac:structured-macro", "ri:page"}
	if !slices.Equal(dropped, want) {
		t.Fatalf("dropped = %v, want %v (deduplicated and sorted)", dropped, want)
	}
}
