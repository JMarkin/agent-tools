package driver

import "testing"

// TestSQLiteRowCountStatement pins the exact text sent, embedded quotes included.
func TestSQLiteRowCountStatement(t *testing.T) {
	for _, table := range []struct{ name, want string }{
		{"plain", `SELECT COUNT(*) FROM "plain"`},
		{"has space", `SELECT COUNT(*) FROM "has space"`},
		{"select", `SELECT COUNT(*) FROM "select"`},
		{`has"quote`, `SELECT COUNT(*) FROM "has""quote"`},
	} {
		d := &SQLiteDriver{}
		if got := d.rowCountSQL(table.name); got != table.want {
			t.Errorf("rowCountSQL(%q) = %q, want %q", table.name, got, table.want)
		}
	}
}
