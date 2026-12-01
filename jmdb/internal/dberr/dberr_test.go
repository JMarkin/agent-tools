package dberr_test

import (
	"errors"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
)

func TestRender(t *testing.T) {
	if got := dberr.Render(nil); got != "" {
		t.Errorf("Render(nil) = %q, want empty", got)
	}
	if got := dberr.Render(dberr.SQL(errors.New("boom"))); got != "error:sql_error|boom" {
		t.Errorf("Render(SQL) = %q", got)
	}
	if got := dberr.Render(dberr.NoConn()); got != "error:no_conn|no active connection" {
		t.Errorf("Render(NoConn) = %q", got)
	}
	if got := dberr.Render(errors.New("dial tcp: connection refused")); got != "error:conn_error|dial tcp: connection refused" {
		t.Errorf("Render(plain) = %q", got)
	}
	if got := (&dberr.Error{Type: "usage", Msg: "bad flag"}).Error(); got != "error:usage|bad flag" {
		t.Errorf("Error() = %q", got)
	}
}

func TestCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, 0},
		{"sql", dberr.SQL(errors.New("x")), 12},
		{"conn", dberr.Conn(errors.New("x")), 13},
		{"no_conn", dberr.NoConn(), 3},
		{"not_found", dberr.NotFound("no such table: t"), 4},
		{"usage", dberr.Usage("bad"), 2},
		{"plain sql", errors.New("syntax error"), 12},
		{"plain conn", errors.New("dial tcp 127.0.0.1"), 13},
	}
	for _, tc := range tests {
		if got := dberr.Code(tc.err); got != tc.want {
			t.Errorf("Code(%s) = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestClassify(t *testing.T) {
	tests := []struct {
		msg      string
		wantType string
		wantCode int
	}{
		{"failed to connect to server", "conn_error", 13},
		{"connection refused", "conn_error", 13},
		{"dial tcp 127.0.0.1:5432", "conn_error", 13},
		{"lookup db.local: no such host", "conn_error", 13},
		{"authentication failed for user", "conn_error", 13},
		{"i/o timeout", "conn_error", 13},
		{"no such table: users", "not_found", 4},
		{`relation "users" does not exist`, "not_found", 4},
		{"unknown table users", "not_found", 4},
		{"unknown database shop", "not_found", 4},
		{"syntax error near FROM", "sql_error", 12},
	}
	for _, tc := range tests {
		err := dberr.Classify(errors.New(tc.msg))
		if got := dberr.Render(err); got != "error:"+tc.wantType+"|"+tc.msg {
			t.Errorf("Classify(%q) rendered %q", tc.msg, got)
		}
		if got := dberr.Code(err); got != tc.wantCode {
			t.Errorf("Code(Classify(%q)) = %d, want %d", tc.msg, got, tc.wantCode)
		}
	}
}

func TestClassifyKeepsTaggedError(t *testing.T) {
	tagged := dberr.NotFound("missing")
	if got := dberr.Classify(tagged); got != tagged {
		t.Errorf("Classify retagged a classified error: %v", got)
	}
}
