package driver

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

var errOffline = errors.New("offline scripted failure")

type offlineStep struct {
	query       string
	args        []any
	columns     string
	types       []string
	rows        [][]sqldriver.Value
	err         error
	nextErr     error
	exec        bool
	affected    int64
	affectedErr error
}

type offlineScript struct {
	t     *testing.T
	steps []offlineStep
}

func offlineDB(t *testing.T, steps ...offlineStep) *sql.DB {
	t.Helper()
	script := &offlineScript{t: t, steps: steps}
	db := sql.OpenDB(script)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
		if len(script.steps) != 0 {
			t.Errorf("%d unconsumed statements, next: %s", len(script.steps), script.steps[0].query)
		}
	})
	return db
}

func (s *offlineScript) Connect(context.Context) (sqldriver.Conn, error) {
	return &offlineConn{script: s}, nil
}
func (s *offlineScript) Driver() sqldriver.Driver          { return s }
func (*offlineScript) Open(string) (sqldriver.Conn, error) { return nil, errors.New("use connector") }

func (s *offlineScript) take(query string, args []sqldriver.NamedValue, exec bool) offlineStep {
	s.t.Helper()
	if len(s.steps) == 0 {
		s.t.Fatalf("unexpected statement: %s", query)
	}
	step := s.steps[0]
	s.steps = s.steps[1:]
	if query != step.query || exec != step.exec {
		s.t.Fatalf("statement = %q (exec=%t), want %q (exec=%t)", query, exec, step.query, step.exec)
	}
	values := make([]any, 0, len(args))
	for _, arg := range args {
		values = append(values, arg.Value)
	}
	if len(values) != len(step.args) || (len(values) > 0 && !reflect.DeepEqual(values, step.args)) {
		s.t.Fatalf("%s args = %v, want %v", query, values, step.args)
	}
	return step
}

type offlineConn struct{ script *offlineScript }

func (*offlineConn) Prepare(string) (sqldriver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (*offlineConn) Close() error                 { return nil }
func (*offlineConn) Begin() (sqldriver.Tx, error) { return nil, errOffline }
func (c *offlineConn) BeginTx(_ context.Context, opts sqldriver.TxOptions) (sqldriver.Tx, error) {
	if !opts.ReadOnly || opts.Isolation != sqldriver.IsolationLevel(sql.LevelDefault) {
		c.script.t.Fatalf("BeginTx options = %+v, want read-only default isolation", opts)
	}
	return nil, errOffline
}
func (c *offlineConn) QueryContext(_ context.Context, query string, args []sqldriver.NamedValue) (sqldriver.Rows, error) {
	step := c.script.take(query, args, false)
	if step.err != nil {
		return nil, step.err
	}
	return &offlineRows{step: step}, nil
}
func (c *offlineConn) ExecContext(_ context.Context, query string, args []sqldriver.NamedValue) (sqldriver.Result, error) {
	step := c.script.take(query, args, true)
	return offlineResult{step.affected, step.affectedErr}, step.err
}

type offlineResult struct {
	affected int64
	err      error
}

func (r offlineResult) LastInsertId() (int64, error) {
	return 0, errors.New("unsupported last insert id")
}
func (r offlineResult) RowsAffected() (int64, error) { return r.affected, r.err }

type offlineRows struct {
	step offlineStep
	pos  int
}

func (r *offlineRows) Columns() []string { return strings.Fields(r.step.columns) }
func (*offlineRows) Close() error        { return nil }
func (r *offlineRows) ColumnTypeDatabaseTypeName(i int) string {
	if i < len(r.step.types) {
		return r.step.types[i]
	}
	return ""
}
func (r *offlineRows) Next(dest []sqldriver.Value) error {
	if r.pos == len(r.step.rows) {
		if r.step.nextErr != nil {
			return r.step.nextErr
		}
		return io.EOF
	}
	copy(dest, r.step.rows[r.pos])
	r.pos++
	return nil
}
