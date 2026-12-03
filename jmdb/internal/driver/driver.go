// Package driver defines the database driver contract, registry and URL detection.
package driver

import (
	"database/sql"
	"fmt"
	"strings"
)

// ColumnInfo describes one table column; FK is "users.id"-shaped and empty when absent.
type ColumnInfo struct {
	Name string
	Type string
	IsPK bool
	FK   string
}

// IndexInfo describes one index; String renders "name(UNIQUE a, b)".
type IndexInfo struct {
	Name    string
	Columns []string
	Unique  bool
}

func (i IndexInfo) String() string {
	prefix := ""
	if i.Unique {
		prefix = "UNIQUE "
	}
	return fmt.Sprintf("%s(%s%s)", i.Name, prefix, strings.Join(i.Columns, ", "))
}

// FKInfo describes one foreign key; String renders "col->ref_table.ref_column".
type FKInfo struct {
	Column    string
	RefTable  string
	RefColumn string
}

func (f FKInfo) String() string {
	return f.Column + "->" + f.RefTable + "." + f.RefColumn
}

// Object is one catalog row: an object row when Column is empty, else one of its columns.
// Kind is "table" or "view", taken from the catalog rather than guessed from the name.
type Object struct {
	Schema string
	Object string
	Kind   string
	Column string
	Type   string
}

// Driver is one connected database. Implementations are not safe for concurrent use.
type Driver interface {
	Name() string
	Connect(url string) error
	Close() error
	Tables() ([]string, error)
	Columns(table string) ([]ColumnInfo, error)
	Catalog() ([]Object, error)
	Indexes(table string) ([]IndexInfo, error)
	ForeignKeys(table string) ([]FKInfo, error)
	RowCount(table string) (int64, error)
	Query(query string) (columns []string, rows [][]any, err error)
	Exec(query string) (affected int64, err error)
	Sample(table string, n int) (columns []string, rows [][]any, err error)
	Explain(query string) ([]string, error)
	Quote(ident string) string
	TypeClass(typ string) string
}

// registry maps a Detect result to its constructor.
var registry = map[string]func() Driver{
	"sqlite":     func() Driver { return &SQLiteDriver{} },
	"postgres":   func() Driver { return &PostgresDriver{} },
	"clickhouse": func() Driver { return &ClickHouseDriver{} },
}

// Detect returns the driver name for url, or "" for schemes we cannot handle.
func Detect(url string) string {
	lower := strings.ToLower(url)
	switch {
	case strings.HasPrefix(lower, "postgresql://"), strings.HasPrefix(lower, "postgres://"):
		return "postgres"
	case strings.HasPrefix(lower, "clickhouse://"):
		return "clickhouse"
	case strings.HasPrefix(lower, "mysql://"), strings.HasPrefix(lower, "mariadb://"),
		strings.HasPrefix(lower, "mssql://"), strings.HasPrefix(lower, "sqlserver://"),
		strings.HasPrefix(lower, "duckdb://"), strings.HasSuffix(lower, ".duckdb"):
		// Guessing a driver here would silently misread the URL.
		return ""
	}
	return "sqlite"
}

// poolLimiter is the per-driver hook OpenWithLimit uses; nothing else calls it.
type poolLimiter interface {
	limitPool(maxConns int)
}

// capPool caps db at maxConns open and idle; maxConns < 1 keeps the database/sql defaults.
func capPool(db *sql.DB, maxConns int) {
	if db == nil || maxConns < 1 {
		return
	}
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns)
}

// Open connects a driver for url.
func Open(url string) (Driver, error) {
	name := Detect(url)
	if name == "" {
		return nil, fmt.Errorf("unsupported database url: %q", Redact(url))
	}
	newDriver, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("driver not available: %s", name)
	}
	d := newDriver()
	if err := d.Connect(url); err != nil {
		return nil, err
	}
	return d, nil
}

// OpenWithLimit is Open with the pool of this instance capped at maxConns open and idle
// connections. SQLite always ends at one connection; maxConns < 1 keeps the defaults.
func OpenWithLimit(url string, maxConns int) (Driver, error) {
	d, err := Open(url)
	if err != nil {
		return nil, err
	}
	limiter, ok := d.(poolLimiter)
	if !ok {
		closeQuietly(d)
		return nil, fmt.Errorf("driver %s: no connection pool to limit", d.Name())
	}
	limiter.limitPool(maxConns)
	return d, nil
}
