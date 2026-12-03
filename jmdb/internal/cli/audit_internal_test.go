package cli

import (
	"bytes"
	"errors"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

var (
	errBoom  = errors.New("boom")
	errLate  = errors.New("late table failed")
	errFirst = errors.New("early table failed")
)

// fakeDriver records every driver call so a test can prove which SQL runs. Audit calls it
// from many goroutines, so every mutable field is guarded by mu.
type fakeDriver struct {
	name     string
	tables   []string
	columns  map[string][]driver.ColumnInfo
	indexes  map[string][]driver.IndexInfo
	counts   map[string]int64
	probes   map[string][][]any
	probeErr error
	countErr error

	execAffected map[string]int64
	execErr      map[string]error

	mu           sync.Mutex
	calls        []string
	active, peak int

	// Written before the run, read by workers: the hooks below never mutate mid-run.
	barrier      *auditBarrier
	columnsDelay map[string]time.Duration
	columnsErr   map[string]error
}

func (f *fakeDriver) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeDriver) enter() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active++
	if f.active > f.peak {
		f.peak = f.active
	}
}

func (f *fakeDriver) leave() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active--
}

// peakWorkers is the highest number of table reads that overlapped.
func (f *fakeDriver) peakWorkers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.peak
}

func (f *fakeDriver) Name() string            { return f.name }
func (f *fakeDriver) Connect(string) error    { return nil }
func (f *fakeDriver) Close() error            { return nil }
func (f *fakeDriver) TypeClass(string) string { return driver.ClassText }
func (f *fakeDriver) Quote(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func (f *fakeDriver) Tables() ([]string, error) {
	f.record("Tables")
	return f.tables, nil
}

func (f *fakeDriver) Catalog() ([]driver.Object, error) {
	f.record("Catalog")
	return nil, nil
}

// Columns tracks overlap and applies the per-table delay and failure hooks.
func (f *fakeDriver) Columns(table string) ([]driver.ColumnInfo, error) {
	f.record("Columns:" + table)
	f.enter()
	defer f.leave()
	if f.barrier != nil {
		f.barrier.wait()
	}
	time.Sleep(f.columnsDelay[table])
	if err := f.columnsErr[table]; err != nil {
		return nil, err
	}
	return f.columns[table], nil
}

func (f *fakeDriver) Indexes(table string) ([]driver.IndexInfo, error) {
	f.record("Indexes:" + table)
	return f.indexes[table], nil
}

func (f *fakeDriver) ForeignKeys(table string) ([]driver.FKInfo, error) {
	f.record("ForeignKeys:" + table)
	return nil, nil
}

func (f *fakeDriver) RowCount(table string) (int64, error) {
	f.record("RowCount:" + table)
	if f.countErr != nil {
		return 0, f.countErr
	}
	return f.counts[table], nil
}

func (f *fakeDriver) Query(query string) (columns []string, rows [][]any, err error) {
	f.record("Query:" + query)
	if f.probeErr != nil {
		return nil, nil, f.probeErr
	}
	return []string{"1"}, f.probes[query], nil
}

func (f *fakeDriver) Exec(query string) (int64, error) {
	f.record("Exec:" + query)
	if err := f.execErr[query]; err != nil {
		return 0, err
	}
	return f.execAffected[query], nil
}

func (f *fakeDriver) Sample(string, int) (columns []string, rows [][]any, err error) {
	return nil, nil, nil
}

func (f *fakeDriver) Explain(string) ([]string, error) { return nil, nil }

// probeQuery builds the presence probe a test expects the audit to issue.
func probeQuery(d driver.Driver, table string) string {
	return "SELECT 1 FROM " + d.Quote(table) + " LIMIT 1"
}

func hasCall(calls []string, prefix string) bool {
	for _, call := range calls {
		if strings.HasPrefix(call, prefix) {
			return true
		}
	}
	return false
}

func runAuditOn(t *testing.T, d driver.Driver) (string, error) {
	t.Helper()
	return runAuditLimit(t, d, defaultAuditConnections)
}

func runAuditLimit(t *testing.T, d driver.Driver, limit int) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	err := runAudit(cmd, d, limit)
	return out.String(), err
}

// plainTables builds an engine-agnostic driver whose tables are empty and hold a primary
// key, so the report is exactly one "empty:<table>" line per table.
func plainTables(tables ...string) *fakeDriver {
	d := &fakeDriver{name: "postgres", tables: tables, columns: map[string][]driver.ColumnInfo{}}
	for _, table := range tables {
		d.columns[table] = pkColumns()
	}
	return d
}

