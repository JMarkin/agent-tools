package cli

import (
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
)

// preflightDriver answers the two probes preflight sends and records every statement, so a
// refusal can be proven to cost the server nothing but the probe.
func preflightDriver(version string, extensions ...string) *fakeDriver {
	rows := make([][]any, len(extensions))
	for i, ext := range extensions {
		rows[i] = []any{ext}
	}
	return &fakeDriver{name: "postgres", probes: map[string][][]any{
		"SHOW server_version_num":          {{version}},
		"SELECT extname FROM pg_extension": rows,
	}}
}

// TestPreflightRefusesVersionFloor pins the version refusal: both versions named, a usage
// exit, and not one byte of recipe SQL sent.
func TestPreflightRefusesVersionFloor(t *testing.T) {
	d := preflightDriver("110009")
	r := recipe{Name: "pg_index_progress", Engines: []string{"postgres"}, MinVersion: 999999, SQL: "SELECT 1 AS one"}

	err := preflight(r, d)
	if got := dberr.Code(err); got != dberr.CodeUsage {
		t.Fatalf("code = %d (%v), want %d", got, err, dberr.CodeUsage)
	}
	for _, want := range []string{"recipe pg_index_progress", "PostgreSQL 99.99 or newer", "server is 11.9"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to contain %q", err, want)
		}
	}
	if hasCall(d.calls, "Query:SELECT") {
		t.Errorf("calls = %v, want only the version probe", d.calls)
	}
}

// TestPreflightRefusesMissingExtension pins the extension refusal and its remedy.
func TestPreflightRefusesMissingExtension(t *testing.T) {
	d := preflightDriver("160000", "plpgsql")
	r := recipe{Name: "pg_index_bloat", Engines: []string{"postgres"}, Requires: []string{"pgstattuple"}, SQL: "SELECT 1 AS one"}

	err := preflight(r, d)
	if got := dberr.Code(err); got != dberr.CodeUsage {
		t.Fatalf("code = %d (%v), want %d", got, err, dberr.CodeUsage)
	}
	want := "recipe pg_index_bloat requires extension pgstattuple (not installed); CREATE EXTENSION pgstattuple;"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want it to contain %q", err, want)
	}
	if hasCall(d.calls, "Query:SELECT 1 AS one") {
		t.Errorf("calls = %v, want no recipe SQL", d.calls)
	}
}

// TestPreflightAllowsSatisfiedRecipe pins that a met floor and an installed extension send
// nothing beyond the two probes.
func TestPreflightAllowsSatisfiedRecipe(t *testing.T) {
	d := preflightDriver("120000", "plpgsql", "pgstattuple")
	r := recipe{Name: "pg_index_bloat", Engines: []string{"postgres"}, MinVersion: 120000, Requires: []string{"pgstattuple"}}

	if err := preflight(r, d); err != nil {
		t.Fatalf("preflight = %v, want nil", err)
	}
	if len(d.calls) != 2 {
		t.Errorf("calls = %v, want exactly the two probes", d.calls)
	}
}

// TestVersionText pins the server_version_num reading: 10 and up spend the second field on
// the minor version, so 110009 is 11.9 rather than 11.0.9.
func TestVersionText(t *testing.T) {
	for _, test := range []struct {
		num  int
		want string
	}{
		{90600, "9.6"},
		{90601, "9.6.1"},
		{100000, "10"},
		{110009, "11.9"},
		{120000, "12"},
		{160003, "16.3"},
		{999999, "99.99"},
	} {
		if got := versionText(test.num); got != test.want {
			t.Errorf("versionText(%d) = %q, want %q", test.num, got, test.want)
		}
	}
}
