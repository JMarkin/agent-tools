package driver

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

// Catalog SQL; $n placeholders, not psycopg2's %s.
const (
	pgTablesSQL = "SELECT table_name FROM information_schema.tables " +
		"WHERE table_schema = 'public' ORDER BY table_name"

	pgColumnsSQL = `SELECT c.column_name, c.data_type,
		CASE WHEN pk.column_name IS NOT NULL THEN true ELSE false END
		FROM information_schema.columns c
		LEFT JOIN (
			SELECT ku.column_name FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage ku
				ON tc.constraint_name = ku.constraint_name
			WHERE tc.table_name = $1 AND tc.constraint_type = 'PRIMARY KEY'
		) pk ON c.column_name = pk.column_name
		WHERE c.table_name = $2 AND c.table_schema = 'public'
		ORDER BY c.ordinal_position`

	// No array_agg: pgx returns arrays as text, so index columns arrive one per
	// row and are grouped in Go, which also keeps names containing commas intact.
	pgIndexesSQL = `SELECT i.relname, ix.indisunique, a.attname
		FROM pg_index ix
		JOIN pg_class t ON t.oid = ix.indrelid
		JOIN pg_class i ON i.oid = ix.indexrelid
		JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = ANY(ix.indkey)
		WHERE t.relname = $1 AND NOT ix.indisprimary
		ORDER BY i.relname, array_position(ix.indkey::smallint[], a.attnum::smallint)`

	pgForeignKeysSQL = `SELECT kcu.column_name, ccu.table_name, ccu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
			ON tc.constraint_name = kcu.constraint_name
		JOIN information_schema.constraint_column_usage ccu
			ON ccu.constraint_name = tc.constraint_name
		WHERE tc.table_name = $1 AND tc.constraint_type = 'FOREIGN KEY'`

	// pgCatalogSQL joins from the objects, not from the columns: a table with no
	// columns has no information_schema.columns row and would otherwise vanish.
	pgCatalogSQL = `SELECT CASE t.table_type WHEN 'VIEW' THEN 'view' ELSE 'table' END,
		t.table_schema, t.table_name, c.column_name, c.data_type
		FROM information_schema.tables t
		LEFT JOIN information_schema.columns c
			ON c.table_schema = t.table_schema AND c.table_name = t.table_name
		WHERE t.table_type IN ('BASE TABLE', 'VIEW')
			AND t.table_schema NOT IN ('pg_catalog', 'information_schema')
		ORDER BY t.table_schema, t.table_name, c.ordinal_position`
)

// PostgresDriver talks to PostgreSQL through database/sql and pgx's stdlib adapter.
type PostgresDriver struct {
	db       *sql.DB
	readOnly bool
	log      liblog.Logger
}

func (d *PostgresDriver) Name() string { return "postgres" }

func (d *PostgresDriver) Quote(ident string) string { return quoteDouble(ident) }

// TypeClass fixes the two names the substring helper reads wrong: INTERVAL holds
// "INT" and MONEY holds no numeric marker at all.
func (d *PostgresDriver) TypeClass(typ string) string {
	switch strings.ToUpper(strings.TrimSpace(typ)) {
	case "MONEY":
		return ClassNumeric
	case "INTERVAL":
		return ClassTemporal
	}
	return TypeClass(typ)
}

func (d *PostgresDriver) Connect(url string) error {
	handle, err := sql.Open("pgx", withApplicationName(url, appName()))
	if err != nil {
		return fmt.Errorf("open postgres: %w", err)
	}
	// database/sql dials lazily; ping so a bad URL fails in Connect like psycopg2 did.
	if err := handle.Ping(); err != nil {
		closeQuietly(handle)
		return fmt.Errorf("connect postgres: %w", err)
	}
	if d.db != nil {
		closeQuietly(d.db)
	}
	d.db = handle
	return nil
}

func (d *PostgresDriver) Close() error {
	if d.db == nil {
		return nil
	}
	err := d.db.Close()
	d.db = nil
	return err
}

func (d *PostgresDriver) conn() (*sql.DB, error) {
	if d.db == nil {
		return nil, errors.New("postgres: not connected")
	}
	return d.db, nil
}

// limitPool caps this instance's pool; maxConns < 1 keeps the database/sql defaults.
func (d *PostgresDriver) limitPool(maxConns int) { capPool(d.db, maxConns) }

