package cli

import (
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// statedError is the shape pgx returns: the engine's SQLSTATE travels with the error.
type statedError struct {
	code string
	msg  string
}

func (e *statedError) Error() string { return e.msg }

func (e *statedError) SQLState() string { return e.code }

func readOnlyInfo() store.Info {
	return store.Info{
		Alias:      "prod",
		Driver:     "postgres",
		ReadOnly:   true,
		ConfigPath: "/home/u/.config/jmdb/connections.json",
	}
}

const pgReadOnlyMsg = "ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)"

// TestReadOnlyRefusalRendersContract pins the two-line refusal an agent parses: one
// error: tag, the alias and config path on the first line, the engine's text on the second.
func TestReadOnlyRefusalRendersContract(t *testing.T) {
	info := readOnlyInfo()
	err := readOnlyRefusal(info, "postgres", &statedError{code: "25006", msg: pgReadOnlyMsg})
	if err == nil {
		t.Fatal("readOnlyRefusal returned nil, want the refusal")
	}
	rendered := dberr.Render(err)

	if got := strings.Count(rendered, "error:"); got != 1 {
		t.Errorf("rendered = %q, error: tag count = %d, want 1", rendered, got)
	}
	if want := "error:sql_error|"; !strings.HasPrefix(rendered, want) {
		t.Errorf("rendered = %q, want prefix %q", rendered, want)
	}
	wantFirst := `connection "prod" is read-only by configuration in "/home/u/.config/jmdb/connections.json"`
	lines := strings.Split(rendered, "\n")
	if len(lines) != 2 {
		t.Fatalf("rendered = %q, want 2 lines", rendered)
	}
	if !strings.Contains(lines[0], wantFirst) {
		t.Errorf("first line = %q, want it to contain %q", lines[0], wantFirst)
	}
	if want := "  > " + pgReadOnlyMsg; lines[1] != want {
		t.Errorf("second line = %q, want %q", lines[1], want)
	}
	if code := dberr.Code(err); code != int(errs.SQL) {
		t.Errorf("exit code = %d, want %d (errs.SQL)", code, errs.SQL)
	}
}

// TestReadOnlyRefusalPassesOtherErrorsThrough: a syntax error on a protected connection
// keeps today's single-line output, and a violation on a writable one is not a refusal.
func TestReadOnlyRefusalPassesOtherErrorsThrough(t *testing.T) {
	syntax := &statedError{code: "42601", msg: `ERROR: syntax error at or near "SELCT" (SQLSTATE 42601)`}
	tests := []struct {
		name string
		info store.Info
		err  error
	}{
		{name: "syntax error on a read-only connection", info: readOnlyInfo(), err: syntax},
		{name: "violation on a writable connection", info: store.Info{Alias: "dev"}, err: &statedError{code: "25006", msg: pgReadOnlyMsg}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := readOnlyRefusal(test.info, "postgres", test.err); got != test.err {
				t.Errorf("readOnlyRefusal() = %v, want the original error", got)
			}
			if rendered := dberr.Render(test.err); strings.Contains(rendered, "\n") {
				t.Errorf("rendered = %q, want a single line", rendered)
			}
		})
	}
}

// TestReadOnlyRefusalIgnoresNil keeps a successful call from growing a refusal.
func TestReadOnlyRefusalIgnoresNil(t *testing.T) {
	if err := readOnlyRefusal(readOnlyInfo(), "postgres", nil); err != nil {
		t.Errorf("readOnlyRefusal(nil) = %v, want nil", err)
	}
}
