package driver

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

// SQLiteDriver talks to a SQLite file (or :memory:) through database/sql.
type SQLiteDriver struct {
	db       *sql.DB
	readOnly bool
	log      liblog.Logger
}

func (d *SQLiteDriver) Name() string { return "sqlite" }

// Quote doubles an embedded double quote so any identifier survives.
func (d *SQLiteDriver) Quote(ident string) string {
	return quoteDouble(ident)
}

func (d *SQLiteDriver) TypeClass(typ string) string { return TypeClass(typ) }

func (d *SQLiteDriver) Connect(url string) error {
	dsn := SQLitePath(url)
	if d.readOnly {
		dsn = SQLiteReadOnlyDSN(url)
	}
	handle, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("open sqlite: %w", err)
	}
	if _, err := handle.Exec("PRAGMA foreign_keys = ON"); err != nil {
		closeQuietly(handle)
		return fmt.Errorf("enable sqlite foreign keys: %w", err)
	}
	// mode=ro is the barrier; query_only is the second one, so a write fails in the
	// planner instead of at the file.
	if d.readOnly {
		if _, err := handle.Exec("PRAGMA query_only = ON"); err != nil {
			closeQuietly(handle)
			return fmt.Errorf("enable sqlite query_only: %w", err)
		}
	}
	if d.db != nil {
		closeQuietly(d.db)
	}
	d.db = handle
	return nil
}

func (d *SQLiteDriver) Close() error {
	if d.db == nil {
		return nil
	}
	err := d.db.Close()
	d.db = nil
	return err
}

func (d *SQLiteDriver) conn() (*sql.DB, error) {
	if d.db == nil {
		return nil, errors.New("sqlite: not connected")
	}
	return d.db, nil
}

// limitPool ignores maxConns: SQLite serializes writers and one connection keeps an
// in-memory database from splitting into separate ones.
func (d *SQLiteDriver) limitPool(int) {
	if d.db == nil {
		return
	}
	d.db.SetMaxOpenConns(1)
	d.db.SetMaxIdleConns(1)
}

func (d *SQLiteDriver) setReadOnly(readOnly bool) { d.readOnly = readOnly }

func (d *SQLiteDriver) setLogger(l liblog.Logger) { d.log = l }

