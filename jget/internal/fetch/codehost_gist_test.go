package fetch

import (
	"context"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/mdselect"
	"net/url"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

const gistURL = "https://gist.github.com/octocat/abc123"

func TestGistRead(t *testing.T) {
	const payload = `{"history":[{"version":"` + sha + `"}],"files":{"other.txt":{"content":"canary"},"Hello.go":{"size":2,"content":"ok","raw_url":"https://invalid.example/canary"}}}`
	for _, tc := range []struct {
		url, ref, path, want string
		calls                int
	}{
		{gistURL, "", "", "", 2},
		{gistURL + "?secret=canary#file-hello-go-L2-L3", "", "", "Hello.go", 2},
		{gistURL + "/" + sha + "#file-hello-go", "", "", "Hello.go", 1},
		{"https://gist.github.com/abc123/" + sha, "", "", "", 1},
		{gistURL + "/raw/Hello.go", "", "", "Hello.go", 2},
		{"https://gist.githubusercontent.com/octocat/abc123/raw/" + sha + "/Hello%2Ego", "", "", "Hello.go", 1},
		{gistURL + "#file-other-txt", sha, "Hello.go", "Hello.go", 1},
	} {
		t.Run(tc.url, func(t *testing.T) {
			entry, link, ok := Parse(mustURL(t, tc.url), []Entry{{Kind: KindGitHub, Base: "https://github.com"}})
			if !ok || link.GistID != "abc123" || !Applies(mustURL(t, tc.url), entry) {
				t.Fatalf("unexpected link: %+v", link)
			}
			link, err := Structured(entry, link, tc.ref, tc.path)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			get := func(_ context.Context, u *url.URL, accept string) (*client.Response, error) {
				calls++
				want := "https://api.github.com/gists/abc123"
				if calls == tc.calls {
					want += "/" + sha
				}
				if u.String() != want || accept != githubAccept {
					t.Fatalf("unexpected request: %s %s", u, accept)
				}
				return answer(payload, 200), nil
			}
			r := githubReadOf(familyOf(entry), link, get)
			rev, err := r.resolve(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			doc, resp, err := r.read(t.Context(), rev, 0)
			if err != nil {
				t.Fatal(err)
			}
			var sel mdselect.Selector
			if err := sel.Lines("1"); err != nil {
				t.Fatal(err)
			}
			report, err := (&Fetcher{}).scanBody(doc, sourceOf(doc, resp), Options{Select: true})
			if err != nil {
				t.Fatal(err)
			}
			if line, _, err := sel.Apply(report.Markdown); err != nil || line == "" || !strings.HasPrefix(doc.Markdown, line) {
				t.Fatal(line, err)
			}
			if calls != tc.calls || doc.Provider != "github" || doc.Meta["repo"] != "gist/abc123" || doc.Meta["commit"] != sha || doc.Meta["path"] != tc.want {
				t.Fatalf("calls=%d doc=%+v", calls, doc)
			}
			if strings.Contains(doc.Markdown+string(resp.Body)+string(doc.SourceMarkup), "canary") {
				t.Fatal("leaked sibling content or raw URL")
			}
			if tc.want == "" {
				if doc.Meta["kind"] != "tree" || !strings.Contains(doc.Markdown, "Hello.go") || !strings.Contains(doc.Markdown, "other.txt") || string(resp.Body) != doc.Markdown {
					t.Fatalf("bad listing: %+v", doc)
				}
			} else if doc.Meta["kind"] != "blob" || string(resp.Body) != "ok" || doc.Markdown != "```go\nok\n```" {
				t.Fatalf("bad file: %+v", doc)
			}
		})
	}
}

func TestGistRejectsUnsafeLinks(t *testing.T) {
	for _, raw := range []string{"http://gist.github.com/user/123", "https://user@gist.github.com/user/123", "https://gist.github.com.example/user/123", gistURL + "/revisions", gistURL + "/raw/a%2Fb", gistURL + "/raw/branch/file"} {
		if _, ok := ParseGitHubRepo(mustURL(t, raw), githubFamily(defaultGitHubHost)); ok {
			t.Errorf("claimed %s", raw)
		}
	}
	if _, ok := ParseGitHubRepo(mustURL(t, gistURL), githubFamily("enterprise.example")); ok {
		t.Fatal("enterprise claimed public gist")
	}
}

func TestGistRejectsIncompleteFiles(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		code       errs.Code
	}{
		{"transport", `{"files":{"a.go":{"content":"ok"}}}`, errs.Unreadable},
		{"list", `{"truncated":true,"files":{"a.go":{"content":"ok"}}}`, errs.Unreadable},
		{"file", `{"files":{"a.go":{"truncated":true,"content":"ok","raw_url":"https://invalid.example/canary"}}}`, errs.Unreadable},
		{"size", `{"files":{"a.go":{"size":3,"content":"ok"}}}`, errs.Unreadable},
		{"limit", `{"files":{"a.go":{"content":"canary"}}}`, errs.Unreadable},
		{"binary", `{"files":{"a.go":{"content":"\u0000"}}}`, errs.Unreadable},
		{"missing content", `{"files":{"a.go":{}}}`, errs.Unreadable},
		{"absent", `{"files":{"other":{}}}`, errs.NotFound},
		{"ambiguous", `{"files":{"a.go":{},"a-go":{}}}`, errs.Usage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			get := func(_ context.Context, u *url.URL, _ string) (*client.Response, error) {
				if u.Host != "github.test" {
					t.Fatalf("followed raw URL: %v", u)
				}
				resp := answer(tc.body, 200)
				resp.Truncated = tc.name == "transport"
				return resp, nil
			}
			r := testRead(t, gistURL+"/"+sha+"#file-a-go", get)
			_, resp, err := r.read(t.Context(), Revision{Commit: sha}, 2)
			if err == nil || errs.CodeOf(err) != tc.code || strings.Contains(err.Error(), "canary") || resp != nil {
				t.Fatalf("unexpected error or response: %v %+v", err, resp)
			}
		})
	}
}
