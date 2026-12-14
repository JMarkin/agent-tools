package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/format"
)

// statementScan is what one pass over a statement learned about its limit clause.
type statementScan struct {
	limited bool // a top-level LIMIT is already present
	end     int  // offset just past the last token that is neither whitespace nor comment
}

func newQueryCmd(use, short string) *cobra.Command {
	var (
		outFormat string
		limit     int
		pretty    bool
		file      string
	)
	cmd := &cobra.Command{
		Use:   use + " <sql>",
		Short: short,
		Args:  usageArgs(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts, err := queryOptions(outFormat, pretty, limit)
			if err != nil {
				return err
			}
			statements, err := sqlSource(cmd, args, file)
			if err != nil {
				return err
			}
			// Concatenated JSON arrays are not one document, so json takes a single statement.
			if opts.Format == "json" && len(statements) > 1 {
				return dberr.Usage("-f json supports one statement, use -f jsonl")
			}
			loggerOf(cmd).Debugf("query: %d statement(s), format=%s, limit=%d, pretty=%t",
				len(statements), opts.Format, opts.Limit, opts.Pretty)
			return activeDriver(cmd, func(d driver.Driver) error {
				return runStatements(cmd, d, statements, opts)
			})
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "Read SQL from a file, - for stdin")
	cmd.Flags().StringVarP(&outFormat, "format", "f", "csv", "Output format: csv, tsv, json, jsonl")
	// Registered in this constructor so q and query both get it; the flag exists, so no error.
	_ = cmd.RegisterFlagCompletionFunc("format", completeFormat)
	cmd.Flags().IntVar(&limit, "limit", 20, "Max rows (0=unlimited)")
	cmd.Flags().BoolVar(&pretty, "pretty", false, "Indent json/jsonl output")
	return cmd
}

// queryOptions validates -f/--pretty and reads the output budget for this invocation.
func queryOptions(outFormat string, pretty bool, limit int) (format.Options, error) {
	switch outFormat {
	case "csv", "tsv", "json", "jsonl":
	default:
		return format.Options{}, dberr.Usage("invalid format: " + outFormat)
	}
	if pretty && outFormat != "json" && outFormat != "jsonl" {
		return format.Options{}, dberr.Usage("--pretty requires -f json or -f jsonl")
	}
	budget, err := budgetFromEnv()
	if err != nil {
		return format.Options{}, err
	}
	return format.Options{Format: outFormat, Pretty: pretty, MaxBytes: budget, Limit: limit}, nil
}

// runStatements renders each statement in order and stops at the first failure.
func runStatements(cmd *cobra.Command, d driver.Driver, statements []string, opts format.Options) error {
	budget := opts.MaxBytes // one cap per invocation: each statement spends what is left
	for i, statement := range statements {
		written, err := runQuery(cmd, d, statement, opts)
		if err != nil {
			return err
		}
		if budget <= 0 {
			continue
		}
		budget -= written
		if budget > 0 {
			opts.MaxBytes = budget
			continue
		}
		if skipped := len(statements) - i - 1; skipped > 0 {
			report(cmd.ErrOrStderr(), fmt.Sprintf("note:budget spent, %d statements skipped", skipped))
		}
		return nil
	}
	return nil
}

// runQuery executes one statement and returns the bytes it wrote to stdout.
func runQuery(cmd *cobra.Command, d driver.Driver, sql string, opts format.Options) (int, error) {
	// The probe row only tells us more rows exist when we added the LIMIT ourselves.
	probe := 0 // no probe row when the user asked for unlimited
	if opts.Limit > 0 {
		probe = opts.Limit + 1
	}
	sql, limited := applyLimit(sql, probe)
	if !limited {
		opts.Limit = 0
	}
	columns, rows, err := d.Query(sql)
	if err != nil {
		return 0, err
	}
	return renderResult(cmd, columns, rows, opts)
}

// renderResult writes the table to stdout and the truncation note to stderr, keeping
// stdout parseable; it returns the bytes written to stdout.
func renderResult(cmd *cobra.Command, columns []string, rows [][]any, opts format.Options) (int, error) {
	result, err := format.Rows(columns, rows, opts)
	if err != nil {
		return 0, err
	}
	if result.Note != "" {
		report(cmd.ErrOrStderr(), result.Note)
	}
	if err := emit(cmd, result.Output); err != nil {
		return 0, err
	}
	return len(result.Output) + 1, nil
}

// applyLimit appends LIMIT unless the statement already limits itself; the bool reports
// the append. A trailing comment is kept after the appended clause.
func applyLimit(sql string, limit int) (string, bool) {
	sql = strings.TrimRight(sql, " \t\r\n;")
	if limit <= 0 {
		return sql, false
	}
	scan := scanStatement(sql)
	if scan.limited {
		return sql, false
	}
	head := strings.TrimRight(sql[:scan.end], " \t\r\n;")
	return head + fmt.Sprintf(" LIMIT %d", limit) + sql[scan.end:], true
}

func scanStatement(sql string) statementScan {
	s := scanner{sql: sql}
	s.walk()
	return s.scan
}

// scanner walks a statement once, tracking quoted regions, comments and nesting.
type scanner struct {
	sql   string
	i     int
	depth int
	scan  statementScan
}

func (s *scanner) walk() {
	for s.i < len(s.sql) {
		switch {
		case s.atComment():
			s.skipComment()
		case s.atDollar():
			s.skipDollarQuoted()
		case s.atQuote():
			s.skipQuoted(s.sql[s.i], s.atEscapeString())
		case s.sql[s.i] == '(' || s.sql[s.i] == ')':
			s.paren()
		case asciiSpace(s.sql[s.i]):
			s.i++
		default:
			s.token()
		}
	}
}

func (s *scanner) atComment() bool {
	if s.i+1 >= len(s.sql) {
		return false
	}
	next := s.sql[s.i : s.i+2]
	return next == "--" || next == "/*"
}

func (s *scanner) skipComment() {
	if s.sql[s.i+1] == '-' {
		s.i = skipLineComment(s.sql, s.i)
		return
	}
	s.i = skipBlockComment(s.sql, s.i)
}

// atQuote tells whether a quoted region starts at the cursor.
func (s *scanner) atQuote() bool {
	c := s.sql[s.i]
	return c == '\'' || c == '"' || c == '`'
}

// atEscapeString reports a PostgreSQL E'...' literal, where a backslash escapes.
func (s *scanner) atEscapeString() bool {
	if s.i < 2 || s.sql[s.i] != '\'' {
		return false
	}
	prev := s.sql[s.i-1]
	if prev != 'E' && prev != 'e' {
		return false
	}
	return s.i < 2 || !isWordByte(s.sql[s.i-2])
}

// atDollar reports a PostgreSQL dollar-quoted string opener, $$ or $tag$.
func (s *scanner) atDollar() bool {
	if s.sql[s.i] != '$' {
		return false
	}
	end := strings.IndexByte(s.sql[s.i+1:], '$')
	return end >= 0
}

// skipDollarQuoted passes one $tag$...$tag$ string; an unterminated opener takes
// the rest of the statement, since nothing inside it can be a clause.
func (s *scanner) skipDollarQuoted() {
	tagEnd := strings.IndexByte(s.sql[s.i+1:], '$')
	delim := s.sql[s.i : s.i+tagEnd+2]
	rest := s.sql[s.i+len(delim):]
	end := strings.Index(rest, delim)
	if end < 0 {
		s.i = len(s.sql)
		s.scan.end = s.i
		return
	}
	s.i += len(delim) + end + len(delim)
	s.scan.end = s.i
}

// skipQuoted passes a '...' literal or a "..." / `...` identifier, honoring the
// doubled delimiter that escapes it and, in an E'...' literal, the backslash.
func (s *scanner) skipQuoted(quote byte, escape bool) {
	s.i++
	for s.i < len(s.sql) {
		if escape && s.sql[s.i] == '\\' {
			s.i += 2
			continue
		}
		if s.sql[s.i] != quote {
			s.i++
			continue
		}
		if s.i+1 < len(s.sql) && s.sql[s.i+1] == quote {
			s.i += 2
			continue
		}
		s.i++
		break
	}
	s.scan.end = s.i
}

func (s *scanner) paren() {
	if s.sql[s.i] == '(' {
		s.depth++
	} else {
		s.depth = max(s.depth-1, 0)
	}
	s.scan.end = s.i + 1
	s.i++
}

// token passes one bare byte; a LIMIT at depth 0 that starts a count is the clause.
func (s *scanner) token() {
	if s.depth == 0 && s.atWord("LIMIT") && s.countOperand() {
		s.scan.limited = true
	}
	s.scan.end = s.i + 1
	s.i++
}

// atWord reports whether word sits at the cursor as a whole word, folded.
func (s *scanner) atWord(word string) bool {
	end := s.i + len(word)
	if end > len(s.sql) || !strings.EqualFold(s.sql[s.i:end], word) {
		return false
	}
	if s.i > 0 && isWordByte(s.sql[s.i-1]) {
		return false
	}
	return end == len(s.sql) || !isWordByte(s.sql[end])
}

// countOperand separates the LIMIT clause from an identifier that merely has its name.
func (s *scanner) countOperand() bool {
	rest := strings.TrimLeft(s.sql[min(s.i+len("LIMIT"), len(s.sql)):], " \t\r\n")
	if rest == "" {
		return false
	}
	if c := rest[0]; c >= '0' && c <= '9' || strings.IndexByte("?:$@(", c) >= 0 {
		return true
	}
	return len(rest) >= 3 && strings.EqualFold(rest[:3], "ALL") && (len(rest) == 3 || !isWordByte(rest[3]))
}

func isWordByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func asciiSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func newSampleCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "sample <table> [n]",
		Short:             "Show N random rows from a table",
		Args:              usageArgs(cobra.RangeArgs(1, 2)),
		ValidArgsFunction: completeTables,
		RunE: func(cmd *cobra.Command, args []string) error {
			count := 5
			if len(args) == 2 {
				parsed, err := strconv.Atoi(args[1])
				if err != nil {
					return dberr.Usage("invalid row count: " + args[1])
				}
				count = parsed
			}
			return activeDriver(cmd, func(d driver.Driver) error {
				columns, rows, err := d.Sample(args[0], count)
				if err != nil {
					return err
				}
				budget, err := budgetFromEnv()
				if err != nil {
					return err
				}
				_, err = renderResult(cmd, columns, rows, format.Options{Format: "csv", MaxBytes: budget})
				return err
			})
		},
	}
}

func newCountCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "count <table> [where]",
		Short:             "Count rows in a table, optionally with WHERE clause",
		Args:              usageArgs(cobra.RangeArgs(1, 2)),
		ValidArgsFunction: completeTables,
		RunE: func(cmd *cobra.Command, args []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				if len(args) == 1 {
					rows, err := d.RowCount(args[0])
					if err != nil {
						return err
					}
					return emit(cmd, strconv.FormatInt(rows, 10))
				}
				countSQL := "SELECT COUNT(*) FROM " + d.Quote(args[0]) + " WHERE " + args[1]
				columns, rows, err := d.Query(countSQL)
				if err != nil {
					return err
				}
				if len(rows) == 0 || len(rows[0]) != len(columns) {
					return dberr.SQL(fmt.Errorf("count returned no rows"))
				}
				return emit(cmd, fmt.Sprint(rows[0][0]))
			})
		},
	}
}
