package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/format"
)

func newSchemaCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "schema [table]",
		Short:             "Show compact schema for one or all tables",
		Args:              usageArgs(cobra.MaximumNArgs(1)),
		ValidArgsFunction: completeTables,
		RunE: func(cmd *cobra.Command, args []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				return runSchema(cmd, d, args)
			})
		},
	}
}

func runSchema(cmd *cobra.Command, d driver.Driver, tables []string) error {
	if len(tables) == 0 {
		all, err := d.Tables()
		if err != nil {
			return err
		}
		tables = all
	}
	for _, table := range tables {
		columns, err := d.Columns(table)
		if err != nil {
			return err
		}
		if err := emit(cmd, format.Schema(table, columns)); err != nil {
			return err
		}
	}
	return nil
}

func newDescribeCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "describe <table>",
		Short:             "Describe a table: row count, indexes, foreign keys",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeTables,
		RunE: func(cmd *cobra.Command, args []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				return runDescribe(cmd, d, args[0])
			})
		},
	}
}

func runDescribe(cmd *cobra.Command, d driver.Driver, table string) error {
	rows, err := d.RowCount(table)
	if err != nil {
		return err
	}
	if err := emit(cmd, "rows:"+strconv.FormatInt(rows, 10)); err != nil {
		return err
	}
	indexes, err := d.Indexes(table)
	if err != nil {
		return err
	}
	if err := emitLines(cmd, indexLines(indexes)); err != nil {
		return err
	}
	fks, err := d.ForeignKeys(table)
	if err != nil {
		return err
	}
	return emitLines(cmd, fkLines(fks))
}

func indexLines(indexes []driver.IndexInfo) []string {
	lines := make([]string, len(indexes))
	for i, index := range indexes {
		lines[i] = "index:" + index.String()
	}
	return lines
}

func fkLines(fks []driver.FKInfo) []string {
	lines := make([]string, len(fks))
	for i, fk := range fks {
		lines[i] = "fk:" + fk.String()
	}
	return lines
}

func newIndexesCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "indexes <table>",
		Short:             "List indexes for a table",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeTables,
		RunE: func(cmd *cobra.Command, args []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				indexes, err := d.Indexes(args[0])
				if err != nil {
					return err
				}
				lines := make([]string, 0, len(indexes))
				for _, index := range indexes {
					lines = append(lines, index.String())
				}
				return emitLines(cmd, lines)
			})
		},
	}
}

func newFKsCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "fks <table>",
		Short:             "List foreign keys for a table",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeTables,
		RunE: func(cmd *cobra.Command, args []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				fks, err := d.ForeignKeys(args[0])
				if err != nil {
					return err
				}
				lines := make([]string, 0, len(fks))
				for _, fk := range fks {
					lines = append(lines, fk.String())
				}
				return emitLines(cmd, lines)
			})
		},
	}
}
