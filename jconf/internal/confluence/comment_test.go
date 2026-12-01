package confluence

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// commentRef is one {id, type} reference a comment write carries.
type commentRef struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// sentComment is the decoded POST /content body of any comment write.
type sentComment struct {
	Type       string       `json:"type"`
	Container  commentRef   `json:"container"`
	Ancestors  []commentRef `json:"ancestors"`
	Body       sentBody     `json:"body"`
	Extensions struct {
		Location         string `json:"location"`
		InlineProperties struct {
			OriginalSelection string `json:"originalSelection"`
			MatchCount        int    `json:"matchCount"`
			MatchIndex        int    `json:"matchIndex"`
		} `json:"inlineProperties"`
	} `json:"extensions"`
}

// commentFixture renders one child-comment answer.
func commentFixture(id string, extensions map[string]any, ancestors ...map[string]any) map[string]any {
	history := map[string]any{
		"createdBy":   map[string]any{"displayName": "Alice"},
		"createdDate": "2026-01-02T03:04:05.000Z",
	}
	refs := make([]any, len(ancestors))
	for i, ancestor := range ancestors {
		refs[i] = ancestor
	}
	return map[string]any{
		"id":         id,
		"container":  map[string]any{"id": "123", "type": "page"},
		"ancestors":  refs,
		"history":    history,
		"version":    map[string]any{"number": 1, "by": map[string]any{"displayName": "Bob"}},
		"body":       map[string]any{"storage": map[string]any{"value": "<p>hi " + id + "</p>"}},
		"extensions": extensions,
		"_links": map[string]any{
			"base":  "https://wiki.example.com",
			"webui": "/spaces/DEV/pages/123?focusedCommentId=" + id,
		},
	}
}

func TestCommentsListParse(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{
			"results": []any{
				commentFixture("555", map[string]any{"location": "footer"},
					map[string]any{"id": "500", "type": "comment"}, map[string]any{"id": "123", "type": "page"}),
				commentFixture("600", map[string]any{
					"location":   "inline",
					"resolution": map[string]any{"status": "open"},
					"inlineProperties": map[string]any{
						"originalSelection": "quick",
						"matchCount":        2,
						"matchIndex":        1,
					},
				}, map[string]any{"id": "123", "type": "page"}),
			},
			"start": 0,
			"limit": 25,
			"size":  2,
		})
	})
	comments, err := client.Comments(context.Background(), "123", 0, false)
	pass(t, "Comments", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodGet, "/content/123/child/comment")
	sameQuery(t, call, url.Values{"expand": {"body.storage,history,version,extensions"}, "depth": {"all"}, "limit": {"25"}, "start": {"0"}})
	sameInt(t, "comments", len(comments), 2)

	reply := comments[0]
	same(t, "reply id", reply.ID, "555")
	same(t, "reply page", reply.PageID, "123")
	same(t, "reply author", reply.Author, "Alice")
	same(t, "reply created", reply.Created.Format(time.RFC3339), "2026-01-02T03:04:05Z")
	same(t, "reply body", reply.Body, "<p>hi 555</p>")
	same(t, "reply parent", reply.ParentID, "500")
	sameBool(t, "reply inline", reply.Inline, false)
	same(t, "reply url", reply.URL, "https://wiki.example.com/spaces/DEV/pages/123?focusedCommentId=555")

	inline := comments[1]
	sameBool(t, "inline", inline.Inline, true)
	same(t, "inline parent", inline.ParentID, "")
	same(t, "resolved", inline.Resolved, "open")
	same(t, "anchor", inline.Anchor, "quick")
	sameInt(t, "match count", inline.MatchCount, 2)
	sameInt(t, "match index", inline.MatchIndex, 1)
}

func TestCommentsEmptyList(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{"results": []any{}, "start": 0, "limit": 25, "size": 0})
	})
	comments, err := client.Comments(context.Background(), "123", 0, false)
	pass(t, "Comments", err)
	if comments == nil {
		t.Fatal("comments = nil, want an empty slice")
	}
	sameInt(t, "comments", len(comments), 0)
}

func TestAddComment(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, commentFixture("900", map[string]any{"location": "footer"}))
	})
	comment, err := client.Add(context.Background(), "123", "hi **there**")
	pass(t, "Add", err)
	same(t, "id", comment.ID, "900")

	call := apiOne(t, calls())
	sameCall(t, call, http.MethodPost, "/content")
	sent := decodeInto[sentComment](t, call.Body)
	same(t, "type", sent.Type, "comment")
	same(t, "container id", sent.Container.ID, "123")
	same(t, "container type", sent.Container.Type, "page")
	same(t, "representation", sent.Body.Storage.Representation, "storage")
	if !strings.Contains(sent.Body.Storage.Value, "<strong>there</strong>") {
		t.Fatalf("body = %q, want rendered Markdown", sent.Body.Storage.Value)
	}
	keys := topLevelKeys(t, call.Body)
	if keys["ancestors"] || keys["extensions"] {
		t.Fatalf("footer comment sends %v, want no ancestors and no extensions", keys)
	}
}

