package driver

import (
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

const (
	chDefaultPort = "9000"

	chTablesSQL = "SHOW TABLES"

	chColumnsSQL = `SELECT name, type FROM system.columns
		WHERE database = ? AND table = ? ORDER BY position`

	chPrimaryKeySQL = `SELECT name FROM system.columns
		WHERE database = ? AND table = ? AND is_in_primary_key = 1`

	// Data-skipping indexes are the only index kind ClickHouse has; expr is what
	// gets indexed, and they are never unique.
	chIndexesSQL = `SELECT name, expr FROM system.data_skipping_indices
		WHERE database = ? AND table = ?`

	// ClickHouse classes a view by engine, the catalog's own answer to table_type. The
	// system databases are the pg_catalog equivalent and would drown every search.
	chCatalogSQL = `SELECT if(t.engine IN ('View', 'MaterializedView'), 'view', 'table'),
		c.database, c.table, c.name, c.type
		FROM system.columns c
		JOIN system.tables t ON t.database = c.database AND t.name = c.table
		WHERE c.database NOT IN ('system', 'INFORMATION_SCHEMA', 'information_schema')
		ORDER BY c.database, c.table, c.position`
)

// chHTTPPorts names the native port replacing each HTTP(S) port clickhouse_connect used.
var chHTTPPorts = map[string]string{"8123": "9000", "8443": "9440"}

// ClickHouseDriver talks to ClickHouse over the native protocol through database/sql.
type ClickHouseDriver struct {
	db       *sql.DB
	database string
	readOnly bool
	log      liblog.Logger
}

func (d *ClickHouseDriver) Name() string { return "clickhouse" }

func (d *ClickHouseDriver) Quote(ident string) string { return quoteDouble(ident) }

// TypeClass peels Nullable/LowCardinality first so the substring rules see the base type.
func (d *ClickHouseDriver) TypeClass(typ string) string { return TypeClass(chBaseType(typ)) }

func chBaseType(typ string) string {
	for {
		trimmed := strings.TrimSpace(typ)
		switch {
		case strings.HasPrefix(trimmed, "Nullable(") && strings.HasSuffix(trimmed, ")"):
			typ = strings.TrimSuffix(strings.TrimPrefix(trimmed, "Nullable("), ")")
		case strings.HasPrefix(trimmed, "LowCardinality(") && strings.HasSuffix(trimmed, ")"):
			typ = strings.TrimSuffix(strings.TrimPrefix(trimmed, "LowCardinality("), ")")
		default:
			return trimmed
		}
	}
}

// ClickHouseOptions parses a clickhouse:// URL into clickhouse-go options; query
// params secure, read_timeout, dial_timeout and compress are passed through.
// The Go driver speaks native, so HTTP ports (8123/8443) error rather than guess.
func ClickHouseOptions(raw string, readOnly bool) (*clickhouse.Options, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse clickhouse url: %w", err)
	}
	if parsed.Scheme != "clickhouse" {
		return nil, fmt.Errorf("clickhouse: unsupported scheme %q, want clickhouse", parsed.Scheme)
	}
	host := parsed.Hostname()
	if host == "" {
		host = "localhost"
	}
	port := parsed.Port()
	if port == "" {
		port = chDefaultPort
	} else if native, ok := chHTTPPorts[port]; ok {
		return nil, fmt.Errorf(
			"clickhouse: port %s is HTTP; Go driver uses native protocol, use port %s", port, native)
	}
	parsed.Host = net.JoinHostPort(host, port)

	opts, err := clickhouse.ParseDSN(parsed.String())
	if err != nil {
		return nil, fmt.Errorf("parse clickhouse url: %w", err)
	}
	if opts.Auth.Database == "" {
		opts.Auth.Database = "default"
	}
	// ClickHouse takes its client identity from the handshake products only, and
	// assigning replaces whatever client_info_product the URL asked for.
	opts.ClientInfo.Products = []struct{ Name, Version string }{{Name: appName()}}
	// The server refuses writes at readonly=1; the driver's BeginTx is a no-op, so the
	// setting sent at handshake is the only guard this engine offers.
	if readOnly {
		opts.Settings["readonly"] = "1"
	}
	return opts, nil
}

func (d *ClickHouseDriver) Connect(raw string) error {
	opts, err := ClickHouseOptions(raw, d.readOnly)
	if err != nil {
		return err
	}
	handle := clickhouse.OpenDB(opts)
	// database/sql dials lazily; ping so a bad URL fails in Connect like clickhouse_connect did.
	if err := handle.Ping(); err != nil {
		closeQuietly(handle)
		return fmt.Errorf("connect clickhouse: %w", err)
	}
	if d.db != nil {
		closeQuietly(d.db)
	}
	d.db, d.database = handle, opts.Auth.Database
	return nil
}

func (d *ClickHouseDriver) Close() error {
	if d.db == nil {
		return nil
	}
	err := d.db.Close()
	d.db, d.database = nil, ""
	return err
}

func (d *ClickHouseDriver) conn() (*sql.DB, error) {
	if d.db == nil {
		return nil, errors.New("clickhouse: not connected")
	}
	return d.db, nil
}

