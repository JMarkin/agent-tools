package fetch

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

func TestStructuredRepository(t *testing.T) {
	for _, kind := range Kinds {
		t.Run(string(kind), func(t *testing.T) {
			entry := Entry{Kind: kind, Base: "https://git.example.com"}
			project := "acme/widgets"
			if kind == KindGitLab {
				project = "team/sub/widgets"
			}
			_, root, ok := Parse(mustURL(t, entry.Base+"/"+project), []Entry{entry})
			if !ok {
				t.Fatal("root did not parse")
			}
			h, _ := (&Fetcher{}).HostFor(kind)
			for _, tc := range []struct{ ref, path, want string }{
				{"feature/x", "src/a b.go", "blob"},
				{"", "src", "tree"},
				{"feature/x", "", "root"},
			} {
				link, err := Structured(entry, root, tc.ref, tc.path)
				if err != nil || link.Project != project {
					t.Fatalf("link = %+v, err = %v", link, err)
				}
				ref := tc.ref
				if ref == "" {
					ref = "stable/v2"
				}
				get := structuredGet(t, ref, tc.path)
				rev, err := h.Resolve(t.Context(), entry, link, get)
				if err != nil || rev.Ref != ref || rev.Default != (tc.ref == "") || rev.Commit != "abc" {
					t.Fatalf("revision = %+v, err = %v", rev, err)
				}
				doc, _, err := h.Read(t.Context(), entry, link, rev, get, 0)
				if err != nil || doc.Meta["kind"] != tc.want || doc.Meta["path"] != tc.path {
					t.Fatalf("%+v: meta = %+v, err = %v", tc, doc.Meta, err)
				}
				if tc.want == "blob" && string(doc.SourceMarkup) != "package src" {
					t.Fatal("wrong file body")
				}
			}
		})
	}
}

func structuredGet(t *testing.T, ref, path string) Get {
	t.Helper()
	return func(_ context.Context, u *url.URL, _ string) (*client.Response, error) {
		route := u.EscapedPath()
		var body string
		switch {
		case strings.HasSuffix(route, "/widgets"), strings.HasSuffix(route, "/team%2Fsub%2Fwidgets"):
			body = `{"default_branch":"stable/v2"}`
		case strings.HasSuffix(route, "/commits/"+url.PathEscape(ref)), strings.HasSuffix(route, "/branches/"+url.PathEscape(ref)):
			body = `{"id":"abc","sha":"abc","commit":{"id":"abc"}}`
		case u.Query().Get("ref") != "abc" && !strings.Contains(route, "/raw/abc/"):
			t.Fatalf("not pinned to commit: %s", u)
		case path == "" && strings.Contains(route, "/README.md"):
			body = "widgets"
		case strings.HasSuffix(route, "/files/src/raw"):
			return nil, notFoundf("not a file")
		case strings.HasSuffix(route, "/tree") && u.Query().Get("path") == path:
			body = `[{"name":"src","type":"blob"}]`
		case strings.HasSuffix(strings.TrimSuffix(route, "/"), "/contents"+strings.TrimSuffix("/"+escapePath(path), "/")):
			body = `[{"name":"a b.go","type":"file"}]`
			if path == "src/a b.go" {
				body = `{"type":"file"}`
			}
		case strings.HasSuffix(route, "/files/src%2Fa%20b.go/raw"), strings.HasSuffix(route, "/raw/src/a%20b.go"), strings.HasSuffix(route, "/raw/abc/src/a%20b.go"):
			body = "package src"
		default:
			t.Fatalf("unexpected request: %s", u)
		}
		return &client.Response{Status: 200, Body: []byte(body)}, nil
	}
}

func TestStructuredInputs(t *testing.T) {
	entry := Entry{Kind: KindGitHub, Base: "https://github.com"}
	root := Link{Kind: KindGitHub, Shape: ShapeRoot, Project: "team/widgets"}
	for _, tc := range []struct{ ref, path string }{{"../ref", ""}, {"", "/etc"}, {"", "a/../b"}, {"", "a\x00b"}} {
		if _, err := Structured(entry, root, tc.ref, tc.path); errs.CodeOf(err) != errs.Usage {
			t.Errorf("accepted %+v", tc)
		}
	}
	root.Shape = ShapeFile
	if _, err := Structured(entry, root, "ref", "path"); errs.CodeOf(err) != errs.Usage {
		t.Fatal("accepted file URL")
	}
	gist, err := Structured(entry, Link{Kind: KindGitHub, GistID: "abc"}, "rev", "file.txt")
	if err != nil || gist.RequestedRef != "rev" || gist.RequestedPath != "file.txt" {
		t.Fatalf("gist = %+v, err = %v", gist, err)
	}
}

func TestStructuredMissingRefNeverUsesPrefix(t *testing.T) {
	for _, kind := range Kinds {
		entry := Entry{Kind: kind, Base: "https://git.example.com"}
		root := Link{Kind: kind, Shape: ShapeRoot, Project: "acme/widgets"}
		link, err := Structured(entry, root, "feature/missing", "src")
		if err != nil {
			t.Fatal(err)
		}
		get := func(_ context.Context, u *url.URL, _ string) (*client.Response, error) {
			if !strings.HasSuffix(u.EscapedPath(), "/feature%2Fmissing") {
				t.Fatalf("%s tried a different ref: %s", kind, u)
			}
			return nil, notFoundf("missing ref")
		}
		h, _ := (&Fetcher{}).HostFor(kind)
		if _, err := h.Resolve(t.Context(), entry, link, get); errs.CodeOf(err) != errs.NotFound {
			t.Fatalf("%s: expected missing ref, got %v", kind, err)
		}
	}
}
