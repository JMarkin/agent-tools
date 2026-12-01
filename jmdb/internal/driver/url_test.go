package driver_test

import (
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

func TestSQLitePath(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"sqlite:///home/u/db.sqlite", "/home/u/db.sqlite"},
		{"sqlite://rel/db.sqlite", "rel/db.sqlite"},
		{"db.sqlite", "db.sqlite"},
		{":memory:", ":memory:"},
		{"sqlite:///C:/dir/db.sqlite", "C:/dir/db.sqlite"},
		{"sqlite://C:/dir/db.sqlite", "C:/dir/db.sqlite"},
		{`C:\dir\db.sqlite`, `C:\dir\db.sqlite`},
		{`sqlite:///C:\dir\db.sqlite`, `C:\dir\db.sqlite`},
		{"sqlite:///c:/db.sqlite", "c:/db.sqlite"},
		{"sqlite:///tmp/notadrive/db", "/tmp/notadrive/db"},
	}
	for _, test := range tests {
		if got := driver.SQLitePath(test.url); got != test.want {
			t.Errorf("SQLitePath(%q) = %q, want %q", test.url, got, test.want)
		}
	}
}
