package cli

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/format"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
)

func newProfileCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "profile <table>",
		Short:             "Profile a table: distinct values, nulls, min/max/avg per column",
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeTables,
		RunE: func(cmd *cobra.Command, args []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				return runProfile(cmd, d, args[0])
			})
		},
	}
}

func runProfile(cmd *cobra.Command, d driver.Driver, table string) error {
	total, err := d.RowCount(table)
	if err != nil {
		return err
	}
	if err := emit(cmd, "rows:"+strconv.FormatInt(total, 10)); err != nil {
		return err
	}
	if total == 0 {
		return nil
	}
	columns, err := d.Columns(table)
	if err != nil {
		return err
	}
	for _, column := range columns {
		line, err := profileColumn(d, table, column, total)
		if err != nil {
			return err
		}
		if err := emit(cmd, line); err != nil {
			return err
		}
	}
	return nil
}

func newSnapCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "snap",
		Short: "Full database snapshot: schema + ERD + column profiles. One command, full context.",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				return runSnap(cmd, d)
			})
		},
	}
}

func runSnap(cmd *cobra.Command, d driver.Driver) error {
	tables, err := d.Tables()
	if err != nil {
		return err
	}
	var relations []string
	for _, table := range tables {
		relation, err := snapTable(cmd, d, table)
		if err != nil {
			return err
		}
		relations = append(relations, relation...)
	}
	return emitERD(cmd, relations)
}

func snapTable(cmd *cobra.Command, d driver.Driver, table string) ([]string, error) {
	columns, err := d.Columns(table)
	if err != nil {
		return nil, err
	}
	total, err := d.RowCount(table)
	if err != nil {
		return nil, err
	}
	line := format.Schema(table, columns) + " [" + strconv.FormatInt(total, 10) + "]"
	if err := emit(cmd, line); err != nil {
		return nil, err
	}
	if total > 0 {
		if err := emitProfiles(cmd, d, table, columns, total); err != nil {
			return nil, err
		}
	}
	return tableRelations(d, table)
}

func emitProfiles(cmd *cobra.Command, d driver.Driver, table string, columns []driver.ColumnInfo, total int64) error {
	for _, column := range columns {
		if column.IsPK {
			continue
		}
		profile, err := profileColumn(d, table, column, total)
		if err != nil {
			return err
		}
		if err := emit(cmd, "  "+profile); err != nil {
			return err
		}
	}
	return nil
}

func newERDCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "erd",
		Short: "Show entity-relationship diagram in compact text",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return activeDriver(cmd, func(d driver.Driver) error {
				return runERD(cmd, d)
			})
		},
	}
}

func runERD(cmd *cobra.Command, d driver.Driver) error {
	tables, err := d.Tables()
	if err != nil {
		return err
	}
	var relations []string
	for _, table := range tables {
		line, err := erdTable(d, table)
		if err != nil {
			return err
		}
		if err := emit(cmd, line); err != nil {
			return err
		}
		relation, err := tableRelations(d, table)
		if err != nil {
			return err
		}
		relations = append(relations, relation...)
	}
	return emitERD(cmd, relations)
}

func erdTable(d driver.Driver, table string) (string, error) {
	columns, err := d.Columns(table)
	if err != nil {
		return "", err
	}
	total, err := d.RowCount(table)
	if err != nil {
		return "", err
	}
	names := make([]string, len(columns))
	for i, column := range columns {
		names[i] = column.Name
	}
	return table + "(" + strings.Join(names, ", ") + ") [" + strconv.FormatInt(total, 10) + "]", nil
}

func newAuditCmd() *cobra.Command {
	var connections int
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Find structural issues: missing PKs, indexes, phantom FKs",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Bounds checked before the connection so a bad flag never opens a database.
			if connections < minAuditConnections || connections > maxAuditConnections {
				return dberr.Usage(fmt.Sprintf("invalid --connections %d: want %d-%d",
					connections, minAuditConnections, maxAuditConnections))
			}
			return activeDriverLimited(cmd, connections, func(d driver.Driver) error {
				return runAudit(cmd, d, connections)
			})
		},
	}
	cmd.Flags().IntVar(&connections, "connections", defaultAuditConnections,
		"Parallel table reads (SQLite always reads serially with 1)")
	return cmd
}

