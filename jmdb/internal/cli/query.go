package cli

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/format"
)

// limitSuffix matches a trailing LIMIT clause; stringLiterals are blanked before the match.
var (
	limitSuffix    = regexp.MustCompile(`(?i)\bLIMIT\s+\d+\s*$`)
	stringLiterals = regexp.MustCompile(`'(?:[^'\\]|\\.)*'`)
)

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

// applyLimit appends LIMIT unless the statement already ends with one; the bool reports the append.
func applyLimit(sql string, limit int) (string, bool) {
	sql = strings.TrimRight(sql, " \t\r\n;")
	if limit <= 0 || limitSuffix.MatchString(stringLiterals.ReplaceAllLiteralString(sql, "''")) {
		return sql, false
	}
	return fmt.Sprintf("%s LIMIT %d", sql, limit), true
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
				countSQL := `SELECT COUNT(*) FROM "` + args[0] + `" WHERE ` + args[1]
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
