package confluence

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/content/md"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// apiCall is one request the test server received, with the /rest/api prefix removed.
type apiCall struct {
	Method string
	Path   string
	Query  url.Values
	Header http.Header
	Body   []byte
}

// apiServer answers every request through respond and records each call.
func apiServer(t *testing.T, opts Options, respond func(w http.ResponseWriter, call apiCall)) (client *Client, calls func() []apiCall) {
	t.Helper()
	var mu sync.Mutex
	var seen []apiCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		call := apiCall{
			Method: r.Method,
			Path:   strings.TrimPrefix(r.URL.Path, "/rest/api"),
			Query:  r.URL.Query(),
			Header: r.Header.Clone(),
			Body:   raw,
		}
		mu.Lock()
		seen = append(seen, call)
		mu.Unlock()
		respond(w, call)
	}))
	t.Cleanup(srv.Close)
	return testClient(t, srv.URL, opts), func() []apiCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]apiCall(nil), seen...)
	}
}

// apiJSON writes one JSON fixture response.
func apiJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Errorf("encode response: %v", err)
	}
}

// apiOne asserts exactly one call was made and returns it.
func apiOne(t *testing.T, calls []apiCall) apiCall {
	t.Helper()
	sameCount(t, calls, 1)
	return calls[0]
}

// same fails unless two strings match.
func same(t *testing.T, field, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %q, want %q", field, got, want)
	}
}

// sameInt fails unless two ints match.
func sameInt(t *testing.T, field string, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %d, want %d", field, got, want)
	}
}

// sameBool fails unless two flags match.
func sameBool(t *testing.T, field string, got, want bool) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %v, want %v", field, got, want)
	}
}

// sameCode fails unless err carries the wanted exit code.
func sameCode(t *testing.T, err error, want errs.Code) {
	t.Helper()
	if got := errs.CodeOf(err); got != want {
		t.Fatalf("err = %v, want exit code %d", err, want)
	}
}

// sameCount fails unless the number of calls matches.
func sameCount(t *testing.T, calls []apiCall, want int) {
	t.Helper()
	if len(calls) != want {
		t.Fatalf("calls = %d, want %d", len(calls), want)
	}
}

// sameCall fails unless the recorded request matches method and path.
func sameCall(t *testing.T, call apiCall, method, path string) {
	t.Helper()
	if call.Method != method || call.Path != path {
		t.Fatalf("request = %s %s, want %s %s", call.Method, call.Path, method, path)
	}
}

// sameQuery fails unless the recorded query matches key for key.
func sameQuery(t *testing.T, call apiCall, want url.Values) {
	t.Helper()
	if call.Query.Encode() != want.Encode() {
		t.Fatalf("query = %v, want %v", call.Query, want)
	}
}

// sameList fails unless two string slices hold the same values.
func sameList(t *testing.T, field string, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%s = %v, want %v", field, got, want)
	}
}

// pass fails when err is not nil.
func pass(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// mentions fails unless err's text contains want.
func mentions(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to mention %q", err, want)
	}
}

// decodeInto unmarshals a recorded request body into T.
func decodeInto[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode request body %s: %v", raw, err)
	}
	return out
}

// topLevelKeys reports which keys a request body carries.
func topLevelKeys(t *testing.T, raw []byte) map[string]bool {
	t.Helper()
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatalf("decode request body %s: %v", raw, err)
	}
	keys := make(map[string]bool, len(generic))
	for key := range generic {
		keys[key] = true
	}
	return keys
}

// pageFixture renders one content answer; the fields writes depend on are parameters.
func pageFixture(id string, version int, body string) map[string]any {
	return map[string]any{
		"id":    id,
		"type":  "page",
		"title": "Runbook",
		"space": map[string]any{"key": "DEV"},
		"ancestors": []any{
			map[string]any{"id": "100", "type": "page"},
			map[string]any{"id": "101", "type": "page"},
		},
		"version": map[string]any{"number": version, "when": "2026-01-02T03:04:05.000Z"},
		"history": map[string]any{"lastUpdated": map[string]any{"when": "2026-02-03T04:05:06.000Z"}},
		"body":    map[string]any{"storage": map[string]any{"value": body, "representation": "storage"}},
		"metadata": map[string]any{
			"labels": map[string]any{"results": []any{map[string]any{"name": "runbook", "prefix": "global"}}},
		},
		"_links": map[string]any{
			"base":  "https://wiki.example.com",
			"webui": "/spaces/DEV/pages/" + id + "/Runbook",
		},
	}
}

// sentBody is the storage part of any write request.
type sentBody struct {
	Storage struct {
		Value          string `json:"value"`
		Representation string `json:"representation"`
	} `json:"storage"`
}

