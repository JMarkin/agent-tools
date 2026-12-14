package driver

import (
	"database/sql"
	"io"
	"strings"
	"time"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

// closeQuietly drops close errors: reads already report failure through rows.Err.
func closeQuietly(closer io.Closer) {
	_ = closer.Close()
}

// took renders a duration at a stable millisecond resolution for log lines.
func took(start time.Time) time.Duration {
	return time.Since(start).Round(time.Millisecond)
}

// logStmt keeps statement contents private at every verbosity.
func logStmt(l liblog.Logger, kind, query string, count int, start time.Time, err error) {
	if err != nil {
		l.Debugf("%s failed in %s (query %d bytes)", kind, took(start), len(query))
		l.Tracef("sql: bytes=%d", len(query))
		return
	}
	l.Debugf("%s %d rows in %s (query %d bytes)", kind, count, took(start), len(query))
	l.Tracef("sql: bytes=%d", len(query))
}

// quoteDouble is the ANSI identifier quoting PostgreSQL, ClickHouse and SQLite accept.
func quoteDouble(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// querier is the handle a statement runs on: the pool itself or a read-only
// transaction, which database/sql exposes through the same two methods.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	Exec(query string, args ...any) (sql.Result, error)
}

// queryRows runs query and returns column names plus rows of plain values:
// []byte becomes string, nil stays nil, time.Time is left for the format layer.
func queryRows(q querier, query string) (columns []string, rows [][]any, err error) {
	columns, _, result, err := queryRowsWithTypes(q, query)
	return columns, result, err
}

// queryRowsWithTypes is queryRows plus the driver's column types, which ClickHouse
// needs to recover the scale dropped from a Decimal.
func queryRowsWithTypes(q querier, query string) (columns []string, types []*sql.ColumnType, rows [][]any, err error) {
	handle, err := q.Query(query)
	if err != nil {
		return nil, nil, nil, err
	}
	defer closeQuietly(handle)

	columns, err = handle.Columns()
	if err != nil {
		return nil, nil, nil, err
	}
	types, err = handle.ColumnTypes()
	if err != nil {
		return nil, nil, nil, err
	}
	result := make([][]any, 0, 16)
	for handle.Next() {
		values := make([]any, len(columns))
		targets := make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := handle.Scan(targets...); err != nil {
			return nil, nil, nil, err
		}
		for i, v := range values {
			if b, ok := v.([]byte); ok {
				values[i] = string(b)
			}
		}
		result = append(result, values)
	}
	if err := handle.Err(); err != nil {
		return nil, nil, nil, err
	}
	return columns, types, result, nil
}

// queryStrings runs a single-text-column query.
func queryStrings(db *sql.DB, query string, args ...any) ([]string, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer closeQuietly(rows)

	result := make([]string, 0, 16)
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

// explainLines renders "EXPLAIN <query>" rows as " | "-joined lines, the plan shape a
// dialect falls back to when it has no custom format.
func explainLines(q querier, query string) ([]string, error) {
	_, rows, err := queryRows(q, "EXPLAIN "+query)
	if err != nil {
		return nil, err
	}
	lines := make([]string, len(rows))
	for i, row := range rows {
		cells := make([]string, len(row))
		for j, cell := range row {
			cells[j] = text(cell)
		}
		lines[i] = strings.Join(cells, " | ")
	}
	return lines, nil
}

// catalog runs one 5-column catalog query (kind, schema, object, column, type) and
// returns the rows as objects; every engine shares the shape so "find" reads one form.
func catalog(db *sql.DB, query string) ([]Object, error) {
	_, rows, err := queryRows(db, query)
	if err != nil {
		return nil, err
	}
	objects := make([]Object, 0, len(rows))
	for _, row := range rows {
		objects = append(objects, Object{
			Kind:   text(row[0]),
			Schema: text(row[1]),
			Object: text(row[2]),
			Column: text(row[3]),
			Type:   text(row[4]),
		})
	}
	return objects, nil
}