func TestReplyComment(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, commentFixture("901", map[string]any{"location": "inline"},
			map[string]any{"id": "600", "type": "comment"}, map[string]any{"id": "123", "type": "page"}))
	})
	_, err := client.Reply(context.Background(), "600", "agreed")
	pass(t, "Reply", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodPost, "/content")
	sent := decodeInto[sentComment](t, call.Body)
	same(t, "type", sent.Type, "comment")
	sameInt(t, "ancestors", len(sent.Ancestors), 1)
	same(t, "ancestor id", sent.Ancestors[0].ID, "600")
	same(t, "ancestor type", sent.Ancestors[0].Type, "comment")
	same(t, "representation", sent.Body.Storage.Representation, "storage")
	keys := topLevelKeys(t, call.Body)
	if keys["container"] || keys["extensions"] {
		t.Fatalf("reply sends %v, want no container and no location", keys)
	}
}

func TestAddInlineComment(t *testing.T) {
	posted := 0
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		if call.Method == http.MethodGet {
			apiJSON(t, w, pageFixture("123", 1, "<p>The quick brown fox. The quick dog.</p>"))
			return
		}
		posted++
		apiJSON(t, w, commentFixture("902", map[string]any{"location": "inline"}))
	})
	_, err := client.AddInline(context.Background(), "123", "which one?", "quick", 1)
	pass(t, "AddInline", err)
	sameInt(t, "posts", posted, 1)
	seen := calls()
	sameCount(t, seen, 2)
	sameCall(t, seen[0], http.MethodGet, "/content/123")
	sent := decodeInto[sentComment](t, seen[1].Body)
	same(t, "location", sent.Extensions.Location, "inline")
	same(t, "anchor", sent.Extensions.InlineProperties.OriginalSelection, "quick")
	sameInt(t, "match count", sent.Extensions.InlineProperties.MatchCount, 2)
	sameInt(t, "match index", sent.Extensions.InlineProperties.MatchIndex, 1)
	same(t, "container id", sent.Container.ID, "123")
	same(t, "representation", sent.Body.Storage.Representation, "storage")
}

func TestAddInlineRejectsBadAnchor(t *testing.T) {
	cases := []struct {
		name   string
		anchor string
		index  int
		want   string
	}{
		{"absent anchor", "zebra", 0, "not in the page text"},
		{"index past the matches", "quick", 2, "out of range"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			posts := 0
			client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
				if call.Method == http.MethodPost {
					posts++
				}
				apiJSON(t, w, pageFixture("123", 1, "<p>The quick brown fox. The quick dog.</p>"))
			})
			_, err := client.AddInline(context.Background(), "123", "body", tc.anchor, tc.index)
			sameCode(t, err, errs.Usage)
			mentions(t, err, tc.want)
			sameInt(t, "posts", posts, 0)
			sameInt(t, "requests", len(calls()), 1)
		})
	}
}

func TestCommentDryRuns(t *testing.T) {
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, _ apiCall) {
		t.Error("a dry run must send nothing")
	})
	dry, err := client.AddDry(context.Background(), "123", "hi")
	pass(t, "AddDry", err)
	same(t, "method", dry.Method, http.MethodPost)
	same(t, "path", dry.Path, "/rest/api/content")
	if !strings.Contains(string(dry.Body), `"type":"comment"`) {
		t.Fatalf("dry body = %s, want the comment request", dry.Body)
	}
	_, err = client.ReplyDry(context.Background(), "600", "agreed")
	pass(t, "ReplyDry", err)
	sameCount(t, calls(), 0)
}

func TestAddInlineDryReadsPageOnly(t *testing.T) {
	reads := 0
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, call apiCall) {
		reads++
		if call.Method != http.MethodGet {
			t.Errorf("dry run sent %s %s", call.Method, call.Path)
		}
		apiJSON(t, w, pageFixture("123", 1, "<p>The quick brown fox.</p>"))
	})
	dry, err := client.AddInlineDry(context.Background(), "123", "which?", "quick", 0)
	pass(t, "AddInlineDry", err)
	same(t, "method", dry.Method, http.MethodPost)
	sameInt(t, "reads", reads, 1)
	sameInt(t, "requests", len(calls()), 1)
	if !strings.Contains(string(dry.Body), `"matchCount":1`) {
		t.Fatalf("dry body = %s, want the derived match count", dry.Body)
	}
}