func (d *PostgresDriver) setReadOnly(readOnly bool) { d.readOnly = readOnly }

func (d *PostgresDriver) setLogger(l liblog.Logger) { d.log = l }

// stmtHandle returns the handle one statement runs on plus its release: a read-only
// transaction under the policy, the pool otherwise. The transaction is always rolled
// back, never committed, and a preceding SET cannot lift it the way a session GUC can.
func (d *PostgresDriver) stmtHandle() (querier, func(), error) {
	handle, err := d.conn()
	if err != nil {
		return nil, nil, err
	}
	if !d.readOnly {
		return handle, func() {}, nil
	}
	tx, err := handle.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	return tx, func() { _ = tx.Rollback() }, nil
}

// Metadata (Tables, Columns, Indexes, ForeignKeys, RowCount) stays on the pool: it only reads.
func (d *PostgresDriver) Tables() ([]string, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	return queryStrings(handle, pgTablesSQL)
}

func (d *PostgresDriver) Catalog() ([]Object, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	return catalog(handle, pgCatalogSQL)
}

func (d *PostgresDriver) Columns(table string) ([]ColumnInfo, error) {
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

	rows, err := handle.Query(pgColumnsSQL, table, table)
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var columns []ColumnInfo
	for rows.Next() {
		var (
			name, typ string
			isPK      bool
		)
		if err := rows.Scan(&name, &typ, &isPK); err != nil {
			return nil, err
		}
		columns = append(columns, ColumnInfo{
			Name: name,
			Type: strings.ToUpper(typ),
			IsPK: isPK,
			FK:   fkOf[name],
		})
	}
	return columns, rows.Err()
}

func (d *PostgresDriver) Indexes(table string) ([]IndexInfo, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	rows, err := handle.Query(pgIndexesSQL, table)
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var indexes []IndexInfo
	for rows.Next() {
		var (
			name, column string
			unique       bool
		)
		if err := rows.Scan(&name, &unique, &column); err != nil {
			return nil, err
		}
		if last := len(indexes) - 1; last >= 0 && indexes[last].Name == name {
			indexes[last].Columns = append(indexes[last].Columns, column)
			continue
		}
		indexes = append(indexes, IndexInfo{Name: name, Columns: []string{column}, Unique: unique})
	}
	return indexes, rows.Err()
}

func (d *PostgresDriver) ForeignKeys(table string) ([]FKInfo, error) {
	handle, err := d.conn()
	if err != nil {
		return nil, err
	}
	rows, err := handle.Query(pgForeignKeysSQL, table)
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	var fks []FKInfo
	for rows.Next() {
		var fk FKInfo
		if err := rows.Scan(&fk.Column, &fk.RefTable, &fk.RefColumn); err != nil {
			return nil, err
		}
		fks = append(fks, fk)
	}
	return fks, rows.Err()
}

func (d *PostgresDriver) RowCount(table string) (int64, error) {
	handle, err := d.conn()
	if err != nil {
		return 0, err
	}
	var count int64
	if err := handle.QueryRow("SELECT COUNT(*) FROM " + d.Quote(table)).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (d *PostgresDriver) Query(query string) (columns []string, rows [][]any, err error) {
	handle, release, err := d.stmtHandle()
	if err != nil {
		return nil, nil, err
	}
	defer release()
	start := time.Now()
	columns, rows, err = queryRows(handle, query)
	logStmt(d.log, "query", query, len(rows), start, err)
	if err != nil {
		return nil, nil, err
	}
	// pgx decodes timestamptz into the machine's zone; UTC keeps one database printing
	// the same wall clock on every machine.
	for _, row := range rows {
		for i, cell := range row {
			if stamp, ok := cell.(time.Time); ok {
				row[i] = stamp.UTC()
			}
		}
	}
	return columns, rows, nil
}

func (d *PostgresDriver) Exec(query string) (int64, error) {
	handle, release, err := d.stmtHandle()
	if err != nil {
		return 0, err
	}
	defer release()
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

func (d *PostgresDriver) Sample(table string, n int) (columns []string, rows [][]any, err error) {
	return d.Query(fmt.Sprintf("SELECT * FROM %s ORDER BY RANDOM() LIMIT %d", d.Quote(table), n))
}

func (d *PostgresDriver) Explain(query string) ([]string, error) {
	handle, release, err := d.stmtHandle()
	if err != nil {
		return nil, err
	}
	defer release()
	return explainLines(handle, query)
}
