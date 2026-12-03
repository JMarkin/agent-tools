package confluence

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// reply is one scripted answer; status 0 means 200.
type reply struct {
	status int
	header http.Header
	body   string
}

// fakeInstance is a scripted Confluence instance: each path answers its replies in order and
// repeats the last one, so a redirect loop needs a single-entry script. It counts every request
// per path, which is how the scenarios prove no retry happened and no page was skipped.
type fakeInstance struct {
	mu     sync.Mutex
	script map[string][]reply
	hits   map[string]int
}

// newFakeInstance scripts one instance; paths are relative to /rest/api.
func newFakeInstance(script map[string][]reply) *fakeInstance {
	return &fakeInstance{script: script, hits: make(map[string]int)}
}

func (f *fakeInstance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/rest/api")
	f.mu.Lock()
	index := f.hits[path]
	f.hits[path]++
	f.mu.Unlock()

	replies, scripted := f.script[path]
	if !scripted {
		writeReply(w, reply{status: http.StatusNotFound, body: `{"message":"path not scripted"}`})
		return
	}
	writeReply(w, replies[min(index, len(replies)-1)])
}

// count is how many requests came in on one path, below /rest/api.
func (f *fakeInstance) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[path]
}

// writeReply sends one scripted answer.
func writeReply(w http.ResponseWriter, item reply) {
	if item.header == nil {
		w.Header().Set("Content-Type", "application/json")
	}
	for key, values := range item.header {
		w.Header()[key] = values
	}
	status := item.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, item.body)
}

// serve starts the fake instance and returns a client pointed at it.
func serve(t *testing.T, fake *fakeInstance) *Client {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return testClient(t, srv.URL, Options{})
}

// TestScenarioRejectedCredentials covers US4-1: a 401 or 403 is reported once, as errs.Auth,
// with the token absent from the message and no retry behind it.
func TestScenarioRejectedCredentials(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			fake := newFakeInstance(map[string][]reply{
				"/content/1": {{status: status, body: `{"message":"token rejected"}`}},
			})
			_, err := serve(t, fake).Get(context.Background(), "1")
			if got := errs.CodeOf(err); got != errs.Auth {
				t.Fatalf("code = %d, want %d (%v)", got, errs.Auth, err)
			}
			if !strings.Contains(err.Error(), "token rejected") {
				t.Fatalf("message %q lost the API text", err)
			}
			if strings.Contains(err.Error(), "s3cr3t") {
				t.Fatalf("message carries the token: %q", err)
			}
			if got := fake.count("/content/1"); got != 1 {
				t.Fatalf("requests = %d, want 1: a rejected credential is not retried", got)
			}
		})
	}
}

// TestScenarioPagination covers US4-2: --all collects both pages in the order the server sent
// them, with exactly one request per page.
func TestScenarioPagination(t *testing.T) {
	fake := newFakeInstance(map[string][]reply{
		"/content/9/child/page": {
			{body: `{"results":[{"id":"1","title":"One"},{"id":"2","title":"Two"}],"start":0,"limit":2,` +
				`"size":2,"_links":{"next":"/rest/api/content/9/child/page?start=2&limit=2"}}`},
			{body: `{"results":[{"id":"3","title":"Three"}],"start":2,"limit":2,"size":1}`},
		},
	})

	slice, err := serve(t, fake).Children(context.Background(), "9", 2, true)
	if err != nil {
		t.Fatalf("Children: %v", err)
	}
	ids := make([]string, len(slice.Items))
	for i, page := range slice.Items {
		ids[i] = page.ID
	}
	if got := strings.Join(ids, ","); got != "1,2,3" {
		t.Fatalf("order = %q, want 1,2,3", got)
	}
	if slice.HasMore {
		t.Fatal("HasMore = true after the page without a next link")
	}
	if got := fake.count("/content/9/child/page"); got != 2 {
		t.Fatalf("requests = %d, want 2: one per page", got)
	}
}

