// Package driver defines the database driver contract, registry and URL detection.
package driver

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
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
	case strings.HasPrefix(lower, "sqlite://"), strings.HasPrefix(lower, "file:"):
		return "sqlite"
	case explicitScheme(lower) || strings.HasSuffix(lower, ".duckdb"):
		// Guessing a driver here would silently misread the URL as a file path.
		return ""
	}
	return "sqlite"
}

// Options carries the per-invocation settings Open applies before the connection
// opens: the read-only policy, the pool cap and the logger that records queries.
type Options struct {
	ReadOnly bool
	MaxConns int
	Log      liblog.Logger
}

// explicitScheme reports a scheme:// prefix; a one-letter scheme is a Windows drive letter.
func explicitScheme(lower string) bool {
	scheme, _, ok := strings.Cut(lower, "://")
	return ok && len(scheme) > 1
}

// poolLimiter is the per-driver hook Open uses to cap the pool; nothing else calls it.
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

// policySetter is the per-driver hook Open uses to hand the read-only policy over
// before Connect, so a driver never opens writable when it was asked for read-only.
type policySetter interface {
	setReadOnly(readOnly bool)
}

// loggerSetter is the per-driver hook Open uses to pass the invocation's logger.
type loggerSetter interface {
	setLogger(liblog.Logger)
}

// Open connects a driver for url. opt.ReadOnly is set before Connect; opt.MaxConns >= 1
// caps this instance's pool at that many open and idle connections, a lower value keeps
// the database/sql defaults. SQLite always ends at one connection once capped.
func Open(url string, opt Options) (Driver, error) {
	name := Detect(url)
	if name == "" {
		return nil, fmt.Errorf("unsupported database url: %q", Redact(url))
	}
	newDriver, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("driver not available: %s", name)
	}
	d := newDriver()
	if policy, ok := d.(policySetter); ok {
		policy.setReadOnly(opt.ReadOnly)
	}
	if setter, ok := d.(loggerSetter); ok {
		setter.setLogger(opt.Log)
	}
	opt.Log.Infof("connect %s %s read-only=%t", name, liblog.URLTarget(url), opt.ReadOnly)
	start := time.Now()
	if err := d.Connect(url); err != nil {
		opt.Log.Debugf("connect %s failed in %s: %T", name, took(start), err)
		return nil, err
	}
	if opt.MaxConns >= 1 {
		limiter, ok := d.(poolLimiter)
		if !ok {
			closeQuietly(d)
			return nil, fmt.Errorf("driver %s: no connection pool to limit", d.Name())
		}
		limiter.limitPool(opt.MaxConns)
	}
	opt.Log.Debugf("connected %s in %s (max_conns=%d)", name, took(start), opt.MaxConns)
	return d, nil
}