const (
	defaultAuditConnections = 4
	minAuditConnections     = 1
	maxAuditConnections     = 32
)

// runAudit reports every audit finding in table order.
func runAudit(cmd *cobra.Command, d driver.Driver, limit int) error {
	tables, err := d.Tables()
	if err != nil {
		return err
	}
	issues, err := auditTables(d, tables, limit)
	if err != nil {
		return err
	}
	if len(issues) == 0 {
		return emit(cmd, "ok:no issues found")
	}
	return emitLines(cmd, issues)
}

// auditTables reads the tables with bounded workers and returns findings in table order.
// The lowest-index failure wins and discards every finding, so nothing partial is emitted.
func auditTables(d driver.Driver, tables []string, limit int) ([]string, error) {
	batch := auditBatch{
		d:      d,
		tables: tables,
		known:  stringSet(tables),
		found:  make([][]string, len(tables)),
		failed: make([]error, len(tables)),
	}
	batch.run(auditWorkers(d.Name(), len(tables), limit))
	if err := firstError(batch.failed); err != nil {
		return nil, err
	}
	return flattenIssues(batch.found), nil
}

// auditWorkers caps concurrency at the table count; SQLite keeps its single connection
// serial, and no tables means no goroutine.
func auditWorkers(engine string, tables, limit int) int {
	if tables == 0 {
		return 0
	}
	if engine == "sqlite" {
		return 1
	}
	return max(1, min(limit, tables))
}

// auditBatch is one parallel audit: a slot per table, written only by the worker that
// claimed its index, so no two goroutines share an element.
type auditBatch struct {
	d      driver.Driver
	tables []string
	known  map[string]bool
	found  [][]string
	failed []error

	mu   sync.Mutex
	next int
	stop bool
}

// run starts workers goroutines and waits for all of them, so no worker outlives the call.
func (b *auditBatch) run(workers int) {
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.work()
		}()
	}
	wg.Wait()
}

// work drains the queue; leaving on a failure lets the other claimed indices finish.
func (b *auditBatch) work() {
	for {
		index, ok := b.claim()
		if !ok {
			return
		}
		found, err := auditTable(b.d, b.tables[index], b.known)
		if err != nil {
			b.failed[index] = err
			b.stopScheduling()
			return
		}
		b.found[index] = found
	}
}

// claim hands out the next table index; it reports false once a failure stops scheduling.
func (b *auditBatch) claim() (int, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stop || b.next >= len(b.tables) {
		return 0, false
	}
	index := b.next
	b.next++
	return index, true
}

func (b *auditBatch) stopScheduling() {
	b.mu.Lock()
	b.stop = true
	b.mu.Unlock()
}

// firstError returns the failure at the lowest table index, matching the serial order.
func firstError(failed []error) error {
	for _, err := range failed {
		if err != nil {
			return err
		}
	}
	return nil
}

// flattenIssues walks the slots in table order, so output never depends on timing.
func flattenIssues(found [][]string) []string {
	var issues []string
	for _, perTable := range found {
		issues = append(issues, perTable...)
	}
	return issues
}

func newDiffCmd() *cobra.Command {
	var fromAlias, toAlias string
	cmd := &cobra.Command{
		Use:   "diff",
		Short: "Compare schemas between two connections",
		Args:  usageArgs(cobra.NoArgs),
		// Named return so a failed Close is reported when nothing else failed.
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			if fromAlias == "" {
				return dberr.Usage(`required flag(s) "from" not set`)
			}
			if toAlias == "" {
				return dberr.Usage(`required flag(s) "to" not set`)
			}
			from, err := openSaved(fromAlias)
			if err != nil {
				return err
			}
			defer func() { err = closeInto(err, from) }()
			to, err := openSaved(toAlias)
			if err != nil {
				return err
			}
			defer func() { err = closeInto(err, to) }()
			return diffSchemas(cmd, from, to)
		},
	}
	cmd.Flags().StringVar(&fromAlias, "from", "", "Source connection alias")
	cmd.Flags().StringVar(&toAlias, "to", "", "Target connection alias")
	return cmd
}

