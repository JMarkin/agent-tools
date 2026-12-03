package cli

import (
	"slices"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

// TestFindColumnMatchNeedsAName pins an empty column cell as "no column": an
// engine reporting a table without columns must never answer a --columns search.
func TestFindColumnMatchNeedsAName(t *testing.T) {
	objects := []driver.Object{
		{Kind: "table", Schema: "public", Object: "audit_log"},
		{Kind: "table", Schema: "public", Object: "users", Column: "user_id", Type: "integer"},
	}
	rows := matchObjects(objects, findQuery{columns: true})
	want := [][]any{{"column", "public", "users", "user_id", "integer"}}
	if len(rows) != len(want) {
		t.Fatalf("rows = %v, want %v", rows, want)
	}
	for i := range want {
		if !slices.Equal(rows[i], want[i]) {
			t.Fatalf("row %d = %v, want %v", i, rows[i], want[i])
		}
	}
}