// sentRef is one {id} or {key} reference.
type sentRef struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

// createSent is the decoded POST /content body.
type createSent struct {
	Type      string    `json:"type"`
	Title     string    `json:"title"`
	Space     sentRef   `json:"space"`
	Ancestors []sentRef `json:"ancestors"`
	Body      sentBody  `json:"body"`
}

// updateSent is the decoded PUT /content/{id} body.
type updateSent struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Title     string    `json:"title"`
	Space     sentRef   `json:"space"`
	Ancestors []sentRef `json:"ancestors"`
	Body      sentBody  `json:"body"`
	Version   struct {
		Number    int    `json:"number"`
		MinorEdit bool   `json:"minorEdit"`
		Message   string `json:"message"`
	} `json:"version"`
}

func TestGetPage(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, pageFixture("123", 7, "<p>hello</p>"))
	})
	page, err := client.Get(context.Background(), "123")
	pass(t, "Get", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodGet, "/content/123")
	sameQuery(t, call, url.Values{"expand": {expandPage}})
	same(t, "id", page.ID, "123")
	same(t, "title", page.Title, "Runbook")
	same(t, "space", page.Space, "DEV")
	same(t, "parent", page.Parent, "101")
	sameInt(t, "version", page.Version, 7)
	same(t, "body", page.Body, "<p>hello</p>")
	same(t, "url", page.URL, "https://wiki.example.com/spaces/DEV/pages/123/Runbook")
	same(t, "updated", page.Updated.UTC().Format("2006-01-02T15:04:05Z07:00"), "2026-02-03T04:05:06Z")
	sameInt(t, "labels", len(page.Labels), 1)
	same(t, "label", page.Labels[0].Name, "runbook")
}

func TestGetPageNotFound(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		w.WriteHeader(http.StatusNotFound)
	})
	_, err := client.Get(context.Background(), "404")
	sameCode(t, err, errs.NotFound)
}

func TestGetByTitle(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{"results": []any{pageFixture("123", 1, "<p>x</p>")}, "start": 0, "limit": 25, "size": 1})
	})
	page, err := client.GetByTitle(context.Background(), "DEV", "Runbook")
	pass(t, "GetByTitle", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodGet, "/content")
	sameQuery(t, call, url.Values{
		"spaceKey": {"DEV"},
		"title":    {"Runbook"},
		"type":     {"page"},
		"status":   {"current"},
		"expand":   {expandPage},
	})
	same(t, "id", page.ID, "123")
}

func TestGetByTitleNotFound(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{"results": []any{}, "start": 0, "limit": 25, "size": 0})
	})
	_, err := client.GetByTitle(context.Background(), "DEV", "Runbook")
	sameCode(t, err, errs.NotFound)
	mentions(t, err, "Runbook")
	mentions(t, err, "DEV")
}

func TestGetByTitleAmbiguous(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{
			"results": []any{pageFixture("1", 1, "a"), pageFixture("2", 1, "b")},
			"start":   0,
			"limit":   25,
			"size":    2,
		})
	})
	_, err := client.GetByTitle(context.Background(), "DEV", "Runbook")
	sameCode(t, err, errs.Upstream)
	mentions(t, err, "ambiguous")
}

func TestChildren(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{"results": []any{pageFixture("201", 2, "<p>child</p>")}, "start": 0, "limit": 7, "size": 1})
	})
	slice, err := client.Children(context.Background(), "123", 7, false)
	pass(t, "Children", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodGet, "/content/123/child/page")
	sameQuery(t, call, url.Values{"expand": {expandChildren}, "start": {"0"}, "limit": {"7"}})
	sameInt(t, "items", len(slice.Items), 1)
	same(t, "item id", slice.Items[0].ID, "201")
	sameInt(t, "item version", slice.Items[0].Version, 2)
	sameInt(t, "limit", slice.Limit, 7)
	sameBool(t, "has more", slice.HasMore, false)
}

func TestTree(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{
			"results": []any{map[string]any{
				"id":    "301",
				"title": "Child",
				"ancestors": []any{
					map[string]any{"id": "300", "type": "page"},
					map[string]any{"id": "305", "type": "page"},
				},
				"version": map[string]any{"number": 2, "when": "2026-01-01T00:00:00.000Z"},
				"_links":  map[string]any{"base": "https://wiki.example.com", "webui": "/spaces/DEV/pages/301/Child"},
			}},
			"start": 0,
			"limit": 10,
			"size":  1,
		})
	})
	slice, err := client.Tree(context.Background(), "DEV", 10, false)
	pass(t, "Tree", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodGet, "/space/DEV/content")
	sameQuery(t, call, url.Values{"type": {"page"}, "expand": {expandTree}, "start": {"0"}, "limit": {"10"}})
	sameInt(t, "items", len(slice.Items), 1)
	page := slice.Items[0]
	same(t, "parent", page.Parent, "300")
	same(t, "space", page.Space, "DEV")
	same(t, "title", page.Title, "Child")
	sameInt(t, "version", page.Version, 2)
	same(t, "url", page.URL, "https://wiki.example.com/spaces/DEV/pages/301/Child")
}