// columnsOrder lists the tables whose Columns was read, in call order.
func columnsOrder(calls []string) []string {
	var order []string
	for _, call := range calls {
		if table, ok := strings.CutPrefix(call, "Columns:"); ok {
			order = append(order, table)
		}
	}
	return order
}

// wantEmptyReport builds the baseline report for plainTables output.
func wantEmptyReport(tables ...string) string {
	lines := make([]string, len(tables))
	for i, table := range tables {
		lines[i] = "empty:" + table
	}
	return strings.Join(lines, "\n") + "\n"
}

func pkColumns() []driver.ColumnInfo {
	return []driver.ColumnInfo{{Name: "id", Type: "INTEGER", IsPK: true}}
}

func TestRunAuditSkipsForeignKeysCall(t *testing.T) {
	posts := "posts"
	d := &fakeDriver{
		name:    "postgres",
		tables:  []string{posts},
		columns: map[string][]driver.ColumnInfo{posts: pkColumns()},
		indexes: map[string][]driver.IndexInfo{posts: {{Name: "idx_posts_id", Columns: []string{"id"}}}},
		probes:  map[string][][]any{},
	}
	d.probes[probeQuery(d, posts)] = [][]any{{int64(1)}}

	out, err := runAuditOn(t, d)
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if out != "ok:no issues found\n" {
		t.Errorf("stdout = %q, want clean report", out)
	}
	if hasCall(d.calls, "ForeignKeys") {
		t.Errorf("calls = %v, want no ForeignKeys call", d.calls)
	}
	if hasCall(d.calls, "RowCount") {
		t.Errorf("calls = %v, want no RowCount call on an indexed table", d.calls)
	}
	if !hasCall(d.calls, "Query:"+probeQuery(d, posts)) {
		t.Errorf("calls = %v, want the presence probe", d.calls)
	}
}

func TestAuditRowsRouting(t *testing.T) {
	for _, test := range []struct {
		name    string
		indexes []driver.IndexInfo
		want    string
	}{
		{name: "user-index-probes", indexes: []driver.IndexInfo{{Name: "idx_x"}}, want: "Query:SELECT 1 FROM \"t\" LIMIT 1"},
		{name: "autoindex-counts", indexes: []driver.IndexInfo{{Name: "sqlite_autoindex_t_1"}}, want: "RowCount:t"},
		{name: "no-index-counts", want: "RowCount:t"},
	} {
		t.Run(test.name, func(t *testing.T) {
			d := &fakeDriver{
				name:    "postgres",
				tables:  []string{"t"},
				columns: map[string][]driver.ColumnInfo{"t": pkColumns()},
				indexes: map[string][]driver.IndexInfo{"t": test.indexes},
				counts:  map[string]int64{"t": 5},
				probes:  map[string][][]any{`SELECT 1 FROM "t" LIMIT 1`: {{int64(1)}}},
			}
			if _, err := runAuditOn(t, d); err != nil {
				t.Fatalf("runAudit: %v", err)
			}
			if !hasCall(d.calls, test.want) {
				t.Errorf("calls = %v, want %q", d.calls, test.want)
			}
			other := "RowCount:t"
			if strings.HasPrefix(test.want, "RowCount") {
				other = `Query:SELECT 1 FROM "t" LIMIT 1`
			}
			if hasCall(d.calls, other) {
				t.Errorf("calls = %v, want no %q", d.calls, other)
			}
		})
	}
}

