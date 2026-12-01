package cli

import (
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

func newExecCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "exec <sql>",
		Short: "Execute a non-SELECT SQL statement",
		Args:  usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				affected, err := d.Exec(strings.Join(args, " "))
				if err != nil {
					return err
				}
				return emit(cmd, "affected:"+strconv.FormatInt(affected, 10))
			})
		},
	}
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
			return activeDriver(cmd, func(d driver.Driver) error {
				var total int64
				for _, statement := range splitSQL(string(text)) {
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

// splitSQL splits on ';' outside '...' literals, -- and /* */ comments.
// shortcut: comments (optimizer hints included) are dropped and `\` is not an escape,
// both fixed only by a dialect-aware parser.
func splitSQL(text string) []string {
	var (
		statements []string
		current    strings.Builder
	)
	for i := 0; i < len(text); {
		switch {
		case text[i] == '\'':
			i = copyQuoted(&current, text, i)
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
	return appendStatement(statements, current.String())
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