func TestHistory(t *testing.T) {
	cases := []struct {
		name    string
		content map[string]any
		want    string
	}{
		{"content.body.storage", map[string]any{
			"id": "123", "title": "Runbook",
			"body": map[string]any{"storage": map[string]any{"value": "<p>old</p>"}},
		}, "<p>old</p>"},
		{"content.storage", map[string]any{
			"id": "123", "title": "Runbook",
			"storage": map[string]any{"value": "<p>contracted</p>"},
		}, "<p>contracted</p>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
				apiJSON(t, w, map[string]any{
					"number":  4,
					"when":    "2026-03-04T05:06:07.000Z",
					"content": tc.content,
					"_links":  map[string]any{"base": "https://wiki.example.com", "webui": "/spaces/DEV/pages/123/Runbook"},
				})
			})
			page, err := client.History(context.Background(), "123", 4)
			pass(t, "History", err)
			call := apiOne(t, calls())
			sameCall(t, call, http.MethodGet, "/content/123/version/4")
			sameQuery(t, call, url.Values{"expand": {expandHistory}})
			same(t, "body", page.Body, tc.want)
			same(t, "id", page.ID, "123")
			same(t, "title", page.Title, "Runbook")
			sameInt(t, "version", page.Version, 4)
			same(t, "updated", page.Updated.UTC().Format("2006-01-02T15:04:05Z07:00"), "2026-03-04T05:06:07Z")
		})
	}
}

func TestDiff(t *testing.T) {
	bodies := map[string]string{"2": "one\ntwo\nthree", "5": "one\nTWO\nthree"}
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		version := strings.TrimPrefix(call.Path, "/content/123/version/")
		number, err := strconv.Atoi(version)
		pass(t, "version in path", err)
		apiJSON(t, w, map[string]any{
			"number":  number,
			"content": map[string]any{"id": "123", "body": map[string]any{"storage": map[string]any{"value": bodies[version]}}},
		})
	})
	diff, err := client.Diff(context.Background(), "123", 2, 5)
	pass(t, "Diff", err)
	want := "--- a/version/2\n+++ b/version/5\n@@ -1,3 +1,3 @@\n one\n-two\n+TWO\n three\n"
	same(t, "diff", diff, want)
	calls0 := calls()
	sameCount(t, calls0, 2)
	sameList(t, "paths", []string{calls0[0].Path, calls0[1].Path},
		[]string{"/content/123/version/2", "/content/123/version/5"})
}

func TestUnifiedDiff(t *testing.T) {
	cases := []struct {
		name   string
		before string
		after  string
		want   string
	}{
		{"identical", "one\ntwo", "one\ntwo", ""},
		{"one changed line", "one\ntwo\nthree", "one\nTWO\nthree",
			"--- a/version/1\n+++ b/version/2\n@@ -1,3 +1,3 @@\n one\n-two\n+TWO\n three\n"},
		{"appended block", "one\ntwo", "one\ntwo\nthree\nfour",
			"--- a/version/1\n+++ b/version/2\n@@ -1,2 +1,4 @@\n one\n two\n+three\n+four\n"},
		{"empty body", "", "<p>x</p>",
			"--- a/version/1\n+++ b/version/2\n@@ -0,0 +1,1 @@\n+<p>x</p>\n"},
		{"both empty", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			same(t, "diff", unifiedDiff(1, 2, tc.before, tc.after), tc.want)
		})
	}
}

func TestCreate(t *testing.T) {
	cases := []struct {
		name       string
		parent     string
		wantParent bool
	}{
		{"with parent", "999", true},
		{"without parent", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
				apiJSON(t, w, pageFixture("456", 1, "<p>hi</p>"))
			})
			spec := CreateSpec{Space: "DEV", Title: "Runbook", Parent: tc.parent, Body: "<p>hi</p>"}
			page, err := client.Create(context.Background(), spec)
			pass(t, "Create", err)
			call := apiOne(t, calls())
			sameCall(t, call, http.MethodPost, "/content")
			sent := decodeInto[createSent](t, call.Body)
			same(t, "type", sent.Type, "page")
			same(t, "title", sent.Title, "Runbook")
			same(t, "space", sent.Space.Key, "DEV")
			same(t, "body", sent.Body.Storage.Value, "<p>hi</p>")
			same(t, "representation", sent.Body.Storage.Representation, "storage")
			sameBool(t, "ancestors sent", topLevelKeys(t, call.Body)["ancestors"], tc.wantParent)
			if tc.wantParent {
				sameList(t, "ancestors", ancestorIDs(sent.Ancestors), []string{"999"})
			}
			same(t, "page id", page.ID, "456")
		})
	}
}