// limitPool caps this instance's pool; maxConns < 1 keeps the database/sql defaults.
func (d *ClickHouseDriver) limitPool(maxConns int) { capPool(d.db, maxConns) }

func (d *ClickHouseDriver) setReadOnly(readOnly bool) { d.readOnly = readOnly }

func (d *ClickHouseDriver) setLogger(l liblog.Logger) { d.log = l }

func (d *ClickHouseDriver) Tables() ([]string, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	tables, err := queryStrings(handle, chTablesSQL)
	if err != nil {
		return nil, err
	}
	sort.Strings(tables)
	return tables, nil
}

func (d *ClickHouseDriver) Catalog() ([]Object, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	return catalog(handle, chCatalogSQL)
}

func (d *ClickHouseDriver) Columns(table string) ([]ColumnInfo, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	primary, err := queryStrings(handle, chPrimaryKeySQL, d.database, table)
	if err != nil {
		return nil, err
	}
	isPK := make(map[string]bool, len(primary))
	for _, name := range primary {
		isPK[name] = true
	}

	rows, err := handle.Query(chColumnsSQL, d.database, table)
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var columns []ColumnInfo
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			return nil, err
		}
		columns = append(columns, ColumnInfo{Name: name, Type: typ, IsPK: isPK[name]})
	}
	return columns, rows.Err()
}

func (d *ClickHouseDriver) Indexes(table string) ([]IndexInfo, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	rows, err := handle.Query(chIndexesSQL, d.database, table)
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var indexes []IndexInfo
	for rows.Next() {
		var name, expr string
		if err := rows.Scan(&name, &expr); err != nil {
			return nil, err
		}
		indexes = append(indexes, IndexInfo{Name: name, Columns: []string{expr}})
	}
	return indexes, rows.Err()
}

// ForeignKeys is always empty: ClickHouse has no foreign keys.
func (d *ClickHouseDriver) ForeignKeys(string) ([]FKInfo, error) {
	return nil, nil
}

func (d *ClickHouseDriver) RowCount(table string) (int64, error) {
	handle, err := d.conn()
	if err != nil {
		return 0, err
	}
	var count int64
	if err := handle.QueryRow("SELECT count() FROM " + d.Quote(table)).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (d *ClickHouseDriver) Query(query string) (columns []string, rows [][]any, err error) {
	handle, err := d.conn()
	if err != nil {
		return nil, nil, err
	}
	start := time.Now()
	columns, types, rows, err := queryRowsWithTypes(handle, query)
	logStmt(d.log, "query", query, len(rows), start, err)
	if err != nil {
		return nil, nil, err
	}
	scales := make([]int, len(types))
	for i, columnType := range types {
		scales[i] = chDecimalScale(columnType.DatabaseTypeName())
	}
	for _, row := range rows {
		for i, scale := range scales {
			if scale > 0 {
				row[i] = decimalAtScale(row[i], scale)
			}
		}
	}
	return columns, rows, nil
}

// chDecimalScale reads S out of a "Decimal(P, S)" type, nullable wrappers included.
func chDecimalScale(databaseType string) int {
	open := strings.Index(databaseType, "Decimal(")
	if open < 0 {
		return -1
	}
	inner := databaseType[open+len("Decimal("):]
	comma := strings.IndexByte(inner, ',')
	ending := strings.IndexByte(inner, ')')
	if comma < 0 || ending < comma {
		return -1
	}
	scale, err := strconv.Atoi(strings.TrimSpace(inner[comma+1 : ending]))
	if err != nil {
		return -1
	}
	return scale
}

// decimalAtScale pads a decimal string back to its declared scale: clickhouse-go hands
// values over through driver.Valuer, which trims zeros Python's Decimal keeps.
func decimalAtScale(value any, scale int) any {
	text, ok := value.(string)
	if !ok {
		return value
	}
	dot := strings.IndexByte(text, '.')
	if dot < 0 {
		return text + "." + strings.Repeat("0", scale)
	}
	if present := len(text) - dot - 1; present < scale {
		return text + strings.Repeat("0", scale-present)
	}
	return value
}

func (d *ClickHouseDriver) Exec(query string) (int64, error) {
	handle, err := d.conn()
	if err != nil {
		return 0, err
	}
	start := time.Now()
	result, err := handle.Exec(query)
	if err != nil {
		logStmt(d.log, "exec", query, 0, start, err)
		return 0, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		logStmt(d.log, "exec", query, 0, start, err)
		return 0, err
	}
	logStmt(d.log, "exec", query, int(affected), start, nil)
	return max(affected, 0), nil
}

// Sample uses rand(): ClickHouse has no ORDER BY RANDOM().
func (d *ClickHouseDriver) Sample(table string, n int) (columns []string, rows [][]any, err error) {
	return d.Query(fmt.Sprintf("SELECT * FROM %s ORDER BY rand() LIMIT %d", d.Quote(table), n))
}

func (d *ClickHouseDriver) Explain(query string) ([]string, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	return explainLines(handle, query)
}
