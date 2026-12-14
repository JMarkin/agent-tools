package driver

import (
	"path/filepath"
	"strings"
	"testing"
)

func offlineOperations(d Driver) map[string]func() error {
	return map[string]func() error{
		"Tables":      func() error { _, err := d.Tables(); return err },
		"Catalog":     func() error { _, err := d.Catalog(); return err },
		"Columns":     func() error { _, err := d.Columns("items"); return err },
		"Indexes":     func() error { _, err := d.Indexes("items"); return err },
		"ForeignKeys": func() error { _, err := d.ForeignKeys("items"); return err },
		"RowCount":    func() error { _, err := d.RowCount("items"); return err },
		"Query":       func() error { _, _, err := d.Query("SELECT 1"); return err },
		"Exec":        func() error { _, err := d.Exec("UPDATE items SET n = 1"); return err },
		"Sample":      func() error { _, _, err := d.Sample("items", 1); return err },
		"Explain":     func() error { _, err := d.Explain("SELECT 1"); return err },
	}
}

func TestOfflineDisconnectedAndClosed(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine.name, func(t *testing.T) {
			d := engine.build(nil)
			offlineCheckOperations(t, d, "not connected")
			if err := d.Close(); err != nil {
				t.Fatalf("unconnected Close: %v", err)
			}
			db := offlineDB(t)
			d = engine.build(db)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			offlineCheckOperations(t, d, "database is closed")
			if err := d.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if err := d.Close(); err != nil {
				t.Fatalf("second Close: %v", err)
			}
			offlineCheckOperations(t, d, "not connected")
		})
	}
}

func offlineCheckOperations(t *testing.T, d Driver, want string) {
	t.Helper()
	for name, run := range offlineOperations(d) {
		err := run()
		if d.Name() == "clickhouse" && name == "ForeignKeys" {
			if err != nil {
				t.Errorf("ForeignKeys: %v", err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
}

func TestOfflineConnectValidation(t *testing.T) {
	cases := []struct {
		d         Driver
		url, want string
	}{
		{&PostgresDriver{}, "postgresql://%", "connect postgres"},
		{&ClickHouseDriver{}, "https://localhost/default", "unsupported scheme"},
		{&SQLiteDriver{}, filepath.Join(t.TempDir(), "missing", "db.sqlite"), "enable sqlite foreign keys"},
	}
	for _, tc := range cases {
		t.Run(tc.d.Name(), func(t *testing.T) {
			err := tc.d.Connect(tc.url)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Connect: %v, want %q", err, tc.want)
			}
			if err := tc.d.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