func TestCreateDry(t *testing.T) {
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, _ apiCall) {
		t.Error("a dry run must send nothing")
	})
	spec := CreateSpec{Space: "DEV", Title: "Runbook", Parent: "999", Body: "<p>hi</p>"}
	dry, err := client.CreateDry(context.Background(), spec)
	pass(t, "CreateDry", err)
	sameCount(t, calls(), 0)
	same(t, "method", dry.Method, http.MethodPost)
	same(t, "path", dry.Path, "/rest/api/content")
	sent := decodeInto[createSent](t, dry.Body)
	same(t, "title", sent.Title, "Runbook")
	sameList(t, "ancestors", ancestorIDs(sent.Ancestors), []string{"999"})
}

func TestCreateUnauthorized(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	_, err := client.Create(context.Background(), CreateSpec{Space: "DEV", Title: "T", Body: "<p>x</p>"})
	sameCode(t, err, errs.Auth)
}

func TestUpdate(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		if call.Method == http.MethodGet {
			apiJSON(t, w, pageFixture("123", 3, "<p>old</p>"))
			return
		}
		apiJSON(t, w, pageFixture("123", 4, "<p>new</p>"))
	})
	spec := UpdateSpec{
		ID:             "123",
		Title:          "New title",
		Body:           "<p>new</p>",
		ExpectVersion:  3,
		Minor:          true,
		VersionComment: "tidy up",
		Parent:         "555",
	}
	page, err := client.Update(context.Background(), spec)
	pass(t, "Update", err)
	calls0 := calls()
	sameCount(t, calls0, 2)
	sameCall(t, calls0[0], http.MethodGet, "/content/123")
	sameCall(t, calls0[1], http.MethodPut, "/content/123")
	sent := decodeInto[updateSent](t, calls0[1].Body)
	same(t, "id", sent.ID, "123")
	same(t, "type", sent.Type, "page")
	same(t, "title", sent.Title, "New title")
	same(t, "space", sent.Space.Key, "DEV")
	sameInt(t, "version", sent.Version.Number, 4)
	sameBool(t, "minor", sent.Version.MinorEdit, true)
	same(t, "message", sent.Version.Message, "tidy up")
	same(t, "body", sent.Body.Storage.Value, "<p>new</p>")
	same(t, "representation", sent.Body.Storage.Representation, "storage")
	sameList(t, "ancestors", ancestorIDs(sent.Ancestors), []string{"555"})
	sameInt(t, "result version", page.Version, 4)
}

func TestUpdateKeepsCurrentTitleAndParent(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, pageFixture("123", 3, "<p>old</p>"))
	})
	_, err := client.Update(context.Background(), UpdateSpec{ID: "123", Body: "<p>new</p>"})
	pass(t, "Update", err)
	calls0 := calls()
	sameCount(t, calls0, 2)
	sent := decodeInto[updateSent](t, calls0[1].Body)
	same(t, "title", sent.Title, "Runbook")
	sameBool(t, "ancestors sent", topLevelKeys(t, calls0[1].Body)["ancestors"], false)
	sameBool(t, "minor", sent.Version.MinorEdit, false)
	same(t, "message", sent.Version.Message, "")
}

func TestUpdatePinnedMismatch(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, pageFixture("123", 3, "<p>old</p>"))
	})
	_, err := client.Update(context.Background(), UpdateSpec{ID: "123", Body: "<p>new</p>", ExpectVersion: 2})
	sameCode(t, err, errs.Conflict)
	mentions(t, err, "2")
	mentions(t, err, "3")
	sameCount(t, calls(), 1)
}

