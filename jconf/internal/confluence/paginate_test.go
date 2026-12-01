package confluence

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
)

// pagedItem is the smallest thing a list endpoint can return.
type pagedItem struct {
	ID string `json:"id"`
}

// scriptPage is one scripted answer: how many items and whether it carries a next link.
type scriptPage struct {
	size int
	next bool
}

// scripted answers each request with the next scripted page.
func scripted(t *testing.T, pages []scriptPage) (client *Client, starts func() []int) {
	t.Helper()
	var mu sync.Mutex
	var seen []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		start, err := strconv.Atoi(query.Get("start"))
		if err != nil {
			t.Errorf("start = %q: %v", query.Get("start"), err)
		}
		limit, err := strconv.Atoi(query.Get("limit"))
		if err != nil {
			t.Errorf("limit = %q: %v", query.Get("limit"), err)
		}
		mu.Lock()
		seen = append(seen, start)
		index := len(seen) - 1
		mu.Unlock()
		if index >= len(pages) {
			t.Errorf("unexpected request %d, script has %d pages", index+1, len(pages))
			http.Error(w, `{"message":"no more scripted pages"}`, http.StatusInternalServerError)
			return
		}
		page := pages[index]
		items := make([]pagedItem, page.size)
		for i := range items {
			items[i] = pagedItem{ID: strconv.Itoa(start + i)}
		}
		body := map[string]any{"results": items, "start": start, "limit": limit, "size": page.size}
		if page.next {
			body["_links"] = map[string]any{
				"next": "/rest/api/content?start=" + strconv.Itoa(start+page.size) + "&limit=" + strconv.Itoa(limit),
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(body); err != nil {
			t.Errorf("encode page: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	return testClient(t, srv.URL, Options{}), func() []int {
		mu.Lock()
		defer mu.Unlock()
		return append([]int(nil), seen...)
	}
}

func TestPaginateFollowsNextLinks(t *testing.T) {
	client, starts := scripted(t, []scriptPage{{2, true}, {2, true}, {1, false}})
	slice, err := paginate[pagedItem](context.Background(), client, "/content/1/child/page", nil, 2, true)
	if err != nil {
		t.Fatalf("paginate: %v", err)
	}
	if len(slice.Items) != 5 {
		t.Fatalf("items = %d, want 5", len(slice.Items))
	}
	if got := len(starts()); got != 3 {
		t.Fatalf("requests = %d, want 3", got)
	}
	if slice.HasMore || slice.Truncated {
		t.Fatalf("HasMore = %v, Truncated = %v, want false/false", slice.HasMore, slice.Truncated)
	}
	if slice.Start != 0 || slice.Limit != 2 || slice.Size != 1 {
		t.Fatalf("Start = %d, Limit = %d, Size = %d", slice.Start, slice.Limit, slice.Size)
	}
	if want := []int{0, 2, 4}; !equalInts(starts(), want) {
		t.Fatalf("starts = %v, want %v", starts(), want)
	}
}

func TestPaginateStopsOnFullPageWithoutNext(t *testing.T) {
	client, starts := scripted(t, []scriptPage{{2, true}, {2, false}})
	slice, err := paginate[pagedItem](context.Background(), client, "/content", nil, 2, true)
	if err != nil {
		t.Fatalf("paginate: %v", err)
	}
	if len(slice.Items) != 4 {
		t.Fatalf("items = %d, want 4", len(slice.Items))
	}
	if got := len(starts()); got != 2 {
		t.Fatalf("requests = %d, want 2", got)
	}
	if slice.HasMore || slice.Next != "" {
		t.Fatalf("HasMore = %v, Next = %q, want false/empty", slice.HasMore, slice.Next)
	}
}

func TestPaginateSinglePageWithoutAll(t *testing.T) {
	client, starts := scripted(t, []scriptPage{{2, true}})
	slice, err := paginate[pagedItem](context.Background(), client, "/content", nil, 2, false)
	if err != nil {
		t.Fatalf("paginate: %v", err)
	}
	if got := len(starts()); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
	if len(slice.Items) != 2 || !slice.HasMore || slice.Next == "" {
		t.Fatalf("items = %d, HasMore = %v, Next = %q", len(slice.Items), slice.HasMore, slice.Next)
	}
}

func TestPaginateCapsAtThousand(t *testing.T) {
	client, starts := scripted(t, []scriptPage{{300, true}, {300, true}, {300, true}, {300, true}})
	slice, err := paginate[pagedItem](context.Background(), client, "/content", nil, 300, true)
	if err != nil {
		t.Fatalf("paginate: %v", err)
	}
	if len(slice.Items) != paginationCap {
		t.Fatalf("items = %d, want %d", len(slice.Items), paginationCap)
	}
	if !slice.Truncated || !slice.HasMore {
		t.Fatalf("Truncated = %v, HasMore = %v, want true/true", slice.Truncated, slice.HasMore)
	}
	if got := len(starts()); got != 4 {
		t.Fatalf("requests = %d, want 4", got)
	}
}

func TestPaginateEmptyFirstPage(t *testing.T) {
	client, starts := scripted(t, []scriptPage{{0, false}})
	slice, err := paginate[pagedItem](context.Background(), client, "/content", nil, 25, true)
	if err != nil {
		t.Fatalf("paginate: %v", err)
	}
	if len(starts()) != 1 {
		t.Fatalf("requests = %d, want 1", len(starts()))
	}
	if len(slice.Items) != 0 || slice.HasMore || slice.Next != "" {
		t.Fatalf("slice = %+v, want empty", slice)
	}
}

func equalInts(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
