package driver

import (
	"os"
	"strings"
	"testing"
)

// TestWithApplicationName keeps the query surgery inside the query: a re-encoded
// DSN would rewrite the credentials too.
func TestWithApplicationName(t *testing.T) {
	host := appName()
	if !strings.HasPrefix(host, "jmdb~") && host != "jmdb" {
		t.Fatalf("appName() = %q, want jmdb~<host> or jmdb", host)
	}
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"no query", "postgres://u:p@h:5432/db", "postgres://u:p@h:5432/db?application_name=" + host},
		{"keeps others", "postgres://u:p@h/db?sslmode=require",
			"postgres://u:p@h/db?sslmode=require&application_name=" + host},
		{"overrides one", "postgres://u:p@h/db?application_name=evil",
			"postgres://u:p@h/db?application_name=" + host},
		{"overrides all", "postgresql://u:p@h/db?application_name=a&x=1&application_name=b",
			"postgresql://u:p@h/db?x=1&application_name=" + host},
	}
	for _, test := range tests {
		if got := withApplicationName(test.in, host); got != test.want {
			t.Errorf("%s: withApplicationName(%q) = %q, want %q", test.name, test.in, got, test.want)
		}
	}
}

// TestClickHouseClientIdentity pins the handshake product, which is the only way
// ClickHouse learns a client name.
func TestClickHouseClientIdentity(t *testing.T) {
	opts, err := ClickHouseOptions("clickhouse://alice:s3cret@example.com/shop?client_info_product=evil/1", false)
	if err != nil {
		t.Fatalf("ClickHouseOptions: %v", err)
	}
	if len(opts.ClientInfo.Products) != 1 || opts.ClientInfo.Products[0].Name != appName() {
		t.Fatalf("Products = %+v, want only %q", opts.ClientInfo.Products, appName())
	}
	if name := opts.ClientInfo.String(); !strings.HasPrefix(name, appName()+"/") {
		t.Errorf("client name = %q, want it to start with %q", name, appName())
	}
}

// TestPostgresApplicationNameLive proves the server received the name; skipped
// without a live engine, like the other live tests.
func TestPostgresApplicationNameLive(t *testing.T) {
	url := os.Getenv("JMDB_TEST_PG_URL")
	if url == "" {
		t.Skip("JMDB_TEST_PG_URL not set")
	}
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	// The URL asks for its own name; ours must win.
	d, err := Open(url+sep+"application_name=lost", Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	_, rows, err := d.Query("SELECT current_setting('application_name')")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(rows) != 1 || len(rows[0]) != 1 {
		t.Fatalf("rows = %v, want one value", rows)
	}
	if got := rows[0][0]; got != appName() {
		t.Errorf("application_name = %v, want %q", got, appName())
	}
}