func TestUpdateConflict(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		if call.Method == http.MethodGet {
			apiJSON(t, w, pageFixture("123", 3, "<p>old</p>"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		if _, err := io.WriteString(w, `{"message":"Version conflict: sent 4, current version is 5"}`); err != nil {
			t.Errorf("write conflict: %v", err)
		}
	})
	_, err := client.Update(context.Background(), UpdateSpec{ID: "123", Body: "<p>new</p>"})
	sameCode(t, err, errs.Conflict)
	mentions(t, err, "sent 4")
	mentions(t, err, "has 5")
	sameCount(t, calls(), 2)
}

func TestUpdateDry(t *testing.T) {
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, call apiCall) {
		sameCall(t, call, http.MethodGet, "/content/123")
		apiJSON(t, w, pageFixture("123", 3, "<p>old</p>"))
	})
	dry, err := client.UpdateDry(context.Background(), UpdateSpec{ID: "123", Body: "<p>new</p>"})
	pass(t, "UpdateDry", err)
	sameCount(t, calls(), 1)
	same(t, "method", dry.Method, http.MethodPut)
	same(t, "path", dry.Path, "/rest/api/content/123")
	sent := decodeInto[updateSent](t, dry.Body)
	sameInt(t, "version", sent.Version.Number, 4)
	same(t, "body", sent.Body.Storage.Value, "<p>new</p>")
}

func TestUpdateSection(t *testing.T) {
	const original = `<h1>Intro</h1><p>hello</p><h1>Details</h1><p>old details</p><h2>Sub</h2><p>sub</p><h1>End</h1><p>bye</p>`
	converted, err := md.MarkdownToStorage([]byte("new details"))
	pass(t, "MarkdownToStorage", err)
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		if call.Method == http.MethodGet {
			apiJSON(t, w, pageFixture("123", 3, original))
			return
		}
		apiJSON(t, w, pageFixture("123", 4, original))
	})
	_, err = client.UpdateSection(context.Background(), UpdateSpec{ID: "123", Body: "new details"}, "Details")
	pass(t, "UpdateSection", err)
	calls0 := calls()
	sameCount(t, calls0, 2)
	sameCall(t, calls0[1], http.MethodPut, "/content/123")
	sent := decodeInto[updateSent](t, calls0[1].Body)
	head := "<h1>Details</h1>"
	contentAt := strings.Index(original, head) + len(head)
	tailAt := strings.Index(original, "<h1>End</h1>")
	want := original[:contentAt] + string(converted) + original[tailAt:]
	same(t, "body", sent.Body.Storage.Value, want)
	sameInt(t, "version", sent.Version.Number, 4)
}

func TestUpdateSectionBodyIsStorage(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, pageFixture("123", 3, `<h1>Details</h1><p>old</p>`))
	})
	spec := UpdateSpec{ID: "123", Body: "<p>raw</p>", BodyIsStorage: true}
	_, err := client.UpdateSection(context.Background(), spec, "Details")
	pass(t, "UpdateSection", err)
	sent := decodeInto[updateSent](t, calls()[1].Body)
	same(t, "body", sent.Body.Storage.Value, `<h1>Details</h1><p>raw</p>`)
}

func TestUpdateSectionRejectsBadHeadings(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		heading string
		want    string
	}{
		{"unknown", `<h1>Intro</h1><p>x</p><h1>End</h1>`, "Missing", "Intro"},
		{"duplicate", `<h1>Details</h1><p>a</p><h1>Details</h1><p>b</p>`, "Details", "sections are titled"},
		{"page title", `<h1>Intro</h1><p>x</p>`, "Runbook", "page title"},
		{"no headings", `<p>x</p>`, "Intro", "no headings"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
				apiJSON(t, w, pageFixture("123", 3, tc.body))
			})
			_, err := client.UpdateSection(context.Background(), UpdateSpec{ID: "123", Body: "x"}, tc.heading)
			sameCode(t, err, errs.Usage)
			mentions(t, err, tc.want)
			sameCount(t, calls(), 1)
		})
	}
}

func TestDelete(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		w.WriteHeader(http.StatusNoContent)
	})
	pass(t, "Delete", client.Delete(context.Background(), "123"))
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodDelete, "/content/123")
	same(t, "status", call.Query.Get("status"), "current")
}

func TestDeleteDry(t *testing.T) {
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, _ apiCall) {
		t.Error("a dry run must send nothing")
	})
	dry, err := client.DeleteDry(context.Background(), "123")
	pass(t, "DeleteDry", err)
	sameCount(t, calls(), 0)
	same(t, "method", dry.Method, http.MethodDelete)
	same(t, "path", dry.Path, "/rest/api/content/123?status=current")
	sameInt(t, "body bytes", len(dry.Body), 0)
}

func TestDeleteNotFound(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		w.WriteHeader(http.StatusNotFound)
	})
	sameCode(t, client.Delete(context.Background(), "404"), errs.NotFound)
}

