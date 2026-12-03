package driver

import (
	"database/sql"
	"strconv"
	"testing"
)

// engineCase builds one engine without Connect: the pool caps and the driver name
// are observable offline, so these tests need no server.
type engineCase struct {
	name    string
	sqlName string
	build   func(db *sql.DB) Driver
}

var engines = []engineCase{
	{"sqlite", "sqlite", func(db *sql.DB) Driver { return &SQLiteDriver{db: db} }},
	{"postgres", "pgx", func(db *sql.DB) Driver { return &PostgresDriver{db: db} }},
	{"clickhouse", "clickhouse", func(db *sql.DB) Driver { return &ClickHouseDriver{db: db} }},
}

// offlinePool returns an unopened pool: sql.Open stores the DSN and dials on first use.
func offlinePool(t *testing.T, sqlDriver string) *sql.DB {
	t.Helper()
	db, err := sql.Open(sqlDriver, "127.0.0.1:1/unused")
	if err != nil {
		t.Fatalf("sql.Open(%s): %v", sqlDriver, err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return db
}

// engineURLs is the URL shape each engine is resolved from.
var engineURLs = map[string]string{
	"sqlite":     "sqlite:///tmp/limitpool.db",
	"postgres":   "postgresql://user:secret@localhost:5432/db",
	"clickhouse": "clickhouse://localhost:9000/default",
}

func TestEngineResolution(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine.name, func(t *testing.T) {
			if got := engine.build(nil).Name(); got != engine.name {
				t.Errorf("Name() = %q, want %q", got, engine.name)
			}
			if got := Detect(engineURLs[engine.name]); got != engine.name {
				t.Errorf("Detect(%q) = %q, want %q", engineURLs[engine.name], got, engine.name)
			}
		})
	}
}

// TestLimitPoolCaps pins the effective pool per engine. SQLite always ends at one;
// the server engines keep the database/sql defaults for a non-positive limit.
func TestLimitPoolCaps(t *testing.T) {
	for _, engine := range engines {
		for _, maxConns := range []int{-1, 0, 1, 4} {
			t.Run(engine.name+"/"+strconv.Itoa(maxConns), func(t *testing.T) {
				db := offlinePool(t, engine.sqlName)
				limiter, ok := engine.build(db).(poolLimiter)
				if !ok {
					t.Fatalf("%s does not implement poolLimiter", engine.name)
				}
				limiter.limitPool(maxConns)

				// Only the open cap is readable; sql.DB exposes no getter for the idle one.
				want := maxConns
				switch {
				case engine.name == "sqlite":
					want = 1
				case maxConns < 1:
					want = 0 // database/sql default, left untouched
				}
				if got := db.Stats().MaxOpenConnections; got != want {
					t.Fatalf("MaxOpenConnections = %d, want %d", got, want)
				}
			})
		}
	}
}

// TestLimitPoolWithoutPool covers the driver Open can leave unconnected: limitPool has
// nothing to cap and must not panic.
func TestLimitPoolWithoutPool(t *testing.T) {
	for _, engine := range engines {
		limiter, ok := engine.build(nil).(poolLimiter)
		if !ok {
			t.Fatalf("%s does not implement poolLimiter", engine.name)
		}
		limiter.limitPool(4)
	}
}

// TestOpenUnsupportedURLText pins the error text byte for byte: agents match on it.
func TestOpenUnsupportedURLText(t *testing.T) {
	cases := []struct{ url, want string }{
		{"mysql://localhost/db", `unsupported database url: "mysql://localhost/db"`},
		{"mariadb://localhost/db", `unsupported database url: "mariadb://localhost/db"`},
		{"mssql://localhost/db", `unsupported database url: "mssql://localhost/db"`},
		{"sqlserver://localhost/db", `unsupported database url: "sqlserver://localhost/db"`},
		{"duckdb:///tmp/x.duckdb", `unsupported database url: "duckdb:///tmp/x.duckdb"`},
		{"/tmp/x.duckdb", `unsupported database url: "/tmp/x.duckdb"`},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			if got := Detect(tc.url); got != "" {
				t.Fatalf("Detect(%q) = %q, want no driver", tc.url, got)
			}
			for _, limit := range []int{4, 0} {
				d, err := Open(tc.url, Options{MaxConns: limit})
				if d != nil || err == nil {
					t.Fatalf("Open(%q, MaxConns %d) = %v, %v, want nil and an error", tc.url, limit, d, err)
				}
				if err.Error() != tc.want {
					t.Fatalf("Open(%q, MaxConns %d) error = %q, want %q", tc.url, limit, err, tc.want)
				}
			}
			d, err := Open(tc.url, Options{})
			if d != nil || err == nil || err.Error() != tc.want {
				t.Fatalf("Open(%q) = %v, %v, want nil and %q", tc.url, d, err, tc.want)
			}
		})
	}
}
