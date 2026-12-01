package fingerprint

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGenerateProfiles(t *testing.T) {
	t.Parallel()
	for _, browser := range []string{BrowserChrome, BrowserFirefox, BrowserSafari, BrowserEdge} {
		profiles, err := Generate(browser, 4)
		if err != nil {
			t.Fatalf("%s: %v", browser, err)
		}
		for i, p := range profiles {
			checkProfile(t, browser, i, p)
		}
	}
}

// checkProfile asserts one generated profile is coherent.
func checkProfile(t *testing.T, browser string, index int, p Profile) {
	t.Helper()
	if p.Browser != browser || p.Version == 0 {
		t.Fatalf("%s[%d]: incomplete profile %+v", browser, index, p)
	}
	if !strings.Contains(p.UserAgent, versionToken(browser, p.Version)) {
		t.Fatalf("%s[%d]: user agent %q misses the version", browser, index, p.UserAgent)
	}
	if p.AcceptLanguage == "" || len(p.Order) != len(p.Headers) {
		t.Fatalf("%s[%d]: headers incomplete", browser, index)
	}
	for j, name := range p.Order {
		if p.Headers[j].Name != name {
			t.Fatalf("%s[%d]: order and headers diverge at %d", browser, index, j)
		}
	}
}

// versionToken is the marker each user agent must carry for a browser version.
func versionToken(browser string, version int) string {
	v := fmt.Sprint(version)
	switch browser {
	case BrowserFirefox:
		return "Firefox/" + v + ".0"
	case BrowserSafari:
		return "Version/" + v + ".0"
	case BrowserEdge:
		return "Edg/" + v + ".0.0.0"
	default:
		return "Chrome/" + v + ".0.0.0"
	}
}

func TestGenerateRejectsUnknownBrowser(t *testing.T) {
	t.Parallel()
	if _, err := Generate("netscape", 1); err == nil {
		t.Fatal("unknown browser accepted")
	}
	if _, err := Generate(BrowserChrome, 0); err == nil {
		t.Fatal("zero count accepted")
	}
}

func TestProfileHeaders(t *testing.T) {
	t.Parallel()
	chrome, _ := Generate(BrowserChrome, 1)
	h := map[string]string{}
	for _, hd := range chrome[0].Headers {
		h[hd.Name] = hd.Value
	}
	for _, want := range []string{"sec-ch-ua", "sec-ch-ua-mobile", "user-agent", "accept-language", "accept-encoding"} {
		if _, ok := h[want]; !ok {
			t.Fatalf("chrome profile misses %q", want)
		}
	}
	if !strings.Contains(h["sec-ch-ua"], "Google Chrome") {
		t.Fatalf("sec-ch-ua = %q", h["sec-ch-ua"])
	}

	firefox, _ := Generate(BrowserFirefox, 1)
	for _, hd := range firefox[0].Headers {
		if strings.HasPrefix(hd.Name, "sec-ch-ua") {
			t.Fatalf("firefox must not send %q", hd.Name)
		}
	}
	if firefox[0].SecCHUA != "" {
		t.Fatal("firefox client hints should be empty")
	}
}

func TestCachePinsProfileForFourteenDays(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	c := NewCache(dir)
	c.Now = func() time.Time { return now }

	first, err := c.Profile(BrowserChrome)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filepath.Glob(filepath.Join(dir, "fingerprint.json")); err != nil {
		t.Fatal(err)
	}

	c.Now = func() time.Time { return now.Add(13 * 24 * time.Hour) }
	again, err := c.Profile(BrowserChrome)
	if err != nil {
		t.Fatal(err)
	}
	if again.UserAgent != first.UserAgent || again.AcceptLanguage != first.AcceptLanguage {
		t.Fatalf("profile changed inside the TTL: %q vs %q", again.UserAgent, first.UserAgent)
	}

	c.Now = func() time.Time { return now.Add(TTL + time.Hour) }
	refreshed, err := c.Profile(BrowserChrome)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.GeneratedAt.Equal(first.GeneratedAt) {
		t.Fatal("stale profile was not regenerated")
	}

	edge, err := c.Profile(BrowserEdge)
	if err != nil {
		t.Fatal(err)
	}
	if edge.Browser != BrowserEdge {
		t.Fatalf("cache returned %q for an edge request", edge.Browser)
	}
}

func TestCacheDropsProfileWhoseVersionLeftTheTable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	c := NewCache(dir)
	c.Now = func() time.Time { return now }
	pinned, err := c.Profile(BrowserChrome)
	if err != nil {
		t.Fatal(err)
	}
	pinned.Version = 1 << 20 // a pin older than any table entry
	if err := c.write(pinned); err != nil {
		t.Fatal(err)
	}
	refreshed, err := c.Profile(BrowserChrome)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Version == pinned.Version {
		t.Fatalf("stale pin survived a table bump: version %d", refreshed.Version)
	}
}

func TestCacheWithUnwritableDirStillReturns(t *testing.T) {
	t.Parallel()
	c := NewCache(filepath.Join(t.TempDir(), "missing", "sub"))
	p, err := c.Profile(BrowserSafari)
	if err != nil {
		t.Fatalf("a missing state dir must not fail: %v", err)
	}
	if p.Browser != BrowserSafari {
		t.Fatalf("browser = %q", p.Browser)
	}
}