func (d *SQLiteDriver) Tables() ([]string, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	return queryStrings(handle,
		"SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
}

// sqliteCatalogSQL reads objects and their columns in one pass; SQLite has no schemas,
// so the schema column is the empty literal the other engines fill.
const sqliteCatalogSQL = `SELECT m.type, '', m.name, ti.name, ti.type
	FROM sqlite_master m JOIN pragma_table_info(m.name) ti
	WHERE m.type IN ('table', 'view') AND m.name NOT LIKE 'sqlite_%'
	ORDER BY m.name, ti.cid`

func (d *SQLiteDriver) Catalog() ([]Object, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	return catalog(handle, sqliteCatalogSQL)
}

func (d *SQLiteDriver) Columns(table string) ([]ColumnInfo, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	fks, err := d.ForeignKeys(table)
	if err != nil {
		return nil, err
	}
	fkOf := make(map[string]string, len(fks))
	for _, fk := range fks {
		fkOf[fk.Column] = fk.RefTable + "." + fk.RefColumn
	}

	rows, err := handle.Query("PRAGMA table_info(" + d.Quote(table) + ")")
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var columns []ColumnInfo
	for rows.Next() {
		var (
			cid, notNull, pk int64
			name, typ        string
			defaultValue     any
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &pk); err != nil {
			return nil, err
		}
		if typ == "" {
			typ = "TEXT"
		}
		columns = append(columns, ColumnInfo{
			Name: name,
			Type: typ,
			IsPK: pk != 0,
			FK:   fkOf[name],
		})
	}
	return columns, rows.Err()
}

// sqliteIndexHeader is a drained index_list row; one connection cannot hold two cursors.
type sqliteIndexHeader struct {
	name   string
	unique bool
}

func (d *SQLiteDriver) Indexes(table string) ([]IndexInfo, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	headers, err := sqliteIndexHeaders(handle, d.Quote(table))
	if err != nil {
		return nil, err
	}
	indexes := make([]IndexInfo, 0, len(headers))
	for _, header := range headers {
		columns, err := indexColumns(handle, header.name)
		if err != nil {
			return nil, err
		}
		indexes = append(indexes, IndexInfo{Name: header.name, Columns: columns, Unique: header.unique})
	}
	return indexes, nil
}

// sqliteIndexHeaders materializes index_list in its own order and releases the cursor
// before any index_info query, which would otherwise need a second connection.
func sqliteIndexHeaders(handle *sql.DB, table string) ([]sqliteIndexHeader, error) {
	rows, err := handle.Query("PRAGMA index_list(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var headers []sqliteIndexHeader
	for rows.Next() {
		var (
			seq, unique, partial int64
			name, origin         string
		)
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			return nil, err
		}
		headers = append(headers, sqliteIndexHeader{name: name, unique: unique != 0})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return headers, rows.Close()
}

func indexColumns(handle *sql.DB, index string) ([]string, error) {
	rows, err := handle.Query("PRAGMA index_info(" + quoteDouble(index) + ")")
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var columns []string
	for rows.Next() {
		var (
			seqno, cid int64
			name       any // NULL for expression indexes
		)
		if err := rows.Scan(&seqno, &cid, &name); err != nil {
			return nil, err
		}
		columns = append(columns, text(name))
	}
	return columns, rows.Err()
}

func (d *SQLiteDriver) ForeignKeys(table string) ([]FKInfo, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	rows, err := handle.Query("PRAGMA foreign_key_list(" + d.Quote(table) + ")")
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var fks []FKInfo
	for rows.Next() {
		var (
			id, seq                           int64
			refTable, column, onUpdate, onDel string
			refColumn, match                  any
		)
		if err := rows.Scan(&id, &seq, &refTable, &column, &refColumn, &onUpdate, &onDel, &match); err != nil {
			return nil, err
		}
		fks = append(fks, FKInfo{
			Column:    column,
			RefTable:  refTable,
			RefColumn: text(refColumn),
		})
	}
	return fks, rows.Err()
}

func (d *SQLiteDriver) RowCount(table string) (int64, error) {
	handle, err := d.conn()
	if err != nil {
		return 0, err
	}
	var count int64
	if err := handle.QueryRow(d.rowCountSQL(table)).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// Split out so the statement is assertable without a database.
func (d *SQLiteDriver) rowCountSQL(table string) string {
	return "SELECT COUNT(*) FROM " + d.Quote(table)
}

func (d *SQLiteDriver) Query(query string) (columns []string, rows [][]any, err error) {
	handle, err := d.conn()
	if err != nil {
		return nil, nil, err
	}
	start := time.Now()
	columns, rows, err = queryRows(handle, query)
	logStmt(d.log, "query", query, len(rows), start, err)
	return columns, rows, err
}

func (d *SQLiteDriver) Exec(query string) (int64, error) {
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

func (d *SQLiteDriver) Sample(table string, n int) (columns []string, rows [][]any, err error) {
	return d.Query(fmt.Sprintf("SELECT * FROM %s ORDER BY RANDOM() LIMIT %d", d.Quote(table), n))
}

// Explain renders the plan flat: children (parent > 0) get one two-space indent.
func (d *SQLiteDriver) Explain(query string) ([]string, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	rows, err := handle.Query("EXPLAIN QUERY PLAN " + query)
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var lines []string
	for rows.Next() {
		var (
			id, parent, unused int64
			detail             string
		)
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			return nil, err
		}
		if parent > 0 {
			detail = "  " + detail
		}
		lines = append(lines, detail)
	}
	return lines, rows.Err()
}

// text flattens a nullable text column; SQLite reports NULL when a FK targets the implicit PK.
func text(v any) string {
	switch value := v.(type) {
	case nil:
		return ""
	case string:
		return value
	case []byte:
		return string(value)
	default:
		return fmt.Sprint(value)
	}
}
