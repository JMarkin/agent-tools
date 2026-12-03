package cli

import "testing"

// TestApplyLimit pins that a statement which already constrains its result never gets a
// second limit, and that an appended one lands before a trailing comment.
func TestApplyLimit(t *testing.T) {
	const limit = 20
	for _, test := range []struct {
		name  string
		sql   string
		want  string
		added bool
	}{
		{
			name:  "no-limit",
			sql:   "SELECT * FROM t",
			want:  "SELECT * FROM t LIMIT 20",
			added: true,
		},
		{
			name: "limit",
			sql:  "SELECT * FROM t LIMIT 5",
			want: "SELECT * FROM t LIMIT 5",
		},
		{
			name: "limit-offset",
			sql:  "SELECT * FROM t LIMIT 5 OFFSET 10",
			want: "SELECT * FROM t LIMIT 5 OFFSET 10",
		},
		{
			name: "limit-line-comment",
			sql:  "SELECT * FROM t LIMIT 5 -- tail",
			want: "SELECT * FROM t LIMIT 5 -- tail",
		},
		{
			name: "limit-block-comment",
			sql:  "SELECT * FROM t LIMIT 5 /* tail */",
			want: "SELECT * FROM t LIMIT 5 /* tail */",
		},
		{
			name: "comment-mentions-limit",
			sql:  "SELECT * FROM t LIMIT 5 -- do not raise the limit",
			want: "SELECT * FROM t LIMIT 5 -- do not raise the limit",
		},
		{
			name:  "trailing-line-comment",
			sql:   "SELECT * FROM t -- note",
			want:  "SELECT * FROM t LIMIT 20 -- note",
			added: true,
		},
		{
			name:  "trailing-block-comment",
			sql:   "SELECT * FROM t /*+ INDEX(t) */",
			want:  "SELECT * FROM t LIMIT 20 /*+ INDEX(t) */",
			added: true,
		},
		{
			name:  "limit-in-subquery",
			sql:   "SELECT * FROM (SELECT * FROM t LIMIT 5)",
			want:  "SELECT * FROM (SELECT * FROM t LIMIT 5) LIMIT 20",
			added: true,
		},
		{
			name:  "limit-in-string-literal",
			sql:   "SELECT * FROM t WHERE note = 'limit 5'",
			want:  "SELECT * FROM t WHERE note = 'limit 5' LIMIT 20",
			added: true,
		},
		{
			name:  "limit-in-escaped-string-literal",
			sql:   "SELECT * FROM t WHERE note = 'it''s a limit 5'",
			want:  "SELECT * FROM t WHERE note = 'it''s a limit 5' LIMIT 20",
			added: true,
		},
		{
			name:  "limit-in-double-quoted-identifier",
			sql:   `SELECT "limit" FROM t`,
			want:  `SELECT "limit" FROM t LIMIT 20`,
			added: true,
		},
		{
			name:  "limit-in-backtick-identifier",
			sql:   "SELECT `limit` FROM `t`",
			want:  "SELECT `limit` FROM `t` LIMIT 20",
			added: true,
		},
		{
			name:  "column-named-limit",
			sql:   "SELECT limit FROM t",
			want:  "SELECT limit FROM t LIMIT 20",
			added: true,
		},
		{
			name:  "limit-all-offset",
			sql:   "SELECT * FROM t LIMIT ALL OFFSET 3",
			want:  "SELECT * FROM t LIMIT ALL OFFSET 3",
			added: false,
		},
		{
			name:  "trailing-semicolon",
			sql:   "SELECT 1;",
			want:  "SELECT 1 LIMIT 20",
			added: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, added := applyLimit(test.sql, limit)
			if got != test.want {
				t.Errorf("applyLimit(%q) = %q, want %q", test.sql, got, test.want)
			}
			if added != test.added {
				t.Errorf("applyLimit(%q) added = %v, want %v", test.sql, added, test.added)
			}
		})
	}
}

// TestApplyLimitUnlimited pins that -limit 0 leaves the statement untouched.
func TestApplyLimitUnlimited(t *testing.T) {
	if got, added := applyLimit("SELECT 1 ;", 0); got != "SELECT 1" || added {
		t.Errorf("applyLimit(-limit 0) = %q, %v, want %q, false", got, added, "SELECT 1")
	}
}

// TestApplyLimitSkipsDollarQuotedBodies covers the PostgreSQL forms the scanner
// must not mistake for a clause: a LIMIT inside $$…$$ or $tag$…$tag$ is text.
func TestApplyLimitSkipsDollarQuotedBodies(t *testing.T) {
	const limit = 20
	for _, test := range []struct {
		name string
		sql  string
		want string
	}{
		{
			name: "untagged body",
			sql:  "SELECT $$LIMIT 10$$",
			want: "SELECT $$LIMIT 10$$ LIMIT 20",
		},
		{
			name: "tagged body",
			sql:  "SELECT $tag$ LIMIT 10; $tag$",
			want: "SELECT $tag$ LIMIT 10; $tag$ LIMIT 20",
		},
		{
			name: "limit after the body",
			sql:  "SELECT $$a$$ LIMIT 5",
			want: "SELECT $$a$$ LIMIT 5",
		},
		{
			name: "escape string",
			sql:  `SELECT E'it\'s LIMIT 10'`,
			want: `SELECT E'it\'s LIMIT 10' LIMIT 20`,
		},
		{
			name: "positional parameter is not a body",
			sql:  "SELECT * FROM t LIMIT $1",
			want: "SELECT * FROM t LIMIT $1",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, _ := applyLimit(test.sql, limit); got != test.want {
				t.Fatalf("applyLimit(%q) = %q, want %q", test.sql, got, test.want)
			}
		})
	}
}
