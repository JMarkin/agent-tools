package driver_test

import (
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

// TestDetectConnectionTargets is the table from specs/shared-bugs/contracts/
// connection-targets.md: an explicit scheme:// decides the target, everything else is a
// SQLite path, and drive-letter rows are pure string logic so they run on every platform.
func TestDetectConnectionTargets(t *testing.T) {
	for _, test := range []struct {
		target string
		want   string
	}{
		{target: "sqlite:relative.db", want: "sqlite"},
		{target: "relative.db", want: "sqlite"},
		{target: "./x.db", want: "sqlite"},
		{target: "/abs/x.db", want: "sqlite"},
		{target: "file:x.db", want: "sqlite"},
		{target: "file:/abs/x.db", want: "sqlite"},
		{target: "file:///abs/x.db", want: "sqlite"},
		{target: `C:\path\x.db`, want: "sqlite"},
		{target: "C:/path/x.db", want: "sqlite"},
		{target: "c:x.db", want: "sqlite"},
		{target: "sqlite:///abs/x.db", want: "sqlite"},
		{target: "postgres://user@host/db", want: "postgres"},
		{target: "postgresql://user@host/db", want: "postgres"},
		{target: "clickhouse://host:9000/db", want: "clickhouse"},
		{target: "mysql://host/db", want: ""},
		{target: "mssql://host/db", want: ""},
		{target: "anythingelse://host/db", want: ""},
		{target: "redis://localhost:6379/0", want: ""},
		{target: "s3://bucket/key.db", want: ""},
	} {
		t.Run(test.target, func(t *testing.T) {
			if got := driver.Detect(test.target); got != test.want {
				t.Errorf("Detect(%q) = %q, want %q", test.target, got, test.want)
			}
		})
	}
}

// TestOpenUnknownScheme pins that the rejection names the scheme, never the credential.
func TestOpenUnknownScheme(t *testing.T) {
	d, err := driver.Open("anythingelse://user:s3cr3t@host/db", driver.Options{})
	if err == nil {
		_ = d.Close()
		t.Fatal("Open returned no error")
	}
	if !strings.Contains(err.Error(), "unsupported database url") {
		t.Errorf("error = %v, want the existing unsupported-scheme error", err)
	}
	if !strings.Contains(err.Error(), "anythingelse") {
		t.Errorf("error = %v, want it to name the scheme", err)
	}
	if strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("error = %v, must not carry the password", err)
	}
}
