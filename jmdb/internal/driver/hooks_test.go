package driver_test

import (
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

// TestTypeClass pins the substring rule, so POINT and
// BIGINT stay numeric and DATE/TIME types never fall into the numeric branch.
func TestTypeClass(t *testing.T) {
	for _, test := range []struct{ typ, want string }{
		{"INTEGER", driver.ClassNumeric},
		{"BIGINT", driver.ClassNumeric},
		{"REAL", driver.ClassNumeric},
		{"FLOAT", driver.ClassNumeric},
		{"DOUBLE", driver.ClassNumeric},
		{"NUMERIC", driver.ClassNumeric},
		{"DECIMAL(10, 2)", driver.ClassNumeric},
		{"POINT", driver.ClassNumeric},
		{"BOOLEAN", driver.ClassBool},
		{"BOOL", driver.ClassBool},
		{"DATE", driver.ClassTemporal},
		{"DATETIME", driver.ClassTemporal},
		{"TIMESTAMP", driver.ClassTemporal},
		{"TEXT", driver.ClassText},
		{"VARCHAR(20)", driver.ClassText},
		{"BLOB", driver.ClassText},
		{"", driver.ClassText},
	} {
		if got := driver.TypeClass(test.typ); got != test.want {
			t.Errorf("TypeClass(%q) = %q, want %q", test.typ, got, test.want)
		}
	}
}

func TestSQLiteHooks(t *testing.T) {
	d := &driver.SQLiteDriver{}
	for _, test := range []struct{ ident, want string }{
		{"users", `"users"`},
		{`we"ird`, `"we""ird"`},
	} {
		if got := d.Quote(test.ident); got != test.want {
			t.Errorf("Quote(%q) = %q, want %q", test.ident, got, test.want)
		}
	}
	if got := d.TypeClass("REAL"); got != driver.ClassNumeric {
		t.Errorf("SQLiteDriver.TypeClass(REAL) = %q, want %q", got, driver.ClassNumeric)
	}
}
