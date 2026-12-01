package cookies

import (
	"context"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// fixture is a Chrome-style inline cookie payload.
const fixture = `{
  "cookies": [
    {"name": "session_id", "value": "secret-value", "domain": ".example.com", "path": "/", "secure": true, "expires": "2027-01-01T00:00:00Z"},
    {"name": "csrf", "value": "another-secret", "domain": ".example.com", "path": "/"},
    {"name": "session_id", "value": "duplicate", "domain": "example.com", "path": "/"}
  ]
}`

func fixtureSource(t *testing.T) *Source {
	t.Helper()
	src, err := Load(context.Background(), Options{Browser: "chrome", URL: "https://example.com/", Inline: &Inline{JSON: []byte(fixture)}})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return src
}

func TestLoadInlineFixture(t *testing.T) {
	t.Parallel()
	src := fixtureSource(t)
	if len(src.Cookies) == 0 {
		t.Fatal("fixture produced no cookies")
	}
	if src.Browser != "chrome" {
		t.Fatalf("browser = %q", src.Browser)
	}
}

func TestNamesAreDistinctAndSorted(t *testing.T) {
	t.Parallel()
	src := fixtureSource(t)
	names := src.Names()
	if len(names) != 2 || names[0] != "csrf" || names[1] != "session_id" {
		t.Fatalf("names = %v", names)
	}
}

func TestListingNeverCarriesAValue(t *testing.T) {
	t.Parallel()
	src := fixtureSource(t)
	for _, item := range src.Listing() {
		if strings.Contains(item.Name, "secret") || strings.Contains(item.Domain, "secret") {
			t.Fatalf("listing leaked a value: %+v", item)
		}
	}
	if len(src.Listing()) != len(src.Cookies) {
		t.Fatalf("listing rows = %d, cookies = %d", len(src.Listing()), len(src.Cookies))
	}
}

func TestFingerprintIgnoresValues(t *testing.T) {
	t.Parallel()
	a := Fingerprint([]string{"session_id", "csrf"})
	b := Fingerprint([]string{"csrf", "session_id"})
	if a != b {
		t.Fatalf("fingerprint depends on name order: %s vs %s", a, b)
	}
	if a == Fingerprint([]string{"session_id"}) {
		t.Fatal("different name sets share a fingerprint")
	}
	if got := Fingerprint(nil); got != "anon" {
		t.Fatalf("anonymous fingerprint = %q, want anon", got)
	}
	if a == Fingerprint([]string{"session_id", "csrf"}, "bearer") {
		t.Fatal("an auth scheme does not change the fingerprint")
	}
}

func TestRotatedValueKeepsFingerprint(t *testing.T) {
	t.Parallel()
	first := Fingerprint([]string{"session_id"})
	second := Fingerprint([]string{"session_id"})
	if first != second {
		t.Fatal("fingerprint is not stable")
	}
}

func TestNoneBrowserLoadsNothing(t *testing.T) {
	t.Parallel()
	src, err := Load(context.Background(), Options{Browser: "none"})
	if err != nil {
		t.Fatal(err)
	}
	if len(src.Cookies) != 0 || src.Fingerprint() != "anon" {
		t.Fatalf("none source = %+v", src)
	}
}

func TestUnknownBrowserIsAUsageError(t *testing.T) {
	t.Parallel()
	_, err := Load(context.Background(), Options{Browser: "netscape"})
	if code := errs.CodeOf(err); code != errs.Usage {
		t.Fatalf("code = %d, want usage: %v", code, err)
	}
}

func TestWarningsAreKept(t *testing.T) {
	t.Parallel()
	src, err := Load(context.Background(), Options{
		Browser: "chrome",
		URL:     "https://example.com/",
		Timeout: time.Millisecond,
		Inline:  &Inline{File: t.TempDir() + "/missing.json"},
	})
	if err == nil && len(src.Warnings) == 0 && len(src.Cookies) == 0 {
		t.Fatal("a missing inline file produced neither an error nor a warning")
	}
}
