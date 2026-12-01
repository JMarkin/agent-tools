package cli

import (
	"slices"
	"testing"
)

// TestSplitSQLComments pins that a skipped comment leaves one space, so tokens never glue.
func TestSplitSQLComments(t *testing.T) {
	for _, test := range []struct {
		name string
		text string
		want []string
	}{
		{name: "block-comment-glues", text: "SELECT/*c*/1", want: []string{"SELECT 1"}},
		{name: "optimizer-hint-dropped", text: "SELECT/*+ INDEX(users) */id FROM users", want: []string{"SELECT id FROM users"}},
		{name: "line-comment", text: "SELECT 1 -- tail\n", want: []string{"SELECT 1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := splitSQL(test.text); !slices.Equal(got, test.want) {
				t.Errorf("splitSQL(%q) = %q, want %q", test.text, got, test.want)
			}
		})
	}
}
