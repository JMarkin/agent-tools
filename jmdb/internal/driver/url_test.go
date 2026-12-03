package driver_test

import (
	"net/url"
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

// TestSQLiteReadOnlyDSN pins the URI a protected connection opens: mode=ro is a
// file-open flag, so no PRAGMA can lift it.
func TestSQLiteReadOnlyDSN(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"sqlite:///home/u/db.sqlite", "file:/home/u/db.sqlite?mode=ro"},
		{"db.sqlite", "file:db.sqlite?mode=ro"},
		{"sqlite:///tmp/a b.db", "file:/tmp/a%20b.db?mode=ro"},
		{`/tmp/q?.db`, "file:/tmp/q%3F.db?mode=ro"},
		{"sqlite:///tmp/h#.db", "file:/tmp/h%23.db?mode=ro"},
		{"sqlite:///tmp/база.db", "file:/tmp/%D0%B1%D0%B0%D0%B7%D0%B0.db?mode=ro"},
		{"sqlite:///C:/dir/db.sqlite", "file:///C:/dir/db.sqlite?mode=ro"},
		{"sqlite://a?b.db", "file:a%3Fb.db?mode=ro"},
	}
	for _, test := range tests {
		if got := driver.SQLiteReadOnlyDSN(test.url); got != test.want {
			t.Errorf("SQLiteReadOnlyDSN(%q) = %q, want %q", test.url, got, test.want)
		}
	}
}

// A writable connection keeps the plain path it opens today, unescaped.
func TestSQLiteWritablePathUnchanged(t *testing.T) {
	if got, want := driver.SQLitePath("sqlite:///tmp/a b?c#d.db"), "/tmp/a b?c#d.db"; got != want {
		t.Errorf("SQLitePath = %q, want %q", got, want)
	}
}

// TestSQLiteReadOnlyDSNKeepsQuery proves a driver parameter survives the rewrite and
// that the policy wins over a mode=rw the URL asked for.
func TestSQLiteReadOnlyDSNKeepsQuery(t *testing.T) {
	dsn := driver.SQLiteReadOnlyDSN("sqlite:///tmp/db.sqlite?_pragma=busy_timeout(5000)&mode=rw")
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parsed %q is not a URI: %v", dsn, err)
	}
	if parsed.Scheme != "file" || parsed.Path != "/tmp/db.sqlite" {
		t.Errorf("scheme = %q, path = %q, want file and /tmp/db.sqlite", parsed.Scheme, parsed.Path)
	}
	query := parsed.Query()
	if modes := query["mode"]; len(modes) != 1 || modes[0] != "ro" {
		t.Errorf("mode = %v, want exactly [ro]", modes)
	}
	if got := query.Get("_pragma"); got != "busy_timeout(5000)" {
		t.Errorf("_pragma = %q, want busy_timeout(5000)", got)
	}
}

// TestClickHouseReadOnlySetting pins the only guard the Go driver can offer: the
// server setting sent at handshake.
func TestClickHouseReadOnlySetting(t *testing.T) {
	const raw = "clickhouse://alice:s3cret@example.com/shop"
	opts, err := driver.ClickHouseOptions(raw, true)
	if err != nil {
		t.Fatalf("ClickHouseOptions: %v", err)
	}
	if got := opts.Settings["readonly"]; got != "1" {
		t.Errorf("Settings[readonly] = %v, want \"1\"", got)
	}

	opts, err = driver.ClickHouseOptions(raw, false)
	if err != nil {
		t.Fatalf("ClickHouseOptions: %v", err)
	}
	if value, ok := opts.Settings["readonly"]; ok {
		t.Errorf("Settings[readonly] = %v on a writable connection, want the key absent", value)
	}
}