func TestAuditAutoindexOnlyKeepsExactCount(t *testing.T) {
	d := &fakeDriver{
		name:    "sqlite",
		tables:  []string{"big"},
		columns: map[string][]driver.ColumnInfo{"big": pkColumns()},
		indexes: map[string][]driver.IndexInfo{"big": {{Name: "sqlite_autoindex_big_1"}}},
		counts:  map[string]int64{"big": 1500},
	}
	out, err := runAuditOn(t, d)
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if want := "no_index:big(1500 rows)\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestAuditProbeReportsEmptyTable(t *testing.T) {
	d := &fakeDriver{
		name:    "postgres",
		tables:  []string{"empty_log"},
		columns: map[string][]driver.ColumnInfo{"empty_log": pkColumns()},
		indexes: map[string][]driver.IndexInfo{"empty_log": {{Name: "idx_empty"}}},
		probes:  map[string][][]any{},
	}
	out, err := runAuditOn(t, d)
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if want := "empty:empty_log\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestAuditTableQuotedName(t *testing.T) {
	table := `we"ird`
	for _, test := range []struct {
		name    string
		engine  string
		wantErr bool
	}{
		{name: "sqlite-rejected", engine: "sqlite", wantErr: true},
		{name: "postgres-allowed", engine: "postgres"},
	} {
		t.Run(test.name, func(t *testing.T) {
			d := &fakeDriver{
				name:    test.engine,
				tables:  []string{table},
				columns: map[string][]driver.ColumnInfo{table: pkColumns()},
				indexes: map[string][]driver.IndexInfo{table: {{Name: "idx_weird"}}},
				probes:  map[string][][]any{},
			}
			_, err := runAuditOn(t, d)
			if test.wantErr {
				if err == nil {
					t.Fatal("runAudit: want an error, got nil")
				}
				if hasCall(d.calls, "Columns:"+table) || hasCall(d.calls, "Query:") {
					t.Errorf("calls = %v, want no table-specific SQL before the name is rejected", d.calls)
				}
				return
			}
			if err != nil {
				t.Fatalf("runAudit: %v", err)
			}
			if !hasCall(d.calls, "Query:"+probeQuery(d, table)) {
				t.Errorf("calls = %v, want the quoted probe %q", d.calls, probeQuery(d, table))
			}
		})
	}
}

func TestRunAuditPropagatesErrors(t *testing.T) {
	indexed := map[string][]driver.IndexInfo{"t": {{Name: "idx_t"}}}
	for _, test := range []struct {
		name string
		fake *fakeDriver
	}{
		{name: "probe", fake: &fakeDriver{probeErr: errBoom, indexes: indexed}},
		{name: "count", fake: &fakeDriver{countErr: errBoom}},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.fake.name = "postgres"
			test.fake.tables = []string{"t"}
			test.fake.columns = map[string][]driver.ColumnInfo{"t": pkColumns()}
			if test.fake.indexes == nil {
				test.fake.indexes = map[string][]driver.IndexInfo{}
			}
			test.fake.probes = map[string][][]any{}

			out, err := runAuditOn(t, test.fake)
			if !errors.Is(err, errBoom) {
				t.Fatalf("error = %v, want %v", err, errBoom)
			}
			if out != "" {
				t.Errorf("stdout = %q, want no partial report", out)
			}
		})
	}
}

