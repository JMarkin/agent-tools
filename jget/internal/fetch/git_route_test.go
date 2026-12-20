package fetch

import (
	"context"
	"testing"
)

func TestGitRouting(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/acme/widgets":          "git",
		"https://github.com/acme/widgets/issues/1": "local",
		"https://github.com/acme/widgets/pull/42":  "local",
		"https://example.org/doc":                  "web",
	} {
		if got := Route(mustURL(t, raw), nil); got != want {
			t.Errorf("%s: %s", raw, got)
		}
		if want != "git" {
			if _, err := (&Fetcher{}).Fetch(context.Background(), Options{URL: raw, GitOnly: true}); err == nil {
				t.Errorf("accepted %s", raw)
			}
		}
	}
	entries := []Entry{{Kind: KindGitLab, Base: "https://git.example.com"}}
	if Route(mustURL(t, "https://git.example.com/group/repo/-/issues/1"), entries) != "local" {
		t.Fatal("private host eligible for fallback")
	}
}

func TestPublicHosts(t *testing.T) {
	private := Entry{Kind: KindGitLab, Base: "https://git.example.com", Token: "private"}
	f := &Fetcher{}
	for raw, kind := range map[string]Kind{
		"https://github.com/acme/widgets":                        KindGitHub,
		"https://gist.github.com/user/abc123":                    KindGitHub,
		"https://gitlab.com/group/sub/repo/-/blob/main/file":     KindGitLab,
		"https://codeberg.org/acme/widgets/src/branch/main/file": KindForgejo,
	} {
		target := mustURL(t, raw)
		for _, entries := range [][]Entry{nil, {private}} {
			_, entry, _, ok := f.claim(target, Options{CodeHosts: entries})
			if !ok || entry.Kind != kind || entry.Token != "" || Route(target, entries) != "git" {
				t.Errorf("anonymous route failed for %s", raw)
			}
		}
	}
	explicit := Entry{Kind: KindForgejo, Base: "https://codeberg.org", Token: "configured"}
	_, entry, _, ok := f.claim(mustURL(t, "https://codeberg.org/acme/widgets"), Options{CodeHosts: []Entry{private, explicit}})
	if !ok || entry != explicit {
		t.Fatal("explicit entry lost priority")
	}
	if Route(mustURL(t, "https://git.example.com/group/repo"), nil) != "web" {
		t.Fatal("unexpected self-hosted default")
	}
}

func TestGitQueryPrivacy(t *testing.T) {
	entries := []Entry{{Kind: KindGitLab, Base: "https://git.example.com"}}
	for _, host := range []string{"api.github.com", "codeload.github.com"} {
		if Route(mustURL(t, "https://"+host+"/org/repo"), entries) != "local" {
			t.Errorf("fallback allowed for %s", host)
		}
	}
	const raw = "https://github.com/acme/widgets"
	o := Options{URL: raw + "?token=canary#readme"}
	if err := (&Fetcher{}).prepareGit(&o); err != nil || o.URL != raw+"#readme" {
		t.Fatalf("url=%s, err=%v", o.URL, err)
	}
}

func TestStructuredCacheIsolation(t *testing.T) {
	seen := map[string]bool{}
	for _, pair := range [][2]string{{"", ""}, {"main", "a"}, {"main", "b"}, {"other", "a"}} {
		o := Options{URL: "https://github.com/acme/widgets", GitOnly: true, GitRef: pair[0], GitPath: pair[1]}
		if err := (&Fetcher{}).prepareGit(&o); err != nil {
			t.Fatal(err)
		}
		if seen[o.cacheIdentity()] {
			t.Fatal("cache collision", pair)
		}
		seen[o.cacheIdentity()] = true
	}
}
