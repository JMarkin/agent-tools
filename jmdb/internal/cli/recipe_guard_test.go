package cli

import (
	"strings"
	"testing"
)

// TestCheckBodyRefuses pins every body that must never leave the machine: writes at any
// depth, a second statement, and the psql constructs a recipe may not carry.
func TestCheckBodyRefuses(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		want string // substring of the refusal
	}{
		{"two statements", "SELECT 1; SELECT 2", "more than one statement"},
		{"second statement is a write", "SELECT 1; DELETE FROM t", "more than one statement"},
		{"select into", "SELECT * INTO new_table FROM t", `write keyword "into"`},
		{"data modifying cte", "WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d", `write keyword "delete"`},
		{"cte insert", "WITH s AS (SELECT 1) INSERT INTO t SELECT * FROM s", `write keyword "insert"`},
		{"cte three deep", "WITH a AS (SELECT 1), b AS (WITH c AS (SELECT 1) UPDATE t SET x = 1) SELECT * FROM b",
			`write keyword "update"`},
		{"for update", "SELECT * FROM t FOR UPDATE", `write keyword "update"`},
		{"bare column named merge", "SELECT merge FROM t", `write keyword "merge"`},
		{"copy", "COPY t TO STDOUT", "must start with SELECT"},
		{"truncate", "TRUNCATE t", "must start with SELECT"},
		{"psql meta-command", "SELECT 1\n\\d", "psql meta-command"},
		{"psql meta-command at the top", "\\copy t to stdout\nSELECT 1", "psql meta-command"},
		{"bind placeholder", "SELECT * FROM t WHERE id = $1", "bind placeholder"},
		{"psql variable", "SELECT * FROM t WHERE id = :id", "psql variable"},
		{"empty body", "", "no statement"},
		{"whitespace only", " \n\t\n", "no statement"},
		{"comment only", "-- nothing to run here\n", "no statement"},
		{"block comment only", "/* nothing */\n", "no statement"},
		{"unterminated literal", "SELECT 'oops", "unterminated"},
		{"unterminated dollar body", "SELECT $$oops", "unterminated"},
		{"parenthesized select", "(SELECT 1)", "must start with SELECT"},
		{"explain", "EXPLAIN SELECT 1", "must start with SELECT"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := checkBody(test.body)
			if err == nil {
				t.Fatalf("checkBody(%q) = nil, want a refusal", test.body)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("checkBody(%q) = %q, want it to contain %q", test.body, err, test.want)
			}
		})
	}
}

// TestCheckBodyAllows pins the read-only bodies a false positive would break: semicolons
// and keywords inside strings, dollar-quoted bodies, quoted identifiers and comments.
func TestCheckBodyAllows(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{"plain select", "SELECT 1"},
		{"trailing semicolon", "SELECT 1;"},
		{"empty second statement", "SELECT 1;;"},
		{"leading comment", "-- shipped recipe\nSELECT 1"},
		{"leading block comment", "/* generated */ SELECT 1"},
		{"semicolon in a literal", "SELECT 'a;b' AS x"},
		{"semicolon in a dollar body", "SELECT $$ a;b;c $$ AS x"},
		{"keyword in a literal", "SELECT 'insert into t; drop table t' AS x"},
		{"keyword in a dollar body", "SELECT $tag$ delete from t; $tag$ AS x"},
		{"keyword in a comment", "SELECT 1 -- delete this later\n"},
		{"keyword in a block comment", "SELECT /* copy */ 1"},
		{"quoted identifier named merge", `SELECT "merge" FROM t`},
		{"quoted identifier with a semicolon", `SELECT "a;b" FROM t`},
		{"double colon cast", "SELECT '1'::int AS n"},
		{"two double colon casts", "SELECT a::text::int FROM t"},
		{"array subscript", "SELECT con.conkey[1] FROM pg_constraint con"},
		{"cast beside a variable-looking string", "SELECT ':x'::text AS s"},
		{"multiline literal", "SELECT 'a\nb' AS x"},
		{"cte", "WITH x AS (SELECT 1 AS n) SELECT n FROM x"},
		{"table", "TABLE pg_class"},
		{"values", "VALUES (1), (2)"},
		{"real recipe shape", "-- name: pg_x\nSELECT\n    c.relname AS relation\nFROM pg_catalog.pg_class c\n" +
			"WHERE c.relkind = 'r' AND c.relname LIKE 'tenant_%'\nORDER BY 1\nLIMIT 100;\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := checkBody(test.body); err != nil {
				t.Fatalf("checkBody(%q) = %v, want no error", test.body, err)
			}
		})
	}
}

// TestFirstStatementWord pins the keyword a body is judged by.
func TestFirstStatementWord(t *testing.T) {
	for _, test := range []struct{ text, want string }{
		{"SELECT 1", "SELECT"},
		{"  with x as (select 1) select * from x", "WITH"},
		{"table t", "TABLE"},
		{"\n\tvalues (1)", "VALUES"},
		{"delete from t", "DELETE"},
		{"(SELECT 1)", ""},
		{"", ""},
	} {
		if got := firstStatementWord(test.text); got != test.want {
			t.Errorf("firstStatementWord(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

// TestMutationKeyword pins the deny-list in both cases.
func TestMutationKeyword(t *testing.T) {
	for _, test := range []struct {
		word string
		want bool
	}{
		{"delete", true},
		{"DELETE", true},
		{"Into", true},
		{"select", false},
		{"deleted", false},
		{"pg_delete", false},
	} {
		if got := mutationKeyword(test.word); got != test.want {
			t.Errorf("mutationKeyword(%q) = %v, want %v", test.word, got, test.want)
		}
	}
}
