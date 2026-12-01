package cli

import (
	"encoding/json"
	"net/http"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// TestSearchPlainWords covers FR-011: plain words become one escaped CQL text clause.
func TestSearchPlainWords(t *testing.T) {
	c := newCanned(t, fixture(map[string]string{
		"/content/search": listFixture([]string{rowFixture("7", "Guide")}, 0, ""),
	}))
	code, stdout, stderr := run(t, "search", "deploy runbook")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, `id=7 space=DEV title="Guide"`,
		"https://wiki.example.com/spaces/DEV/pages/7/Guide")
	got := c.requests()
	if len(got) != 1 {
		t.Fatalf("requests = %v, want one", got)
	}
	if got[0].path != "/content/search" || got[0].method != http.MethodGet {
		t.Fatalf("request = %v, want GET /content/search", got[0])
	}
	if clause := got[0].query.Get("cql"); clause != `text ~ "deploy runbook"` {
		t.Fatalf("cql = %q, want a text clause", clause)
	}
}

// TestSearchCQLPassthrough covers --cql: the query is sent verbatim.
func TestSearchCQLPassthrough(t *testing.T) {
	query := `type=page and text ~ "deploy"`
	c := newCanned(t, fixture(map[string]string{
		"/content/search": listFixture(nil, 0, ""),
	}))
	code, stdout, stderr := run(t, "search", "--cql", query)
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want nothing for an empty result", stdout)
	}
	if got := c.requests()[0].query.Get("cql"); got != query {
		t.Fatalf("cql = %q, want %q", got, query)
	}
}

// TestSearchLimitAndAll covers the pagination pair on search.
func TestSearchLimitAndAll(t *testing.T) {
	respond := func(w http.ResponseWriter, r *http.Request) {
		start := r.URL.Query().Get("start")
		if start == "0" {
			next := "/rest/api/content/search?start=1&limit=1"
			writeJSON(w, listFixture([]string{rowFixture("7", "Guide")}, 0, next))
			return
		}
		writeJSON(w, listFixture([]string{rowFixture("8", "Runbook")}, 1, ""))
	}
	c := newCanned(t, respond)
	code, stdout, stderr := run(t, "search", "deploy", "--all", "--limit", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, `id=7`, `id=8`)
	if got := len(c.requests()); got != 2 {
		t.Fatalf("requests = %d, want 2 followed links", got)
	}
	if limit := c.requests()[1].query.Get("limit"); limit != "1" {
		t.Fatalf("limit = %q, want 1", limit)
	}
}

// TestSearchJSON covers the JSON shape of the hits: one array, contract fields only.
func TestSearchJSON(t *testing.T) {
	newCanned(t, fixture(map[string]string{
		"/content/search": listFixture([]string{rowFixture("7", "Guide")}, 0, ""),
	}))
	code, stdout, stderr := run(t, "search", "deploy", "--format", "json")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	var hits []map[string]any
	if err := json.Unmarshal([]byte(stdout), &hits); err != nil {
		t.Fatalf("stdout = %q, not a JSON array: %v", stdout, err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %v, want one", hits)
	}
	for field, want := range map[string]any{
		"id": "7", "space": "DEV", "title": "Guide",
		"url": "https://wiki.example.com/spaces/DEV/pages/7/Guide",
	} {
		if hits[0][field] != want {
			t.Fatalf("%s = %v, want %v", field, hits[0][field], want)
		}
	}
}

// TestSearchRequiresQuery covers the missing positional.
func TestSearchRequiresQuery(t *testing.T) {
	newCanned(t, fixture(nil))
	code, _, stderr := run(t, "search")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantContains(t, "stderr", stderr, "arg")
}
