package confluence

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

// pageTitles lists the titles of one page slice.
func pageTitles(pages []Page) []string {
	titles := make([]string, len(pages))
	for i, page := range pages {
		titles[i] = page.Title
	}
	return titles
}

// searchHit is one fixture hit; the page wire shape is all Search reads.
func searchHit(id, title string) map[string]any {
	return map[string]any{
		"id":      id,
		"type":    "page",
		"title":   title,
		"space":   map[string]any{"key": "DEV"},
		"version": map[string]any{"number": 3},
	}
}

func TestSearchCQLPassesThrough(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{"results": []any{searchHit("1", "Runbook")}, "start": 0, "limit": 25, "size": 1})
	})
	slice, err := client.Search(context.Background(), `space = DEV and text ~ "runbook"`, true, 0, false)
	pass(t, "Search", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodGet, "/content/search")
	same(t, "cql", call.Query.Get("cql"), `space = DEV and text ~ "runbook"`)
	sameList(t, "results", pageTitles(slice.Items), []string{"Runbook"})
}

func TestSearchPlainWordsEscapeAsOneClause(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{"results": []any{}, "start": 0, "limit": 25, "size": 0})
	})
	_, err := client.Search(context.Background(), `say "hi" \ there`, false, 0, false)
	pass(t, "Search", err)
	same(t, "cql", apiOne(t, calls()).Query.Get("cql"), `text ~ "say \"hi\" \\ there"`)
}

func TestSearchFallsBackToLegacyEndpoint(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, call apiCall) {
		if call.Path == "/content/search" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			if _, err := w.Write([]byte(`{"message":"no such endpoint"}`)); err != nil {
				t.Errorf("write 404: %v", err)
			}
			return
		}
		apiJSON(t, w, map[string]any{"results": []any{searchHit("7", "Legacy")}, "start": 0, "limit": 25, "size": 1})
	})
	slice, err := client.Search(context.Background(), `text ~ "legacy"`, true, 0, false)
	pass(t, "Search", err)
	seen := calls()
	sameCount(t, seen, 2)
	sameCall(t, seen[0], http.MethodGet, "/content/search")
	sameCall(t, seen[1], http.MethodGet, "/search")
	same(t, "fallback cql", seen[1].Query.Get("cql"), `text ~ "legacy"`)
	sameList(t, "results", pageTitles(slice.Items), []string{"Legacy"})
}

func TestSearchSendsPaginationParams(t *testing.T) {
	batches := 0
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		batches++
		page := map[string]any{
			"results": []any{searchHit("1", "A"), searchHit("2", "B")},
			"start":   5,
			"limit":   7,
			"size":    2,
		}
		if batches == 1 {
			page["_links"] = map[string]any{"next": "/rest/api/content/search?cql=x&limit=7&start=12"}
		}
		apiJSON(t, w, page)
	})
	slice, err := client.Search(context.Background(), `type = page`, true, 7, true)
	pass(t, "Search", err)
	seen := calls()
	sameCount(t, seen, 2)
	want := url.Values{"cql": {`type = page`}, "expand": {"space,version"}, "limit": {"7"}, "start": {"12"}}
	sameQuery(t, seen[1], want)
	sameInt(t, "start", slice.Start, 5)
	sameInt(t, "items", len(slice.Items), 4)
	sameBool(t, "has more", slice.HasMore, false)
}
