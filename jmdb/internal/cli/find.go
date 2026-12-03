package cli

import (
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/format"
)

// findColumns is the result header every engine and format shares.
var findColumns = []string{"kind", "schema", "object", "column", "type"}

// findQuery is one search: the pattern plus the rows it is allowed to match.
type findQuery struct {
	pattern string
	tables  bool
	columns bool
}

func newFindCmd() *cobra.Command {
	var (
		outFormat   string
		limit       int
		pretty      bool
		onlyTables  bool
		onlyColumns bool
	)
	cmd := &cobra.Command{
		Use:   "find <pattern>",
		Short: "Find tables, views and columns by name",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if onlyTables && onlyColumns {
				return dberr.Usage("--tables and --columns are exclusive")
			}
			opts, err := queryOptions(outFormat, pretty, limit)
			if err != nil {
				return err
			}
			query := findQuery{pattern: args[0], tables: !onlyColumns, columns: !onlyTables}
			return activeDriver(cmd, func(d driver.Driver) error {
				return runFind(cmd, d, query, opts)
			})
		},
	}
	cmd.Flags().BoolVar(&onlyTables, "tables", false, "Match table and view names only")
	cmd.Flags().BoolVar(&onlyColumns, "columns", false, "Match column names only")
	cmd.Flags().StringVarP(&outFormat, "format", "f", "csv", "Output format: csv, tsv, json, jsonl")
	_ = cmd.RegisterFlagCompletionFunc("format", completeFormat)
	cmd.Flags().IntVar(&limit, "limit", 20, "Max rows (0=unlimited)")
	cmd.Flags().BoolVar(&pretty, "pretty", false, "Indent json/jsonl output")
	return cmd
}

// runFind renders the matches as a normal result set, so find shares the query commands'
// limit, byte budget and truncation notes instead of inventing an output shape.
func runFind(cmd *cobra.Command, d driver.Driver, query findQuery, opts format.Options) error {
	objects, err := d.Catalog()
	if err != nil {
		return err
	}
	_, err = renderResult(cmd, findColumns, matchObjects(objects, query), opts)
	return err
}

// findHit is one matched catalog row before it becomes a result row.
type findHit struct {
	kind, schema, object, column, typ string
}

// matchObjects matches in Go, once for every engine: % _ and * are literal characters,
// which SQL LIKE would read as wildcards with per-dialect escaping.
func matchObjects(objects []driver.Object, query findQuery) [][]any {
	needle := strings.ToLower(query.pattern)
	hits := make([]findHit, 0, 8)
	seen := make(map[string]bool, len(objects))
	for _, object := range objects {
		// One catalog row per column, so an object match is emitted once, on its first row.
		key := object.Schema + "\x00" + object.Object
		if query.tables && !seen[key] && containsFold(object.Object, needle) {
			seen[key] = true
			hits = append(hits, findHit{kind: object.Kind, schema: object.Schema, object: object.Object})
		}
		if query.columns && object.Column != "" && containsFold(object.Column, needle) {
			hits = append(hits, findHit{
				kind: "column", schema: object.Schema, object: object.Object,
				column: object.Column, typ: object.Type,
			})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].less(hits[j]) })
	rows := make([][]any, len(hits))
	for i, hit := range hits {
		rows[i] = hit.cells()
	}
	return rows
}

func containsFold(name, loweredNeedle string) bool {
	return strings.Contains(strings.ToLower(name), loweredNeedle)
}

// less orders object matches before column matches, then schema, object and column.
func (h findHit) less(other findHit) bool {
	if h.rank() != other.rank() {
		return h.rank() < other.rank()
	}
	if h.schema != other.schema {
		return h.schema < other.schema
	}
	if h.object != other.object {
		return h.object < other.object
	}
	return h.column < other.column
}

// rank puts tables and views first; 0 is returned by the zero value of the kind column.
func (h findHit) rank() int {
	if h.kind == "column" {
		return 1
	}
	return 0
}

func (h findHit) cells() []any {
	return []any{h.kind, h.schema, h.object, h.column, h.typ}
}