func TestAuditConnectionsFlagValidation(t *testing.T) {
	t.Setenv("JMDB_URL", "")
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{name: "zero", args: []string{"audit", "--connections", "0"}, want: "error:usage|invalid --connections 0: want 1-32"},
		{name: "too-many", args: []string{"audit", "--connections", "33"}, want: "error:usage|invalid --connections 33: want 1-32"},
		{name: "not-a-number", args: []string{"audit", "--connections", "many"}, want: "invalid argument"},
	} {
		t.Run(test.name, func(t *testing.T) {
			// A missing connection would be no_conn (3), so usage (2) proves no DB work.
			err := executeRoot(t, test.args...)
			if err == nil {
				t.Fatal("execute: want a usage error, got nil")
			}
			if code := dberr.Code(err); code != dberr.CodeUsage {
				t.Fatalf("code = %d, want %d (error %v)", code, dberr.CodeUsage, err)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %q, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestAuditConnectionsFlagScope(t *testing.T) {
	root := newRoot(nil, &bytes.Buffer{})
	var found bool
	for _, cmd := range root.Commands() {
		flag := cmd.Flags().Lookup("connections")
		if cmd.Name() == "audit" {
			found = true
			if flag == nil {
				t.Fatal("audit has no --connections flag")
			}
			if flag.DefValue != "4" {
				t.Errorf("--connections default = %q, want 4", flag.DefValue)
			}
			continue
		}
		if flag != nil {
			t.Errorf("%s also has --connections", cmd.Name())
		}
	}
	if !found {
		t.Fatal("root has no audit command")
	}
}

// auditBarrier holds every arriving worker until n arrived, so overlap is observable. The
// timeout turns a worker shortfall into a failed assertion instead of a hung test.
type auditBarrier struct {
	n    int
	mu   sync.Mutex
	seen int
	open chan struct{}
}

func newAuditBarrier(n int) *auditBarrier {
	return &auditBarrier{n: n, open: make(chan struct{})}
}

func (b *auditBarrier) wait() {
	b.mu.Lock()
	b.seen++
	if b.seen == b.n {
		close(b.open)
	}
	b.mu.Unlock()
	select {
	case <-b.open:
	case <-time.After(2 * time.Second):
	}
}

func TestAuditWorkersOverlap(t *testing.T) {
	tables := []string{"a", "b", "c", "d"}
	d := plainTables(tables...)
	d.barrier = newAuditBarrier(len(tables))

	out, err := runAuditLimit(t, d, len(tables))
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if got := d.peakWorkers(); got != len(tables) {
		t.Errorf("peak workers = %d, want all %d tables reading at once", got, len(tables))
	}
	if want := wantEmptyReport(tables...); out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestAuditWorkersNeverExceedLimit(t *testing.T) {
	tables := []string{"a", "b", "c", "d", "e", "f"}
	d := plainTables(tables...)
	d.barrier = newAuditBarrier(3)

	out, err := runAuditLimit(t, d, 3)
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if got := d.peakWorkers(); got != 3 {
		t.Errorf("peak workers = %d, want exactly the limit 3", got)
	}
	if want := wantEmptyReport(tables...); out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestAuditLimitOneStaysSerial(t *testing.T) {
	tables := []string{"a", "b", "c"}
	d := plainTables(tables...)

	if _, err := runAuditLimit(t, d, 1); err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if got := d.peakWorkers(); got != 1 {
		t.Errorf("peak workers = %d, want a single serial reader", got)
	}
	if got := strings.Join(columnsOrder(d.calls), ","); got != "a,b,c" {
		t.Errorf("read order = %q, want table order", got)
	}
}

func TestAuditLimitAboveTableCount(t *testing.T) {
	tables := []string{"a", "b"}
	d := plainTables(tables...)
	d.barrier = newAuditBarrier(len(tables))

	out, err := runAuditLimit(t, d, maxAuditConnections)
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if got := d.peakWorkers(); got != len(tables) {
		t.Errorf("peak workers = %d, want %d (one per table)", got, len(tables))
	}
	if want := wantEmptyReport(tables...); out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestAuditNoTablesStartsNoWorkers(t *testing.T) {
	d := plainTables()

	out, err := runAuditLimit(t, d, maxAuditConnections)
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if out != "ok:no issues found\n" {
		t.Errorf("stdout = %q, want the clean report", out)
	}
	if got := d.peakWorkers(); got != 0 {
		t.Errorf("peak workers = %d, want none without tables", got)
	}
	if got := strings.Join(d.calls, ","); got != "Tables" {
		t.Errorf("calls = %q, want only the table listing", got)
	}
}

func TestAuditKeepsTableOrderWhenWorkersFinishOutOfOrder(t *testing.T) {
	tables := []string{"a", "b", "c"}
	d := plainTables(tables...)
	d.columnsDelay = map[string]time.Duration{
		"a": 60 * time.Millisecond,
		"b": 30 * time.Millisecond,
	}

	out, err := runAuditLimit(t, d, len(tables))
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if want := wantEmptyReport(tables...); out != want {
		t.Errorf("stdout = %q, want baseline order %q", out, want)
	}
}

func TestAuditLowestIndexErrorWinsAndStopsScheduling(t *testing.T) {
	d := plainTables("a", "b", "c")
	d.columnsErr = map[string]error{"a": errLate, "b": errFirst}
	d.columnsDelay = map[string]time.Duration{"a": 60 * time.Millisecond}

	out, err := runAuditLimit(t, d, 2)
	if !errors.Is(err, errLate) {
		t.Fatalf("error = %v, want the index-0 failure %v (b failed first)", err, errLate)
	}
	if out != "" {
		t.Errorf("stdout = %q, want no partial report", out)
	}
	if got := strings.Join(columnsOrder(d.calls), ","); strings.Contains(got, "c") {
		t.Errorf("read order = %q, want no work for c after the failure", got)
	}
}

func TestAuditRepeatedFailuresLeaveNoWorkers(t *testing.T) {
	before := runtime.NumGoroutine()
	for range 20 {
		d := plainTables("a", "b", "c", "d")
		d.columnsErr = map[string]error{"a": errBoom}
		if _, err := runAuditLimit(t, d, len(d.tables)); !errors.Is(err, errBoom) {
			t.Fatalf("runAudit: error = %v, want %v", err, errBoom)
		}
	}
	// wg.Done precedes goroutine exit, so allow a bounded settle window.
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before {
		if time.Now().After(deadline) {
			t.Fatalf("goroutines = %d, want at most the %d from before the runs",
				runtime.NumGoroutine(), before)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// executeRoot runs one invocation through the real command tree.
func executeRoot(t *testing.T, args ...string) error {
	t.Helper()
	var out bytes.Buffer
	root := newRoot(nil, &out)
	root.SetArgs(args)
	return root.Execute()
}
