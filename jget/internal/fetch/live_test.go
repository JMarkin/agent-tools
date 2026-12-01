//go:build live

// The live suite touches the internet. Only the owner runs it:
//
//	go test -tags=live ./internal/fetch -run TestLive -v
package fetch

import (
	"context"
	"os"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cookies"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fingerprint"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/guard"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/site"
)

// liveProviders is one URL per provider plus the generic path.
var liveProviders = map[string]string{
	"generic":       "https://example.com/",
	"x":             "https://x.com/golang/status/1645385872531783681",
	"reddit":        "https://www.reddit.com/r/golang/comments/1c0000/example/",
	"hackernews":    "https://news.ycombinator.com/item?id=1",
	"github":        "https://github.com/golang/go",
	"wikipedia":     "https://en.wikipedia.org/wiki/Go_(programming_language)",
	"stackoverflow": "https://stackoverflow.com/questions/38567447/what-is-the-difference-between-a-slice-and-an-array",
	"mastodon":      "https://mastodon.social/@Gargron/109392464869489030",
	"substack":      "https://www.platformer.news/",
	"linkedin":      "https://www.linkedin.com/posts/example",
	"instagram":     "https://www.instagram.com/p/example/",
}

// liveFetcher builds an impersonated fetcher with providers and no archive.
func liveFetcher(t *testing.T) *Fetcher {
	t.Helper()
	guardNet, err := client.NewGuard(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(client.Options{
		Timeout:     30 * time.Second,
		MaxBody:     8 << 20,
		Retries:     1,
		Impersonate: true,
		Profile:     &profiles[0],
		Guard:       guardNet,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Fetcher{
		Client: c,
		Sites: site.New(
			site.X{}, site.Reddit{}, site.HackerNews{}, site.GitHub{}, site.Wikipedia{},
			site.StackOverflow{}, site.Substack{}, site.LinkedIn{}, site.Instagram{}, site.Mastodon{},
		),
	}
}

func TestLiveProviders(t *testing.T) {
	f := liveFetcher(t)
	for name, target := range liveProviders {
		t.Run(name, func(t *testing.T) {
			res, err := f.Fetch(context.Background(), Options{URL: target, GuardAction: guard.ActionRedact})
			if err != nil {
				t.Fatalf("%s: %v (code %d)", name, err, errs.CodeOf(err))
			}
			if res.Envelope.ResolvedMode == output.ModeRaw {
				t.Fatalf("%s resolved to raw", name)
			}
			if res.Envelope.Classification != content.ClassContent {
				t.Logf("%s classified as %s", name, res.Envelope.Classification)
			}
			if res.Envelope.Tokens == 0 {
				t.Fatalf("%s produced no payload", name)
			}
		})
	}
}

func TestLiveCookieAuthenticatedFetch(t *testing.T) {
	target := os.Getenv("JGET_LIVE_AUTH_URL")
	if target == "" {
		t.Fatal("set JGET_LIVE_AUTH_URL and JGET_LIVE_AUTH_COOKIE to run this check")
	}
	raw := os.Getenv("JGET_LIVE_AUTH_COOKIE")
	inline := &cookies.Inline{JSON: []byte(`{"cookies":[{"name":"` + raw + `","value":"` + os.Getenv("JGET_LIVE_AUTH_VALUE") + `","domain":""}]}`)}
	source, err := cookies.Load(context.Background(), cookies.Options{Browser: "chrome", URL: target, Inline: inline})
	if err != nil {
		t.Fatal(err)
	}
	f := liveFetcher(t)
	res, err := f.Fetch(context.Background(), Options{
		URL: target, Cookies: source.RequestCookies(), CredFP: source.Fingerprint(), GuardAction: guard.ActionRedact,
	})
	if err != nil {
		t.Fatalf("authenticated fetch: %v", err)
	}
	if res.Envelope.Classification == content.ClassLoginWall {
		t.Fatalf("cookie was not accepted: %s", res.Envelope.Classification)
	}
}
