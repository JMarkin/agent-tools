package fetch

import (
	"net/url"
	"testing"
)

// TestHostFor covers the registry: only a kind this build implements is a
// repository host, and Parse claims a link only for a declared entry.
func TestHostFor(t *testing.T) {
	t.Parallel()

	f := &Fetcher{}
	if _, ok := f.HostFor(KindGitHub); !ok {
		t.Fatal("github kind is not registered")
	}
	if _, ok := f.HostFor(KindGitLab); ok {
		t.Fatal("gitlab kind is registered but not implemented")
	}

	h, _ := f.HostFor(KindGitHub)
	if got := h.Kind(); got != KindGitHub {
		t.Fatalf("kind = %q, want github", got)
	}
	if header, value := h.Scheme(""); header != "" || value != "" {
		t.Fatalf("anonymous scheme = %q %q, want both empty", header, value)
	}
	if header, value := h.Scheme("t0ken"); header != "Authorization" || value != "Bearer t0ken" {
		t.Fatalf("scheme = %q %q, want Authorization Bearer", header, value)
	}
}

// TestParse covers dispatch: the entry that claims the URL comes back with it,
// and an undeclared host is not a link.
func TestParse(t *testing.T) {
	t.Parallel()

	entry := Entry{Kind: KindGitHub, Base: "https://github.com"}
	link, _ := url.Parse("https://github.com/jmarkin/agent-tools/blob/main/jget/go.mod")

	got, l, ok := Parse(link, []Entry{entry})
	if !ok {
		t.Fatal("github link not recognized")
	}
	if got.Kind != KindGitHub || l.Project != "jmarkin/agent-tools" || l.Shape != ShapeFile {
		t.Fatalf("entry %v link %v, want the github file link", got, l)
	}
	if string(l.Shape) != "file" {
		t.Fatalf("shape = %q, want the file shape spelled file", l.Shape)
	}
	if _, _, ok := Parse(link, []Entry{{Kind: KindGitLab, Base: "https://gitlab.example.com"}}); ok {
		t.Fatal("gitlab entry claimed a github link")
	}
	if _, _, ok := Parse(link, nil); ok {
		t.Fatal("no entry claimed anything, so the link is not repository content")
	}
	if !Applies(link, entry) {
		t.Fatal("github entry does not apply to its own link")
	}
	if Applies(link, Entry{Kind: KindGitHub, Base: "https://ghe.example.com"}) {
		t.Fatal("a second github deployment applied to github.com")
	}
}
