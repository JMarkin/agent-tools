package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func newConnectCmd() *cobra.Command {
	var alias string
	var readOnly bool
	cmd := &cobra.Command{
		Use:               "connect <url>",
		Short:             "Connect to a database",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeNoFiles,
		RunE: func(cmd *cobra.Command, args []string) error {
			url := args[0]
			if alias == "" {
				alias = defaultAlias(url)
			}
			// A plain re-connect keeps the stored protection; --readonly=false clears it.
			if !cmd.Flags().Changed("readonly") {
				conn, ok, err := lookupCredential(loggerOf(cmd), alias)
				if err != nil {
					return err
				}
				readOnly = ok && conn.ReadOnly
			}
			// The probe opens under the policy it is about to save, so an unusable
			// read-only URL (a SQLite file that does not exist) fails here, not later.
			d, err := driver.Open(url, driver.Options{ReadOnly: readOnly, Log: loggerOf(cmd)})
			if err != nil {
				return dberr.Conn(err)
			}
			name := d.Name()
			if err := d.Close(); err != nil {
				return dberr.Conn(err)
			}
			if err := store.SaveReadOnly(alias, url, name, readOnly); err != nil {
				return err
			}
			loggerOf(cmd).Debugf("saved connection %s (%s)", alias, liblog.URLTarget(url))
			return emit(cmd, "connected:"+alias)
		},
	}
	cmd.Flags().StringVar(&alias, "as", "", "Connection alias")
	cmd.Flags().BoolVar(&readOnly, "readonly", false, "Open this connection read-only")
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
			line := info.Alias + "|" + info.Driver + "|" + store.Redact(info.URL)
			// Appended only when protected, so a writable line stays byte-identical.
			if info.ReadOnly {
				line += "|readonly"
			}
			return emit(cmd, line)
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