func TestMove(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, pageFixture("123", 3, "<p>body</p>"))
	})
	page, err := client.Move(context.Background(), "123", "777", "OPS")
	pass(t, "Move", err)
	calls0 := calls()
	sameCount(t, calls0, 2)
	sameCall(t, calls0[1], http.MethodPut, "/content/123")
	sent := decodeInto[updateSent](t, calls0[1].Body)
	sameList(t, "ancestors", ancestorIDs(sent.Ancestors), []string{"777"})
	same(t, "space", sent.Space.Key, "OPS")
	sameInt(t, "version", sent.Version.Number, 4)
	same(t, "body", sent.Body.Storage.Value, "<p>body</p>")
	same(t, "page id", page.ID, "123")
}

func TestMoveKeepsSpace(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, pageFixture("123", 3, "<p>body</p>"))
	})
	_, err := client.Move(context.Background(), "123", "777", "")
	pass(t, "Move", err)
	sent := decodeInto[updateSent](t, calls()[1].Body)
	same(t, "space", sent.Space.Key, "DEV")
}

func TestMoveDry(t *testing.T) {
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, call apiCall) {
		sameCall(t, call, http.MethodGet, "/content/123")
		apiJSON(t, w, pageFixture("123", 3, "<p>body</p>"))
	})
	dry, err := client.MoveDry(context.Background(), "123", "777", "")
	pass(t, "MoveDry", err)
	sameCount(t, calls(), 1)
	same(t, "method", dry.Method, http.MethodPut)
	sent := decodeInto[updateSent](t, dry.Body)
	sameList(t, "ancestors", ancestorIDs(sent.Ancestors), []string{"777"})
}

// ancestorIDs flattens the references a write request carries.
func ancestorIDs(refs []sentRef) []string {
	ids := make([]string, len(refs))
	for i, ref := range refs {
		ids[i] = ref.ID
	}
	return ids
}

// attachmentList is the child/attachment answer that copy walks.
func attachmentList() map[string]any {
	return map[string]any{
		"results": []any{
			map[string]any{
				"id":         "a1",
				"title":      "a.txt",
				"extensions": map[string]any{"fileSize": 5},
				"version":    map[string]any{"number": 1},
				"_links":     map[string]any{"download": "/download/attachments/123/a.txt"},
			},
			map[string]any{
				"id":      "a2",
				"title":   "b.png",
				"version": map[string]any{"number": 2},
				"_links":  map[string]any{"download": "/download/attachments/123/b.png"},
			},
		},
		"start": 0,
		"limit": 25,
		"size":  2,
	}
}

func TestCopyWithoutAttachments(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		if call.Method == http.MethodGet {
			apiJSON(t, w, pageFixture("123", 3, "<p>source</p>"))
			return
		}
		apiJSON(t, w, pageFixture("456", 1, "<p>source</p>"))
	})
	page, err := client.Copy(context.Background(), "123", "OPS", "Copied", "999", false)
	pass(t, "Copy", err)
	calls0 := calls()
	sameCount(t, calls0, 2)
	sameCall(t, calls0[1], http.MethodPost, "/content")
	sent := decodeInto[createSent](t, calls0[1].Body)
	same(t, "title", sent.Title, "Copied")
	same(t, "space", sent.Space.Key, "OPS")
	sameList(t, "ancestors", ancestorIDs(sent.Ancestors), []string{"999"})
	same(t, "body", sent.Body.Storage.Value, "<p>source</p>")
	same(t, "page id", page.ID, "456")
}

// wantUpload is one expected attachment copy.
type wantUpload struct{ name, content string }

// checkUploads asserts each source file reached the new page, one request each.
func checkUploads(t *testing.T, calls []apiCall, target string, want []wantUpload) {
	t.Helper()
	var uploads []apiCall
	for _, call := range calls {
		if call.Method == http.MethodPost && call.Path == target {
			uploads = append(uploads, call)
		}
	}
	sameCount(t, uploads, len(want))
	for i, file := range want {
		same(t, "X-Atlassian-Token", uploads[i].Header.Get("X-Atlassian-Token"), "no-check")
		// The copy reuses the upload path, so it carries the same JSON accept header.
		same(t, "Accept", uploads[i].Header.Get("Accept"), "application/json")
		body := string(uploads[i].Body)
		if !strings.Contains(body, `filename="`+file.name+`"`) || !strings.Contains(body, file.content) {
			t.Fatalf("upload of %s = %s", file.name, body)
		}
	}
}

