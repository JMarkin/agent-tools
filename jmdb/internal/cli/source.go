package cli

import (
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
)

// sqlSource resolves inline args or --file into the statements to run; inline text stays unsplit.
func sqlSource(cmd *cobra.Command, args []string, file string) ([]string, error) {
	if file == "" {
		if len(args) == 0 {
			return nil, dberr.Usage("requires SQL or --file")
		}
		return []string{strings.Join(args, " ")}, nil
	}
	if len(args) > 0 {
		return nil, dberr.Usage("--file and SQL arguments are exclusive")
	}
	text, err := readSQL(cmd, file)
	if err != nil {
		return nil, err
	}
	statements, err := splitSQL(text)
	if err != nil {
		return nil, dberr.SQL(err)
	}
	if len(statements) == 0 {
		return nil, dberr.Usage("empty SQL input")
	}
	return statements, nil
}

// readSQL reads the whole SQL text; a read failure is the user's mistake, so it is usage.
func readSQL(cmd *cobra.Command, file string) (string, error) {
	if file == "-" {
		text, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return "", dberr.Usage(err.Error())
		}
		return string(text), nil
	}
	text, err := os.ReadFile(file) //nolint:gosec // the path is the user's own --file argument
	if err != nil {
		return "", dberr.Usage(err.Error())
	}
	return string(text), nil
}
