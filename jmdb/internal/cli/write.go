package cli

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

func newExecCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "exec <sql>",
		Short: "Execute a non-SELECT SQL statement",
		Args:  usageArgs(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			statements, err := sqlSource(cmd, args, file)
			if err != nil {
				return err
			}
			return activeDriver(cmd, func(d driver.Driver) error {
				affected, err := execStatements(d, statements)
				if err != nil {
					return err
				}
				return emit(cmd, "affected:"+strconv.FormatInt(affected, 10))
			})
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "Read SQL from a file, - for stdin")
	return cmd
}

// execStatements runs statements in order and stops at the first failure, which it
// reports untouched so no statement body (which may carry credentials) is echoed.
func execStatements(d driver.Driver, statements []string) (int64, error) {
	var total int64
	for _, statement := range statements {
		affected, err := d.Exec(statement)
		if err != nil {
			return 0, err
		}
		total += affected
	}
	return total, nil
}

func newExecFileCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "exec-file <path>",
		Short: "Execute SQL from a file",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			text, err := os.ReadFile(args[0])
			if err != nil {
				return dberr.Usage(err.Error())
			}
			// Split before connecting: a script that cannot be split reaches no database.
			statements, err := splitSQL(string(text))
			if err != nil {
				return dberr.SQL(err)
			}
			return activeDriver(cmd, func(d driver.Driver) error {
				var total int64
				for _, statement := range statements {
					affected, err := d.Exec(statement)
					if err != nil {
						return err
					}
					total += affected
				}
				return emit(cmd, "affected:"+strconv.FormatInt(total, 10))
			})
		},
	}
}

// splitSQL splits on ';' outside '...' literals, $tag$...$tag$ bodies, -- and /* */ comments.
// An unclosed $tag$ body is a syntax error, so a script that cannot be split reaches no
// database. shortcut: comments (optimizer hints included) are dropped, `\` is no escape and
// a ';' inside "ident" still splits; upgrade to a dialect-aware parser when that matters.
func splitSQL(text string) ([]string, error) {
	var (
		statements []string
		current    strings.Builder
	)
	for i := 0; i < len(text); {
		switch {
		case text[i] == '\'':
			i = copyQuoted(&current, text, i)
		case text[i] == '$':
			next, err := copyDollarQuoted(&current, text, i)
			if err != nil {
				return nil, err
			}
			i = next
		case strings.HasPrefix(text[i:], "--"):
			current.WriteByte(' ') // keeps tokens apart when a comment sits between them
			i = skipLineComment(text, i)
		case strings.HasPrefix(text[i:], "/*"):
			current.WriteByte(' ')
			i = skipBlockComment(text, i)
		case text[i] == ';':
			statements = appendStatement(statements, current.String())
			current.Reset()
			i++
		default:
			current.WriteByte(text[i])
			i++
		}
	}
	return appendStatement(statements, current.String()), nil
}

// copyQuoted copies a '...' literal, including ” escapes, and returns the next index.
func copyQuoted(b *strings.Builder, text string, i int) int {
	b.WriteByte(text[i])
	i++
	for i < len(text) {
		if text[i] != '\'' {
			b.WriteByte(text[i])
			i++
			continue
		}
		if i+1 < len(text) && text[i+1] == '\'' {
			b.WriteString("''")
			i += 2
			continue
		}
		b.WriteByte('\'')
		return i + 1
	}
	return i
}

// copyDollarQuoted copies a $$...$$ or $tag$...$tag$ body verbatim; a lone '$' such as the
// $1 placeholder is copied as one byte and never opens a body.
func copyDollarQuoted(b *strings.Builder, text string, i int) (int, error) {
	delim, ok := dollarDelimiter(text, i)
	if !ok {
		b.WriteByte(text[i])
		return i + 1, nil
	}
	end := strings.Index(text[i+len(delim):], delim)
	if end < 0 {
		return 0, fmt.Errorf("unterminated dollar-quoted string %s at byte %d", delim, i)
	}
	stop := i + len(delim) + end + len(delim)
	b.WriteString(text[i:stop])
	return stop, nil
}

// dollarDelimiter reads the $tag$ opener at i; an empty or identifier-shaped tag only.
func dollarDelimiter(text string, i int) (string, bool) {
	j := i + 1
	if j < len(text) && isTagStart(text[j]) {
		j++
		for j < len(text) && isTagByte(text[j]) {
			j++
		}
	}
	if j >= len(text) || text[j] != '$' {
		return "", false
	}
	return text[i : j+1], true
}

func isTagStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isTagByte(c byte) bool {
	return isTagStart(c) || c >= '0' && c <= '9'
}

func skipLineComment(text string, i int) int {
	for i < len(text) && text[i] != '\n' {
		i++
	}
	return i
}

func skipBlockComment(text string, i int) int {
	i += 2
	for i+1 < len(text) && (text[i] != '*' || text[i+1] != '/') {
		i++
	}
	return i + 2
}

func appendStatement(statements []string, current string) []string {
	if statement := strings.TrimSpace(current); statement != "" {
		return append(statements, statement)
	}
	return statements
}