func TestCopyWithAttachments(t *testing.T) {
	files := map[string]string{"/download/attachments/123/a.txt": "hello", "/download/attachments/123/b.png": "png"}
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		switch {
		case call.Method == http.MethodPost && call.Path == "/content":
			apiJSON(t, w, pageFixture("456", 1, "<p>source</p>"))
		case call.Path == "/content/123":
			apiJSON(t, w, pageFixture("123", 3, "<p>source</p>"))
		case call.Path == "/content/123/child/attachment":
			apiJSON(t, w, attachmentList())
		case strings.HasPrefix(call.Path, "/download/"):
			if _, err := io.WriteString(w, files[call.Path]); err != nil {
				t.Errorf("write file: %v", err)
			}
		default:
			apiJSON(t, w, map[string]any{"results": []any{}})
		}
	})
	_, err := client.Copy(context.Background(), "123", "OPS", "Copied", "", true)
	pass(t, "Copy", err)
	calls0 := calls()
	sameCount(t, calls0, 7)
	checkUploads(t, calls0, "/content/456/child/attachment", []wantUpload{{"a.txt", "hello"}, {"b.png", "png"}})
}

func TestCopyDry(t *testing.T) {
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, call apiCall) {
		sameCall(t, call, http.MethodGet, "/content/123")
		apiJSON(t, w, pageFixture("123", 3, "<p>source</p>"))
	})
	dry, err := client.CopyDry(context.Background(), "123", "OPS", "Copied", "", true)
	pass(t, "CopyDry", err)
	sameCount(t, calls(), 1)
	same(t, "method", dry.Method, http.MethodPost)
	sent := decodeInto[createSent](t, dry.Body)
	same(t, "title", sent.Title, "Copied")
	same(t, "body", sent.Body.Storage.Value, "<p>source</p>")
}

func TestCreateDryWithoutFlagCreates(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, pageFixture("456", 1, "<p>hi</p>"))
	})
	dry, err := client.CreateDry(context.Background(), CreateSpec{Space: "DEV", Title: "Runbook", Body: "<p>hi</p>"})
	pass(t, "CreateDry", err)
	sameCount(t, calls(), 1)
	if dry != nil {
		t.Fatalf("dry run = %+v, want nil when the flag is off", dry)
	}
}

func TestCopyWithoutNewIDFails(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		if call.Method == http.MethodGet {
			apiJSON(t, w, pageFixture("123", 3, "<p>source</p>"))
			return
		}
		apiJSON(t, w, map[string]any{})
	})
	_, err := client.Copy(context.Background(), "123", "OPS", "Copied", "", true)
	sameCode(t, err, errs.Upstream)
}

func TestProbePage(t *testing.T) {
	c, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		page := `{"id":"123","title":"Runbook","space":{"key":"DEV"},"version":{"number":7}}`
		if call.Path == "/content" {
			page = `{"results":[` + page + `]}`
		}
		_, _ = io.WriteString(w, page)
	})
	for _, id := range []string{"123", ""} {
		p, err := c.Probe(t.Context(), id, "DEV", "Runbook")
		pass(t, "probe", err)
		same(t, "id", p.ID, "123")
		sameInt(t, "version", p.Version, 7)
	}
	for _, call := range calls() {
		expand := call.Query.Get("expand")
		if strings.Contains(expand, "body") || !strings.Contains(expand, "version") {
			t.Fatal(expand)
		}
	}
	same(t, "title", calls()[1].Query.Get("title"), "Runbook")
	same(t, "space", calls()[1].Query.Get("spaceKey"), "DEV")
}

func TestCurrentStoragePresence(t *testing.T) {
	for _, tc := range []struct {
		storage string
		ok      bool
	}{
		{`{}`, false}, {`{"value":null}`, false}, {`{"value":""}`, true},
	} {
		c, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
			_, _ = io.WriteString(w, `{"id":"123","version":{"number":7},"body":{"storage":`+tc.storage+`}}`)
		})
		_, err := c.Get(t.Context(), "123")
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.storage, err)
		}
		if _, err := c.Get(t.Context(), "124"); err == nil {
			t.Error("wrong id accepted")
		}
	}
}