// openSaved opens one saved connection, reporting an unknown alias.
// shortcut: errors here bypass readOnlyRefusal, fine while diff/erd only read metadata.
func openSaved(alias string) (driver.Driver, error) {
	conn, ok, err := store.Lookup(alias)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, dberr.NotFound(fmt.Sprintf("connection '%s' not found", alias))
	}
	d, err := driver.Open(conn.URL, driver.Options{ReadOnly: conn.ReadOnly})
	if err != nil {
		return nil, dberr.Conn(err)
	}
	return d, nil
}

// closeInto keeps the first failure: a close error must not hide a real one.
func closeInto(err error, d driver.Driver) error {
	if closeErr := d.Close(); closeErr != nil && err == nil {
		return dberr.Conn(closeErr)
	}
	return err
}

func diffSchemas(cmd *cobra.Command, from, to driver.Driver) error {
	fromTables, err := from.Tables()
	if err != nil {
		return err
	}
	toTables, err := to.Tables()
	if err != nil {
		return err
	}
	fromSet, toSet := stringSet(fromTables), stringSet(toTables)

	added, err := emitSchemas(cmd, setDiff(toSet, fromSet), to, "+")
	if err != nil {
		return err
	}
	removed, err := emitSchemas(cmd, setDiff(fromSet, toSet), from, "-")
	if err != nil {
		return err
	}
	changed, err := emitColumnChanges(cmd, setCommon(fromSet, toSet), from, to)
	if err != nil {
		return err
	}
	if added+removed+changed > 0 {
		return nil
	}
	return emit(cmd, "ok:schemas are identical")
}

// emitSchemas prints one prefixed schema per table and reports how many it printed.
func emitSchemas(cmd *cobra.Command, tables []string, d driver.Driver, prefix string) (int, error) {
	for _, table := range tables {
		columns, err := d.Columns(table)
		if err != nil {
			return 0, err
		}
		if err := emit(cmd, prefix+format.Schema(table, columns)); err != nil {
			return 0, err
		}
	}
	return len(tables), nil
}

