package md

import (
	"net/url"
	"strings"
	"testing"
)

func TestConvertStorageLinks(t *testing.T) {
	t.Parallel()
	body := []byte(`<p><a href="/wiki/spaces/K/pages/1">page</a></p>`)
	base, err := url.Parse("https://wiki.example.com/wiki")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		base *url.URL
		want string
	}{
		{name: "no base leaves links alone", base: nil, want: "[page](/wiki/spaces/K/pages/1)"},
		{name: "base makes links absolute", base: base, want: "[page](https://wiki.example.com/wiki/spaces/K/pages/1)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := ConvertStorage(body, Options{BaseURL: tc.base})
			if err != nil {
				t.Fatal(err)
			}
			if res.Markdown != tc.want {
				t.Fatalf("markdown = %q, want %q", res.Markdown, tc.want)
			}
		})
	}
}

func TestConvertStorageCDATA(t *testing.T) {
	t.Parallel()
	// The HTML parser turns CDATA into a comment, so its text has to be escaped first.
	body := []byte(`<p>Read <ac:link><ri:page ri:content-title="Notes"/><ac:plain-text-link-body><![CDATA[the notes]]></ac:plain-text-link-body></ac:link>.</p>`)
	res, err := ConvertStorage(body, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Markdown, "the notes") {
		t.Fatalf("CDATA text lost: %q", res.Markdown)
	}
	if len(res.Dropped) == 0 {
		t.Fatal("no dropped elements reported")
	}
}

func TestConvertStorageEmpty(t *testing.T) {
	t.Parallel()
	res, err := ConvertStorage(nil, Options{})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if res.Markdown != "" || len(res.Dropped) != 0 {
		t.Fatalf("got %+v, want zero result", res)
	}
}