func TestProbeRejectsMismatches(t *testing.T) {
	for _, body := range []string{
		`{"id":"123"}`, `{"id":"123","version":{"number":0}}`, `{"id":"456","version":{"number":7}}`,
		`{"results":[{"id":"123","title":"Other","space":{"key":"DEV"},"version":{"number":7}}]}`,
		`{"results":[{"id":"123","title":"Runbook","space":{"key":"OTHER"},"version":{"number":7}}]}`,
	} {
		c, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) { _, _ = io.WriteString(w, body) })
		id := "123"
		if strings.Contains(body, "results") {
			id = ""
		}
		if _, err := c.Probe(t.Context(), id, "DEV", "Runbook"); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestPagePatchNoReplay(t *testing.T) {
	for _, status := range []int{302, 307, 308} {
		for _, op := range []string{"create", "copy"} {
			t.Run(op+strconv.Itoa(status), func(t *testing.T) {
				c, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
					if call.Path == "/content" {
						w.Header().Set("Location", "/rest/api/content/456")
						w.WriteHeader(status)
						return
					}
					apiJSON(t, w, pageFixture("123", 7, "<p>old</p>"))
				})
				var err error
				if op == "copy" {
					_, err = c.Copy(t.Context(), "123", "DEV", "Copied", "", false)
				} else {
					_, err = c.Create(t.Context(), CreateSpec{Space: "DEV", Title: "New", Body: "<p>new</p>"})
				}
				got := calls()
				if op == "copy" {
					sameCount(t, got, 2)
					got = got[1:]
				}
				sameCall(t, apiOne(t, got), http.MethodPost, "/content")
				sameCode(t, err, errs.Upstream)
			})
		}
	}
	for _, status := range []int{307, 308, 409} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			c, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
				switch {
				case call.Method == http.MethodGet:
					apiJSON(t, w, pageFixture("123", 7, "<p>old</p>"))
				case call.Path == "/content/123":
					w.Header().Set("Location", "/rest/api/content/456")
					w.WriteHeader(status)
				default:
					apiJSON(t, w, pageFixture("456", 8, "<p>new</p>"))
				}
			})
			_, err := c.Update(t.Context(), UpdateSpec{ID: "123", ExpectVersion: 7, Body: "<p>new</p>"})
			got := calls()
			sameCount(t, got, 2)
			sameCall(t, got[0], http.MethodGet, "/content/123")
			sameCall(t, got[1], http.MethodPut, "/content/123")
			if err == nil {
				t.Fatal("publication unexpectedly succeeded")
			}
			if status == 409 {
				sameCode(t, err, errs.Conflict)
			}
		})
	}
}

func TestPagePatchPreviewAndPublish(t *testing.T) {
	const source = `<p>old</p><p data-id='keep'>live</p>`
	for _, tc := range []struct {
		name  string
		patch md.Patch
		want  string
	}{
		{"text", md.Patch{OldText: "old", Replacement: "new"}, `<p>new</p><p data-id='keep'>live</p>`},
		{"lines", md.Patch{Lines: "1", Replacement: "new"}, "<p>new</p>\n<p data-id='keep'>live</p>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serve := func(w http.ResponseWriter, call apiCall) {
				if call.Method == http.MethodGet {
					apiJSON(t, w, pageFixture("123", 7, source))
					return
				}
				apiJSON(t, w, pageFixture("123", 8, tc.want))
			}
			spec := UpdateSpec{ID: "123", ExpectVersion: 7, Patch: &tc.patch, Minor: true, VersionComment: "note"}
			preview, reads := apiServer(t, Options{DryRun: true}, serve)
			dry, err := preview.UpdateDry(t.Context(), spec)
			pass(t, "preview", err)
			sameCall(t, apiOne(t, reads()), http.MethodGet, "/content/123")
			publish, calls := apiServer(t, Options{}, serve)
			_, err = publish.Update(t.Context(), spec)
			pass(t, "publish", err)
			got := calls()
			sameCount(t, got, 2)
			sameCall(t, got[0], http.MethodGet, "/content/123")
			sameCall(t, got[1], http.MethodPut, "/content/123")
			same(t, "preview", string(dry.Body), string(got[1].Body))
			sent := decodeInto[updateSent](t, got[1].Body)
			same(t, "storage", sent.Body.Storage.Value, tc.want)
			sameInt(t, "version", sent.Version.Number, 8)
			sameBool(t, "minor", sent.Version.MinorEdit, true)
			same(t, "comment", sent.Version.Message, "note")
		})
	}
}

func TestPagePatchUnsafeNoPut(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		patch        md.Patch
		code         errs.Code
	}{
		{"stale", "<p>old</p>", md.Patch{OldText: "old"}, errs.Conflict},
		{"ambiguous", "<p>old old</p>", md.Patch{OldText: "old"}, errs.Usage},
		{"unsafe", "<p><b>old</b></p>", md.Patch{Lines: "1", Replacement: "new"}, errs.Usage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) { apiJSON(t, w, pageFixture("123", 7, tc.source)) })
			spec := UpdateSpec{ID: "123", ExpectVersion: 7, Patch: &tc.patch}
			if tc.code == errs.Conflict {
				spec.ExpectVersion = 6
			}
			_, err := c.Update(t.Context(), spec)
			sameCode(t, err, tc.code)
			sameCall(t, apiOne(t, calls()), http.MethodGet, "/content/123")
		})
	}
}
