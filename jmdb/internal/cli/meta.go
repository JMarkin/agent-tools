package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
)

func newConnectCmd() *cobra.Command {
	var alias string
	cmd := &cobra.Command{
		Use:               "connect <url>",
		Short:             "Connect to a database",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeNoFiles,
		RunE: func(cmd *cobra.Command, args []string) error {
			url := args[0]
			d, err := driver.Open(url)
			if err != nil {
				return dberr.Conn(err)
			}
			name := d.Name()
			if err := d.Close(); err != nil {
				return dberr.Conn(err)
			}
			if alias == "" {
				alias = defaultAlias(url)
			}
			if err := store.Save(alias, url, name); err != nil {
				return err
			}
			return emit(cmd, "connected:"+alias)
		},
	}
	cmd.Flags().StringVar(&alias, "as", "", "Connection alias")
	return cmd
}

// defaultAlias derives a name: last path segment, no query, no extension.
func defaultAlias(url string) string {
	segments := strings.Split(url, "/")
	last := strings.Split(strings.Split(segments[len(segments)-1], "?")[0], ".")[0]
	if last == "" {
		return "default"
	}
	return last
}

func newUseCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "use <alias>",
		Short:             "Switch active connection",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeUse,
		RunE: func(cmd *cobra.Command, args []string) error {
			switched, err := store.SetActive(args[0])
			if err != nil {
				return err
			}
			if !switched {
				return dberr.NotFound(fmt.Sprintf("connection '%s' not found", args[0]))
			}
			return emit(cmd, "active:"+args[0])
		},
	}
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show active connection status",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, ok, err := active(cmd)
			if err != nil {
				return err
			}
			if !ok {
				return dberr.NoConn()
			}
			return emit(cmd, info.Alias+"|"+info.Driver+"|"+store.Redact(info.URL))
		},
	}
}

func newTablesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tables",
		Short: "List all tables",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				tables, err := d.Tables()
				if err != nil {
					return err
				}
				return emitLines(cmd, tables)
			})
		},
	}
}
