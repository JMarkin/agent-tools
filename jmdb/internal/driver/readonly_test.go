package driver_test

import (
	"errors"
	"fmt"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

// statedError is the shape pgx returns: the engine's SQLSTATE travels with the error.
type statedError struct {
	code string
	msg  string
}

func (e *statedError) Error() string { return e.msg }

func (e *statedError) SQLState() string { return e.code }

// TestReadOnlyViolation pins the three engines' own refusal text, as each driver renders it.
func TestReadOnlyViolation(t *testing.T) {
	tests := []struct {
		name   string
		engine string
		err    error
		want   bool
	}{
		{
			name:   "postgres read-only transaction",
			engine: "postgres",
			err: &statedError{
				code: "25006",
				msg:  "ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)",
			},
			want: true,
		},
		{
			name:   "postgres violation wrapped by the pool",
			engine: "postgres",
			err: fmt.Errorf("exec: %w", &statedError{
				code: "25006",
				msg:  "ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)",
			}),
			want: true,
		},
		{
			name:   "sqlite readonly file",
			engine: "sqlite",
			err:    errors.New("attempt to write a readonly database (SQLITE_READONLY)"),
			want:   true,
		},
		{
			name:   "sqlite readonly file, driver wording",
			engine: "sqlite",
			err:    errors.New("attempt to write a readonly database: constraint failed (8)"),
			want:   true,
		},
		{
			name:   "clickhouse readonly setting",
			engine: "clickhouse",
			err:    errors.New("code: 164, message: Cannot execute query in readonly mode"),
			want:   true,
		},
		{
			name:   "postgres syntax error",
			engine: "postgres",
			err: &statedError{
				code: "42601",
				msg:  "ERROR: syntax error at or near \"SELCT\" (SQLSTATE 42601)",
			},
			want: false,
		},
		{
			name:   "postgres permission denied",
			engine: "postgres",
			err: &statedError{
				code: "42501",
				msg:  "ERROR: permission denied for table users (SQLSTATE 42501)",
			},
			want: false,
		},
		{
			name:   "sqlite syntax error",
			engine: "sqlite",
			err:    errors.New("SQL logic error: near \"SELCT\": syntax error (1)"),
			want:   false,
		},
		{
			name:   "clickhouse syntax error",
			engine: "clickhouse",
			err:    errors.New("code: 62, message: Syntax error: failed at position 1"),
			want:   false,
		},
		{
			name:   "nil error",
			engine: "postgres",
			err:    nil,
			want:   false,
		},
		{
			name:   "unknown engine",
			engine: "mysql",
			err:    errors.New("code: 164, message: Cannot execute query in readonly mode"),
			want:   false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := driver.ReadOnlyViolation(test.engine, test.err); got != test.want {
				t.Errorf("ReadOnlyViolation(%q, %v) = %v, want %v", test.engine, test.err, got, test.want)
			}
		})
	}
}