func emitColumnChanges(cmd *cobra.Command, tables []string, from, to driver.Driver) (int, error) {
	changed := 0
	for _, table := range tables {
		changes, err := columnChanges(from, to, table)
		if err != nil {
			return changed, err
		}
		if len(changes) == 0 {
			continue
		}
		if err := emit(cmd, "~"+table+": "+strings.Join(changes, ", ")); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}

func columnChanges(from, to driver.Driver, table string) ([]string, error) {
	fromColumns, err := from.Columns(table)
	if err != nil {
		return nil, err
	}
	toColumns, err := to.Columns(table)
	if err != nil {
		return nil, err
	}
	fromIndex, fromSet := columnLookup(fromColumns)
	toIndex, toSet := columnLookup(toColumns)

	var changes []string
	for _, name := range setDiff(toSet, fromSet) {
		changes = append(changes, "+"+name+":"+toIndex[name].Type)
	}
	for _, name := range setDiff(fromSet, toSet) {
		changes = append(changes, "-"+name)
	}
	for _, name := range setCommon(fromSet, toSet) {
		before, after := fromIndex[name], toIndex[name]
		if before.Type == after.Type && before.IsPK == after.IsPK && before.FK == after.FK {
			continue
		}
		changes = append(changes, "~"+name+":"+typeLabel(before)+"->"+typeLabel(after))
	}
	return changes, nil
}

func typeLabel(column driver.ColumnInfo) string {
	if column.IsPK {
		return column.Type + "PK"
	}
	return column.Type
}

func columnLookup(columns []driver.ColumnInfo) (index map[string]driver.ColumnInfo, set map[string]bool) {
	index = make(map[string]driver.ColumnInfo, len(columns))
	set = make(map[string]bool, len(columns))
	for _, column := range columns {
		index[column.Name] = column
		set[column.Name] = true
	}
	return index, set
}

func stringSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

// setDiff returns the names of a missing from b, sorted.
func setDiff(a, b map[string]bool) []string {
	diff := make([]string, 0, len(a))
	for name := range a {
		if !b[name] {
			diff = append(diff, name)
		}
	}
	sort.Strings(diff)
	return diff
}

// setCommon returns the names present in both, sorted.
func setCommon(a, b map[string]bool) []string {
	common := make([]string, 0, len(a))
	for name := range a {
		if b[name] {
			common = append(common, name)
		}
	}
	sort.Strings(common)
	return common
}

func auditTable(d driver.Driver, table string, known map[string]bool) ([]string, error) {
	// SQLite RowCount inlines the name unquoted, so such a name cannot be counted safely.
	if d.Name() == "sqlite" && strings.Contains(table, `"`) {
		return nil, fmt.Errorf("sqlite table name %q contains a double quote", table)
	}
	columns, err := d.Columns(table)
	if err != nil {
		return nil, err
	}
	indexes, err := d.Indexes(table)
	if err != nil {
		return nil, err
	}
	total, err := auditRows(d, table, indexes)
	if err != nil {
		return nil, err
	}

	issues := structuralIssues(table, columns, indexes, total)
	return append(issues, phantomFKs(table, columns, known)...), nil
}

// auditRows counts rows only where no_index prints the number; everywhere else one
// fetched row answers the emptiness question, and unknownRows means "non-empty".
func auditRows(d driver.Driver, table string, indexes []driver.IndexInfo) (int64, error) {
	if userIndexes(indexes) == 0 {
		return d.RowCount(table)
	}
	_, rows, err := d.Query("SELECT 1 FROM " + d.Quote(table) + " LIMIT 1")
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return unknownRows, nil
}

// unknownRows marks a table known to hold rows whose exact count is not needed.
const unknownRows int64 = -1

// structuralIssues reports problems visible without looking at other tables.
func structuralIssues(table string, columns []driver.ColumnInfo, indexes []driver.IndexInfo, total int64) []string {
	var issues []string
	if !hasPK(columns) {
		issues = append(issues, "no_pk:"+table)
	}
	if total == 0 {
		issues = append(issues, "empty:"+table)
	}
	if total > 1000 && userIndexes(indexes) == 0 {
		issues = append(issues, fmt.Sprintf("no_index:%s(%d rows)", table, total))
	}
	return issues
}

func hasPK(columns []driver.ColumnInfo) bool {
	for _, column := range columns {
		if column.IsPK {
			return true
		}
	}
	return false
}

// userIndexes counts indexes the schema author created, not autoindexes.
func userIndexes(indexes []driver.IndexInfo) int {
	count := 0
	for _, index := range indexes {
		if !strings.HasPrefix(index.Name, "sqlite_autoindex") {
			count++
		}
	}
	return count
}

// phantomFKs reports <x>_id columns with no declared FK that still name a real table.
// Columns carries the FK annotation already, so no separate ForeignKeys call is needed.
func phantomFKs(table string, columns []driver.ColumnInfo, known map[string]bool) []string {
	var issues []string
	for _, column := range columns {
		if !strings.HasSuffix(column.Name, "_id") || column.FK != "" {
			continue
		}
		if target := fkTarget(column.Name, known); target != "" {
			issues = append(issues, "phantom_fk:"+table+"."+column.Name+"->"+target)
		}
	}
	return issues
}

// fkTarget resolves a column name to a table; the plural wins when both exist.
func fkTarget(columnName string, known map[string]bool) string {
	base := strings.TrimSuffix(columnName, "_id")
	if known[base+"s"] {
		return base + "s"
	}
	if known[base] {
		return base
	}
	return ""
}

// profileColumn picks the summary per type: values for low cardinality, min/max/avg
// for numeric, a sample otherwise, in that order.
func profileColumn(d driver.Driver, table string, column driver.ColumnInfo, totalRows int64) (string, error) {
	quotedTable, quotedColumn := d.Quote(table), d.Quote(column.Name)
	distinct, nulls, err := columnStats(d, quotedTable, quotedColumn)
	if err != nil {
		return "", err
	}

	parts := []string{column.Name + ":" + column.Type, "distinct=" + strconv.FormatInt(distinct, 10)}
	if nulls > 0 {
		parts = append(parts, "nulls="+strconv.FormatInt(nulls, 10))
	}
	if distinct == 0 {
		return strings.Join(parts, " "), nil
	}
	summary, err := columnSummary(d, column, quotedTable, quotedColumn, distinct, totalRows)
	if err != nil {
		return "", err
	}
	if summary == "" {
		return strings.Join(parts, " "), nil
	}
	return strings.Join(append(parts, summary), " "), nil
}

func columnStats(d driver.Driver, quotedTable, quotedColumn string) (distinct, nulls int64, err error) {
	_, rows, err := d.Query("SELECT COUNT(DISTINCT " + quotedColumn +
		"), SUM(CASE WHEN " + quotedColumn + " IS NULL THEN 1 ELSE 0 END) FROM " + quotedTable)
	if err != nil {
		return 0, 0, err
	}
	if len(rows) == 0 {
		return 0, 0, nil
	}
	return cellInt(rows[0][0]), cellInt(rows[0][1]), nil
}

func columnSummary(d driver.Driver, column driver.ColumnInfo, quotedTable, quotedColumn string, distinct, totalRows int64) (string, error) {
	switch {
	case distinct <= 20 && totalRows > 0:
		return valuesSummary(d, quotedTable, quotedColumn)
	case d.TypeClass(column.Type) == driver.ClassNumeric:
		return numericSummary(d, quotedTable, quotedColumn)
	default:
		return sampleSummary(d, quotedTable, quotedColumn)
	}
}

func valuesSummary(d driver.Driver, quotedTable, quotedColumn string) (string, error) {
	_, values, err := d.Query("SELECT " + quotedColumn + ", COUNT(*) FROM " + quotedTable +
		" WHERE " + quotedColumn + " IS NOT NULL GROUP BY " + quotedColumn +
		" ORDER BY COUNT(*) DESC LIMIT 20")
	if err != nil {
		return "", err
	}
	return "values=[" + strings.Join(countPairs(values), ",") + "]", nil
}

func numericSummary(d driver.Driver, quotedTable, quotedColumn string) (string, error) {
	_, stats, err := d.Query("SELECT MIN(" + quotedColumn + "), MAX(" + quotedColumn +
		"), ROUND(AVG(" + quotedColumn + "), 2) FROM " + quotedTable +
		" WHERE " + quotedColumn + " IS NOT NULL")
	if err != nil {
		return "", err
	}
	if len(stats) == 0 {
		return "", nil
	}
	return "min=" + format.Value(stats[0][0]) +
		" max=" + format.Value(stats[0][1]) +
		" avg=" + format.Value(stats[0][2]), nil
}

func sampleSummary(d driver.Driver, quotedTable, quotedColumn string) (string, error) {
	_, samples, err := d.Query("SELECT DISTINCT " + quotedColumn + " FROM " + quotedTable +
		" WHERE " + quotedColumn + " IS NOT NULL LIMIT 3")
	if err != nil {
		return "", err
	}
	return "sample=[" + strings.Join(firstCells(samples), ",") + "]", nil
}

// cellInt reads a COUNT/SUM cell; a sum over no rows is NULL and counts as zero.
// ClickHouse reports counts as uint64, hence the second case.
func cellInt(value any) int64 {
	switch number := value.(type) {
	case int64:
		return number
	case uint64:
		if number > math.MaxInt64 {
			return math.MaxInt64
		}
		return int64(number)
	}
	return 0
}

// countPairs renders "value=count" rows from the distribution query.
func countPairs(rows [][]any) []string {
	pairs := make([]string, len(rows))
	for i, row := range rows {
		pairs[i] = format.Value(row[0]) + "=" + format.Value(row[1])
	}
	return pairs
}

func firstCells(rows [][]any) []string {
	cells := make([]string, len(rows))
	for i, row := range rows {
		cells[i] = format.Value(row[0])
	}
	return cells
}

// tableRelations renders one "parent -< child.column" line per foreign key.
func tableRelations(d driver.Driver, table string) ([]string, error) {
	fks, err := d.ForeignKeys(table)
	if err != nil {
		return nil, err
	}
	relations := make([]string, len(fks))
	for i, fk := range fks {
		relations[i] = fk.RefTable + " -< " + table + "." + fk.Column
	}
	return relations, nil
}

func emitERD(cmd *cobra.Command, relations []string) error {
	if len(relations) == 0 {
		return nil
	}
	if err := emit(cmd, "---"); err != nil {
		return err
	}
	return emitLines(cmd, relations)
}
