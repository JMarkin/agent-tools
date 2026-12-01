package format_test

import (
	"math"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/format"
)

func sampleRows() [][]any {
	return [][]any{
		{int64(1), "alice", "hi"},
		{int64(2), "bob", nil},
		{int64(3), `say "hi"`, "a,b"},
		{int64(4), "tab\there", "line1\nline2"},
	}
}

func sampleColumns() []string {
	return []string{"id", "name", "note"}
}

func TestRows(t *testing.T) {
	tests := []struct {
		name     string
		columns  []string
		rows     [][]any
		opts     format.Options
		want     string
		wantNote string
	}{
		{
			name:    "csv",
			columns: sampleColumns(),
			rows:    sampleRows(),
			opts:    format.Options{Format: "csv"},
			want:    "id,name,note\n1,alice,hi\n2,bob,\\N\n3,\"say \"\"hi\"\"\",\"a,b\"\n4,tab\there,\"line1\nline2\"",
		},
		{
			name:    "tsv",
			columns: sampleColumns(),
			rows:    sampleRows(),
			opts:    format.Options{Format: "tsv"},
			want:    "id\tname\tnote\n1\talice\thi\n2\tbob\t\\N\n3\t\"say \"\"hi\"\"\"\ta,b\n4\t\"tab\there\"\t\"line1\nline2\"",
		},
		{
			name:    "json",
			columns: sampleColumns(),
			rows:    sampleRows(),
			opts:    format.Options{Format: "json"},
			want:    `[{"id":1,"name":"alice","note":"hi"},{"id":2,"name":"bob","note":null},{"id":3,"name":"say \"hi\"","note":"a,b"},{"id":4,"name":"tab\there","note":"line1\nline2"}]`,
		},
		{
			name:    "jsonl",
			columns: sampleColumns(),
			rows:    sampleRows(),
			opts:    format.Options{Format: "jsonl"},
			want:    `{"id":1,"name":"alice","note":"hi"}` + "\n" + `{"id":2,"name":"bob","note":null}` + "\n" + `{"id":3,"name":"say \"hi\"","note":"a,b"}` + "\n" + `{"id":4,"name":"tab\there","note":"line1\nline2"}`,
		},
		{
			name:    "json pretty",
			columns: []string{"id", "name"},
			rows:    [][]any{{int64(1), "alice"}},
			opts:    format.Options{Format: "json", Pretty: true},
			want:    "[\n  {\n    \"id\": 1,\n    \"name\": \"alice\"\n  }\n]",
		},
		{
			name:    "jsonl pretty",
			columns: []string{"id"},
			rows:    [][]any{{int64(1)}, {int64(2)}},
			opts:    format.Options{Format: "jsonl", Pretty: true},
			want:    "{\n  \"id\": 1\n}\n{\n  \"id\": 2\n}",
		},
		{
			name:    "null is not an empty string",
			columns: []string{"a", "b"},
			rows:    [][]any{{nil, ""}},
			opts:    format.Options{Format: "csv"},
			want:    "a,b\n\\N,",
		},
		{
			name:    "midnight timestamp loses the zero time",
			columns: []string{"t"},
			rows: [][]any{
				{time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)},
				{time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)},
			},
			opts: format.Options{Format: "csv"},
			want: "t\n2024-01-02\n2024-01-02 03:04:05",
		},
		{
			name:     "limit probe cuts the extra row",
			columns:  []string{"id"},
			rows:     [][]any{{int64(1)}, {int64(2)}, {int64(3)}},
			opts:     format.Options{Format: "csv", Limit: 2},
			want:     "id\n1\n2",
			wantNote: "note:rows 2+ (limit)",
		},
		{
			name:     "budget cuts whole rows",
			columns:  []string{"id"},
			rows:     [][]any{{int64(1)}, {int64(2)}, {int64(3)}},
			opts:     format.Options{Format: "csv", MaxBytes: 8},
			want:     "id\n1\n2",
			wantNote: "note:rows 2/3 (budget)",
		},
		{
			name:     "budget keeps json valid",
			columns:  []string{"id"},
			rows:     [][]any{{int64(1)}, {int64(2)}},
			opts:     format.Options{Format: "json", MaxBytes: 8},
			want:     `[{"id":1}]`,
			wantNote: "note:rows 1/2 (budget)",
		},
		{
			name:    "floats and bools",
			columns: []string{"n"},
			rows: [][]any{
				{1.0}, {math.Copysign(0, -1)}, {1e17}, {1234567.0}, {1e-5}, {0.1}, {math.NaN()}, {true}, {1e15},
			},
			opts: format.Options{Format: "csv"},
			want: "n\n1.0\n-0.0\n1e+17\n1234567.0\n1e-05\n0.1\nnan\nTrue\n1000000000000000.0",
		},
		{
			name:    "json non-ascii is escaped",
			columns: []string{"t"},
			rows:    [][]any{{"здравствуй"}, {"aéb"}},
			opts:    format.Options{Format: "json"},
			want:    `[{"t":"\u0437\u0434\u0440\u0430\u0432\u0441\u0442\u0432\u0443\u0439"},{"t":"a\u00e9b"}]`,
		},
		{
			name:    "json empty",
			columns: []string{},
			rows:    [][]any{},
			opts:    format.Options{Format: "json"},
			want:    "[]",
		},
		{
			name:    "jsonl empty",
			columns: []string{},
			rows:    [][]any{},
			opts:    format.Options{Format: "jsonl"},
			want:    "",
		},
		{
			name:    "csv header only",
			columns: []string{"a"},
			rows:    [][]any{},
			opts:    format.Options{Format: "csv"},
			want:    "a",
		},
		{
			name:    "csv keeps ragged rows",
			columns: []string{"a"},
			rows:    [][]any{{1, 2}, {"x"}},
			opts:    format.Options{Format: "csv"},
			want:    "a\n1,2\nx",
		},
		{
			name:    "json truncates to shorter row and collapses duplicate names",
			columns: []string{"a", "a"},
			rows:    [][]any{{1, 2}},
			opts:    format.Options{Format: "json"},
			want:    `[{"a":2}]`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := format.Rows(tc.columns, tc.rows, tc.opts)
			if err != nil {
				t.Fatalf("Rows: %v", err)
			}
			if got.Output != tc.want {
				t.Errorf("Rows(%s)\n got: %q\nwant: %q", tc.opts.Format, got.Output, tc.want)
			}
			if got.Note != tc.wantNote {
				t.Errorf("Rows(%s) note = %q, want %q", tc.opts.Format, got.Note, tc.wantNote)
			}
		})
	}
}

func TestRowsUnknownFormat(t *testing.T) {
	if _, err := format.Rows([]string{"a"}, nil, format.Options{Format: "xml"}); err == nil {
		t.Fatal("Rows(xml) returned no error")
	}
}

func TestSchema(t *testing.T) {
	columns := []driver.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPK: true},
		{Name: "account_id", Type: "INTEGER", FK: "accounts.id"},
		{Name: "name", Type: "TEXT"},
	}
	want := "users(id:INTEGER PK, account_id:INTEGER FK->accounts.id, name:TEXT)"
	if got := format.Schema("users", columns); got != want {
		t.Errorf("Schema\n got: %q\nwant: %q", got, want)
	}
}
