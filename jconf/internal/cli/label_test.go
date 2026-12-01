package cli

import (
	"encoding/json"
	"net/http"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// labelListFixture is the v1 label answer a page read and both label calls return.
const labelListFixture = `{"results":[{"prefix":"global","name":"ops"},` +
	`{"prefix":"global","name":"runbook"}],"start":0,"limit":25,"size":2}`

// labelsServer serves page 1 and both label calls.
func labelsServer(t *testing.T) *canned {
	t.Helper()
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/content/1" && r.Method == http.MethodGet:
			writeJSON(w, pageFixture("1", "Runbook", storageBody))
		case r.URL.Path == "/rest/api/content/1/label":
			writeJSON(w, labelListFixture)
		default:
			failJSON(w, http.StatusNotFound, "no such page")
		}
	})
}

// TestLabelList covers FR-029: one name per line, and the same list as JSON.
func TestLabelList(t *testing.T) {
	labelsServer(t)
	code, stdout, stderr := run(t, "label", "list", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if stdout != "ops\nrunbook\n" {
		t.Fatalf("stdout = %q, want one name per line", stdout)
	}

	code, stdout, stderr = run(t, "label", "list", "1", "--format", "json")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout = %q, not a JSON array: %v", stdout, err)
	}
	if len(got) != 2 || got[0]["name"] != "ops" || got[0]["prefix"] != "global" {
		t.Fatalf("json = %v, want name and prefix per label", got)
	}
}

// TestLabelListEmpty covers the documented empty answer: nothing printed, exit 0.
func TestLabelListEmpty(t *testing.T) {
	newCanned(t, fixture(map[string]string{
		"/content/1":       pageFixture("1", "Runbook", storageBody),
		"/content/1/label": `{"results":[],"start":0,"limit":25,"size":0}`,
	}))
	code, stdout, stderr := run(t, "label", "list", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want nothing for a page without labels", stdout)
	}
}

// TestLabelAdd covers FR-029: the POST carries one global label and the answer is the new list.
func TestLabelAdd(t *testing.T) {
	c := labelsServer(t)
	code, stdout, stderr := run(t, "label", "add", "1", "ops")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if stdout != "ops\nrunbook\n" {
		t.Fatalf("stdout = %q, want the resulting list", stdout)
	}
	var labels []map[string]any
	if err := json.Unmarshal(oneWrite(t, c, http.MethodPost).body, &labels); err != nil {
		t.Fatalf("POST body is not a JSON array: %v", err)
	}
	if len(labels) != 1 || labels[0]["name"] != "ops" || labels[0]["prefix"] != "global" {
		t.Fatalf("POST body = %v, want one global label", labels)
	}
}

// TestLabelAddTitleLookup covers the other reference form: the label is the only positional.
func TestLabelAddTitleLookup(t *testing.T) {
	newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/content" && r.Method == http.MethodGet:
			writeJSON(w, listFixture([]string{pageFixture("1", "Runbook", storageBody)}, 0, ""))
		default:
			writeJSON(w, labelListFixture)
		}
	})
	code, stdout, stderr := run(t, "label", "add", "--space", "DEV", "--title", "Runbook", "ops")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "ops")
}

// TestLabelAddDryRun covers D9: the POST is printed and nothing is sent.
func TestLabelAddDryRun(t *testing.T) {
	c := labelsServer(t)
	code, stdout, stderr := run(t, "label", "add", "1", "ops", "--dry-run")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "POST /rest/api/content/1/label", `"name":"ops"`)
	if got := writes(c, http.MethodPost); len(got) != 0 {
		t.Fatalf("POST requests = %v, want none", got)
	}
}

// TestLabelAddNeedsName covers the argument rule: a reference alone names no label.
func TestLabelAddNeedsName(t *testing.T) {
	c := labelsServer(t)
	code, stdout, stderr := run(t, "label", "add", "1")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	if got := c.requests(); len(got) != 0 {
		t.Fatalf("requests = %v, want none", got)
	}
}
