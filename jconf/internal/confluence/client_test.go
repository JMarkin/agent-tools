package confluence

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// testClient builds a client against srv; the target name avoids the env token override.
func testClient(t *testing.T, rawURL string, opts Options) *Client {
	t.Helper()
	target := &config.Target{Name: "unit", URL: rawURL, Token: "s3cr3t"}
	client, err := New(target, opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

func TestNewRejectsBadTargets(t *testing.T) {
	cases := []struct {
		name   string
		target *config.Target
	}{
		{"no token", &config.Target{Name: "unit", URL: "https://wiki.example.com"}},
		{"bad url", &config.Target{Name: "unit", URL: "://nope", Token: "x"}},
		{"not http", &config.Target{Name: "unit", URL: "ftp://wiki.example.com", Token: "x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(tc.target, Options{})
			if got := errs.CodeOf(err); got != errs.Config {
				t.Fatalf("New code = %d, want %d (%v)", got, errs.Config, err)
			}
			var typed *errs.Error
			if !errors.As(err, &typed) {
				t.Fatalf("New error is not *errs.Error: %T", err)
			}
		})
	}
}

func TestRequestShape(t *testing.T) {
	cases := []struct {
		name     string
		suffix   string
		wantPath string
	}{
		{"origin", "", "/rest/api/content/1"},
		{"context path", "/wiki", "/wiki/rest/api/content/1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got http.Header
			var gotPath, gotExpand string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, gotPath = r.Header.Clone(), r.URL.Path
				gotExpand = r.URL.Query().Get("expand")
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"1"}`))
			}))
			defer srv.Close()

			client := testClient(t, srv.URL+tc.suffix, Options{})
			raw, err := client.Do(context.Background(), http.MethodGet, "/content/1",
				url.Values{"expand": {"version"}}, nil)
			if err != nil {
				t.Fatalf("Do: %v", err)
			}
			if string(raw) != `{"id":"1"}` {
				t.Fatalf("body = %q", raw)
			}
			if client.authHeader() != "Bearer s3cr3t" {
				t.Fatalf("authHeader = %q", client.authHeader())
			}
			assertHeaders(t, got)
			if gotPath != tc.wantPath || gotExpand != "version" {
				t.Fatalf("path = %q, expand = %q, want %q/version", gotPath, gotExpand, tc.wantPath)
			}
		})
	}
}

func TestAuthHeader(t *testing.T) {
	client := testClient(t, "https://wiki.example.com", Options{})
	if got := client.authHeader(); got != "Bearer s3cr3t" {
		t.Fatalf("authHeader = %q, want Bearer s3cr3t", got)
	}
}

// assertHeaders checks the headers every call must carry.
func assertHeaders(t *testing.T, got http.Header) {
	t.Helper()
	if got.Get("Authorization") != "Bearer s3cr3t" {
		t.Fatalf("Authorization = %q", got.Get("Authorization"))
	}
	if got.Get("Accept") != "application/json" {
		t.Fatalf("Accept = %q", got.Get("Accept"))
	}
	if got.Get("User-Agent") != "jconf" {
		t.Fatalf("User-Agent = %q", got.Get("User-Agent"))
	}
}

func TestStatusMapping(t *testing.T) {
	cases := []struct {
		name     string
		method   string
		status   int
		header   map[string]string
		body     string
		want     errs.Code
		contains string
	}{
		{"400", http.MethodGet, 400, nil, `{"message":"space key is missing"}`, errs.Upstream, "space key is missing"},
		{"401", http.MethodGet, 401, nil, `{"message":"token rejected"}`, errs.Auth, "token rejected"},
		{"403", http.MethodGet, 403, nil, `{"message":"no permission"}`, errs.Auth, "no permission"},
		{"404", http.MethodGet, 404, nil, `{"message":"no page"}`, errs.NotFound, "no page"},
		{"409 create", http.MethodPost, 409, nil, `{"message":"title already exists"}`, errs.Upstream, "title already exists"},
		{"409 update", http.MethodPut, 409, nil, `{"message":"sent 4, server has 6"}`, errs.Conflict, "version conflict: sent 4, server has 6"},
		{"409 unparsed", http.MethodPut, 409, nil, `{"message":"conflict"}`, errs.Conflict, "conflict"},
		{"429", http.MethodGet, 429, map[string]string{"Retry-After": "7"}, `{"message":"slow down"}`, errs.Upstream, "retry after 7"},
		{"500", http.MethodGet, 500, nil, "<html><body><h1>Boom</h1></body></html>", errs.Upstream, "Boom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(statusHandler(tc.status, tc.header, tc.body))
			defer srv.Close()

			_, err := testClient(t, srv.URL, Options{}).Do(context.Background(), tc.method, "/content/1", nil, nil)
			if got := errs.CodeOf(err); got != tc.want {
				t.Fatalf("code = %d, want %d (%v)", got, tc.want, err)
			}
			if !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("message %q lacks %q", err, tc.contains)
			}
		})
	}
}

// statusHandler always answers with the given status, headers and body.
func statusHandler(status int, header map[string]string, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for key, value := range header {
			w.Header().Set(key, value)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestNonJSONSuccessIsBounded(t *testing.T) {
	body := "<html><body><p>" + strings.Repeat("noise &amp; more ", 200) + "</p></body></html>"
	srv := httptest.NewServer(statusHandler(200, map[string]string{"Content-Type": "text/html"}, body))
	defer srv.Close()

	_, err := testClient(t, srv.URL, Options{}).Do(context.Background(), http.MethodGet, "/content/1", nil, nil)
	if got := errs.CodeOf(err); got != errs.Upstream {
		t.Fatalf("code = %d, want %d", got, errs.Upstream)
	}
	quoted := err.Error()
	if strings.ContainsAny(quoted, "<>") {
		t.Fatalf("excerpt still has markup: %q", quoted)
	}
	if len(quoted) > 500 {
		t.Fatalf("excerpt not bounded: %d bytes", len(quoted))
	}
	if !strings.Contains(quoted, "noise") {
		t.Fatalf("excerpt lost the text: %q", quoted)
	}
}

func TestResponseOverCap(t *testing.T) {
	srv := httptest.NewServer(statusHandler(200, map[string]string{"Content-Type": "application/json"},
		strings.Repeat("a", maxResponse+16)))
	defer srv.Close()

	_, err := testClient(t, srv.URL, Options{}).Do(context.Background(), http.MethodGet, "/content/1", nil, nil)
	if got := errs.CodeOf(err); got != errs.Upstream {
		t.Fatalf("code = %d, want %d", got, errs.Upstream)
	}
	if !strings.Contains(err.Error(), "cap") {
		t.Fatalf("message does not name the cap: %q", err)
	}
}

func TestTimeoutIsUpstream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	_, err := testClient(t, srv.URL, Options{Timeout: 50 * time.Millisecond}).
		Do(context.Background(), http.MethodGet, "/content/1", nil, nil)
	if got := errs.CodeOf(err); got != errs.Upstream {
		t.Fatalf("code = %d, want %d (%v)", got, errs.Upstream, err)
	}
}

func TestRedirectContext(t *testing.T) {
	for _, location := range []string{"/wiki/ok", "/wiki2/other", "/other", "/wiki/%2e%2e/other", "/wiki/a%2Fb"} {
		t.Run(location, func(t *testing.T) {
			var followed atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/wiki/rest/api/content/1" {
					http.Redirect(w, r, location, http.StatusFound)
					return
				}
				followed.Store(true)
			}))
			t.Cleanup(srv.Close)
			_, err := testClient(t, srv.URL+"/wiki", Options{}).Do(t.Context(), http.MethodGet, "/content/1", nil, nil)
			want := location == "/wiki/ok"
			if followed.Load() != want || (err == nil) != want {
				t.Fatalf("followed = %t, want %t: %v", followed.Load(), want, err)
			}
		})
	}
}

func TestOffHostRedirectNotFollowed(t *testing.T) {
	var hits int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer elsewhere.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/stolen", http.StatusFound)
	}))
	defer srv.Close()

	_, err := testClient(t, srv.URL, Options{}).Do(context.Background(), http.MethodGet, "/content/1", nil, nil)
	if got := errs.CodeOf(err); got != errs.Upstream {
		t.Fatalf("code = %d, want %d", got, errs.Upstream)
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Fatalf("off-host redirect followed %d times", got)
	}
}

func TestDryRunSendsNothing(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	client := testClient(t, srv.URL, Options{DryRun: true})
	if !client.DryRunEnabled() {
		t.Fatal("DryRunEnabled = false, want true")
	}
	dry, err := client.DoDry(context.Background(), http.MethodPost, "/content",
		url.Values{"status": {"current"}}, map[string]string{"type": "page"})
	if err != nil {
		t.Fatalf("DoDry: %v", err)
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Fatalf("dry run sent %d requests", got)
	}
	if dry.Method != http.MethodPost {
		t.Fatalf("method = %q", dry.Method)
	}
	if dry.Path != "/rest/api/content?status=current" {
		t.Fatalf("path = %q", dry.Path)
	}
	if string(dry.Body) != `{"type":"page"}` {
		t.Fatalf("body = %q", dry.Body)
	}
}

func TestPageWireFlattening(t *testing.T) {
	var page Page
	raw := `{"id":"42","title":"Runbook","space":{"key":"DEV"},
		"version":{"number":7,"when":"2024-05-01T10:00:00.000Z"},
		"ancestors":[{"id":"1"},{"id":"2"},{"id":"3"}],
		"body":{"storage":{"value":"<p>hi</p>"}},
		"metadata":{"labels":{"results":[{"prefix":"global","name":"runbook"}]}},
		"_links":{"base":"https://wiki.example.com/wiki","webui":"/spaces/DEV/pages/42/Runbook"}}`
	if err := json.Unmarshal([]byte(raw), &page); err != nil {
		t.Fatalf("decode page: %v", err)
	}
	want := Page{
		hasStorage: true,
		ID:         "42", Title: "Runbook", Space: "DEV", Parent: "3", Version: 7,
		Updated: time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC),
		URL:     "https://wiki.example.com/wiki/spaces/DEV/pages/42/Runbook",
		Body:    "<p>hi</p>", Labels: []Label{{Name: "runbook", Prefix: "global"}},
	}
	if !reflect.DeepEqual(page, want) {
		t.Fatalf("page = %+v, want %+v", page, want)
	}
}

func TestCommentWireFlattening(t *testing.T) {
	var comment Comment
	raw := `{"id":"9","container":{"id":"42","type":"page"},
		"ancestors":[{"id":"8","type":"comment"}],
		"history":{"createdBy":{"displayName":"Ann"},"createdDate":"2024-05-02T11:00:00.000Z"},
		"body":{"storage":{"value":"<p>body</p>"}},
		"extensions":{"location":"inline","resolution":{"status":"open"},
			"inlineProperties":{"originalSelection":"anchor","matchCount":2,"matchIndex":1}}}`
	if err := json.Unmarshal([]byte(raw), &comment); err != nil {
		t.Fatalf("decode comment: %v", err)
	}
	want := Comment{
		ID: "9", PageID: "42", Author: "Ann", ParentID: "8",
		Created:  time.Date(2024, 5, 2, 11, 0, 0, 0, time.UTC),
		Body:     "<p>body</p>",
		Inline:   true,
		Resolved: "open",
		Anchor:   "anchor", MatchCount: 2, MatchIndex: 1,
	}
	if !reflect.DeepEqual(comment, want) {
		t.Fatalf("comment = %+v, want %+v", comment, want)
	}
}

func TestAttachmentWireFlattening(t *testing.T) {
	var attachment Attachment
	raw := `{"id":"5","container":{"id":"42"},"title":"runbook.pdf",
		"extensions":{"fileSize":2048,"mediaType":"application/pdf"},
		"version":{"number":3},"_links":{"download":"/download/attachments/42/runbook.pdf"}}`
	if err := json.Unmarshal([]byte(raw), &attachment); err != nil {
		t.Fatalf("decode attachment: %v", err)
	}
	want := Attachment{
		ID: "5", PageID: "42", Name: "runbook.pdf", MediaType: "application/pdf",
		Size: 2048, Version: 3, Download: "/download/attachments/42/runbook.pdf",
	}
	if attachment != want {
		t.Fatalf("attachment = %+v, want %+v", attachment, want)
	}
}

// TestRedirectOriginComparison covers FR-015: the credential survives a redirect
// that stays on the origin, under host-case folding and default-port notation.
func TestRedirectOriginComparison(t *testing.T) {
	cases := []struct {
		name string
		from string
		to   string
		keep bool
	}{
		{"same origin", "https://wiki.example.com/a", "https://wiki.example.com/b", true},
		{"case-only host", "https://wiki.example.com/a", "https://Wiki.Example.COM/b", true},
		{"explicit 443 on https", "https://wiki.example.com/a", "https://wiki.example.com:443/b", true},
		{"explicit 80 on http", "http://wiki.example.com/a", "http://wiki.example.com:80/b", true},
		{"port change", "https://wiki.example.com/a", "https://wiki.example.com:8443/b", false},
		{"scheme downgrade", "https://wiki.example.com/a", "http://wiki.example.com/b", false},
		{"other 443 host", "https://wiki.example.com/a", "https://evil.example.com:443/b", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			from := requestTo(t, tc.from)
			site := &url.URL{Scheme: from.URL.Scheme, Host: from.URL.Host}
			err := redirectPolicy(site)(requestTo(t, tc.to), []*http.Request{from})
			if kept := err == nil; kept != tc.keep {
				t.Fatalf("credential kept = %v, want %v (%v)", kept, tc.keep, err)
			}
		})
	}
}

// requestTo builds the request a redirect hop would send.
func requestTo(t *testing.T, raw string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, raw, http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest(%q): %v", raw, err)
	}
	return req
}

// TestRedirectAcrossOriginsDropsTheCredential covers AC-06 end to end: two fake
// instances, and only the first ever sees the bearer token.
func TestRedirectAcrossOriginsDropsTheCredential(t *testing.T) {
	var stolen []string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stolen = append(stolen, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer elsewhere.Close()
	var first []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first = append(first, r.Header.Get("Authorization"))
		http.Redirect(w, r, elsewhere.URL+"/stolen", http.StatusFound)
	}))
	defer srv.Close()

	_, err := testClient(t, srv.URL, Options{}).Do(context.Background(), http.MethodGet, "/content/1", nil, nil)
	if errs.CodeOf(err) != errs.Upstream {
		t.Fatalf("code = %d, want %d (%v)", errs.CodeOf(err), errs.Upstream, err)
	}
	if !strings.Contains(err.Error(), "redirect not followed") {
		t.Fatalf("error %q does not name the refused redirect", err)
	}
	if len(first) != 1 || first[0] != "Bearer s3cr3t" {
		t.Fatalf("first hop headers = %v, want the credential", first)
	}
	if len(stolen) != 0 {
		t.Fatalf("off-origin instance saw headers = %v, want none", stolen)
	}
}

func TestRemoteStatus(t *testing.T) {
	for _, status := range []int{401, 403, 404, 409, 429, 500, 502, 503} {
		c, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"failure"}`))
		})
		_, err := c.Get(t.Context(), "123")
		if got := HTTPStatus(err); got != status {
			t.Errorf("status %d became %d", status, got)
		}
	}
	c, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxResponse+1)))
	})
	_, err := c.Probe(t.Context(), "123", "", "")
	if HTTPStatus(err) != 0 || errs.CodeOf(err) != errs.Upstream {
		t.Fatalf("oversize probe: %v", err)
	}
}