// TestScenarioCrossHostRedirectRefused covers US4-3: the bearer token never leaves its host.
func TestScenarioCrossHostRedirectRefused(t *testing.T) {
	elsewhere := newFakeInstance(map[string][]reply{"/stolen": {{body: `{}`}}})
	other := httptest.NewServer(elsewhere)
	t.Cleanup(other.Close)

	fake := newFakeInstance(map[string][]reply{
		"/content/1": {{
			status: http.StatusFound,
			header: http.Header{"Location": {other.URL + "/rest/api/stolen"}},
		}},
	})
	_, err := serve(t, fake).Get(context.Background(), "1")
	if got := errs.CodeOf(err); got != errs.Upstream {
		t.Fatalf("code = %d, want %d (%v)", got, errs.Upstream, err)
	}
	if !strings.Contains(err.Error(), "redirect not followed") {
		t.Fatalf("message %q does not name the refused redirect", err)
	}
	if got := fake.count("/content/1"); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
	if got := elsewhere.count("/stolen"); got != 0 {
		t.Fatalf("off-host redirect followed %d times, want 0", got)
	}
}

// TestScenarioSameHostRedirectCap covers US4-3: a same-host chain is followed up to maxRedirects.
func TestScenarioSameHostRedirectCap(t *testing.T) {
	loop := reply{status: http.StatusFound, header: http.Header{"Location": {"/rest/api/content/1"}}}
	fake := newFakeInstance(map[string][]reply{"/content/1": {loop}})

	_, err := serve(t, fake).Get(context.Background(), "1")
	if got := errs.CodeOf(err); got != errs.Upstream {
		t.Fatalf("code = %d, want %d (%v)", got, errs.Upstream, err)
	}
	if !strings.Contains(err.Error(), "redirect not followed") {
		t.Fatalf("message %q does not name the refused redirect", err)
	}
	// Ten hops is the documented cap; comparing to the literal keeps a raised cap visible.
	if got := fake.count("/content/1"); got != 10 {
		t.Fatalf("requests = %d, want 10: the same-host chain is capped at ten hops", got)
	}
}

// TestScenarioErrorStatus covers US4-4: an error status keeps its documented class and message
// and is not retried.
func TestScenarioErrorStatus(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		header   http.Header
		body     string
		want     errs.Code
		contains string
	}{
		{"not found", http.StatusNotFound, nil, `{"message":"no page 42"}`, errs.NotFound, "no page 42"},
		{"server error", http.StatusInternalServerError, nil, `<html><body><h1>Boom</h1></body></html>`,
			errs.Upstream, "Boom"},
		{"rate limited", http.StatusTooManyRequests, http.Header{"Retry-After": {"7"}},
			`{"message":"slow down"}`, errs.Upstream, "retry after 7"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeInstance(map[string][]reply{
				"/content/1": {{status: tc.status, header: tc.header, body: tc.body}},
			})
			_, err := serve(t, fake).Get(context.Background(), "1")
			if got := errs.CodeOf(err); got != tc.want {
				t.Fatalf("code = %d, want %d (%v)", got, tc.want, err)
			}
			if !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("message %q lacks %q", err, tc.contains)
			}
			if got := fake.count("/content/1"); got != 1 {
				t.Fatalf("requests = %d, want 1: the client never retries", got)
			}
		})
	}
}

// TestScenarioResponseOverCap covers US4-4: a body past maxResponse fails as an upstream error
// naming the cap, instead of being truncated and parsed.
func TestScenarioResponseOverCap(t *testing.T) {
	fake := newFakeInstance(map[string][]reply{
		"/content/1": {{body: `{"id":"1","title":"` + strings.Repeat("a", maxResponse) + `"}`}},
	})

	_, err := serve(t, fake).Get(context.Background(), "1")
	if got := errs.CodeOf(err); got != errs.Upstream {
		t.Fatalf("code = %d, want %d (%v)", got, errs.Upstream, err)
	}
	// One MiB is the documented cap; the literal keeps a raised cap visible.
	if !strings.Contains(err.Error(), "over the 1048576 byte cap") {
		t.Fatalf("message %q does not name the 1 MiB cap", err)
	}
	if got := fake.count("/content/1"); got != 1 {
		t.Fatalf("requests = %d, want 1: an oversized body is not re-fetched", got)
	}
}
