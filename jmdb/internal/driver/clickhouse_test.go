package driver_test

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

// chURL returns the server to test against; stage 5 CI supplies it from docker compose.
func chURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("JMDB_TEST_CH_URL")
	if url == "" {
		t.Skip("JMDB_TEST_CH_URL not set")
	}
	return url
}

func TestClickHouse(t *testing.T) {
	url := chURL(t)
	d, err := driver.Open(url, driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	if got := d.Name(); got != "clickhouse" {
		t.Fatalf("Name() = %q, want clickhouse", got)
	}

	table := "jmdb_ch_events_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	t.Cleanup(func() {
		// Drop must run before the driver closes, and t.Cleanup is LIFO.
		if _, err := d.Exec("DROP TABLE IF EXISTS " + d.Quote(table)); err != nil {
			t.Errorf("drop %s: %v", table, err)
		}
	})
	for i, stmt := range []string{
		"CREATE TABLE " + d.Quote(table) + ` (
			id UInt64,
			name LowCardinality(String),
			amount Nullable(Decimal(10, 2)),
			created DateTime,
			INDEX idx_name name TYPE bloom_filter GRANULARITY 1
		) ENGINE = MergeTree ORDER BY id`,
		"INSERT INTO " + d.Quote(table) + " (id, name, amount, created) VALUES " +
			"(1, 'alice', 9.50, '2024-01-02 03:04:05'), (2, 'bob', NULL, '2024-01-03 00:00:00')",
	} {
		affected, err := d.Exec(stmt)
		if err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
		// The native driver reports no affected rows, matching clickhouse_connect's 0.
		if i == 1 && affected != 0 {
			t.Errorf("Exec INSERT affected = %d, want 0", affected)
		}
	}

	tables, err := d.Tables()
	if err != nil {
		t.Fatalf("Tables: %v", err)
	}
	if !slices.Contains(tables, table) {
		t.Errorf("Tables() = %v, want it to contain %s", tables, table)
	}
	if !slices.IsSorted(tables) {
		t.Errorf("Tables() = %v, want it sorted", tables)
	}

	columns, err := d.Columns(table)
	if err != nil {
		t.Fatalf("Columns: %v", err)
	}
	want := []driver.ColumnInfo{
		{Name: "id", Type: "UInt64", IsPK: true},
		{Name: "name", Type: "LowCardinality(String)"},
		{Name: "amount", Type: "Nullable(Decimal(10, 2))"},
		{Name: "created", Type: "DateTime"},
	}
	if !reflect.DeepEqual(columns, want) {
		t.Errorf("Columns(%s) = %+v, want %+v", table, columns, want)
	}

	indexes, err := d.Indexes(table)
	if err != nil {
		t.Fatalf("Indexes: %v", err)
	}
	wantIndex := "idx_name(name)"
	if len(indexes) != 1 || indexes[0].String() != wantIndex {
		t.Errorf("Indexes(%s) = %v, want %s", table, indexes, wantIndex)
	}

	fks, err := d.ForeignKeys(table)
	if err != nil {
		t.Fatalf("ForeignKeys: %v", err)
	}
	if len(fks) != 0 {
		t.Errorf("ForeignKeys(%s) = %v, want none", table, fks)
	}

	count, err := d.RowCount(table)
	if err != nil {
		t.Fatalf("RowCount: %v", err)
	}
	if count != 2 {
		t.Errorf("RowCount(%s) = %d, want 2", table, count)
	}

	names, rows, err := d.Query("SELECT id, name, created FROM " + d.Quote(table) + " ORDER BY id")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if fmt.Sprint(names) != "[id name created]" {
		t.Errorf("Query columns = %v", names)
	}
	if len(rows) != 2 || fmt.Sprint(rows[0][0]) != "1" || rows[0][1] != "alice" {
		t.Fatalf("Query rows = %v", rows)
	}
	if _, ok := rows[0][2].(time.Time); !ok {
		t.Errorf("DateTime cell = %T, want time.Time", rows[0][2])
	}

	names, rows, err = d.Sample(table, 1)
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if fmt.Sprint(names) != "[id name amount created]" || len(rows) != 1 {
		t.Errorf("Sample = %v %v, want one row of four columns", names, rows)
	}

	// clickhouse-go hands decimals over through driver.Valuer, which drops the scale
	// Python's Decimal keeps.
	_, rows, err = d.Query("SELECT amount FROM " + d.Quote(table) + " ORDER BY id")
	if err != nil {
		t.Fatalf("Query amount: %v", err)
	}
	if len(rows) != 2 || rows[0][0] != "9.50" || rows[1][0] != nil {
		t.Errorf("amount column = %v, want 9.50 then NULL", rows)
	}

	lines, err := d.Explain("SELECT * FROM " + d.Quote(table) + " WHERE id = 1")
	if err != nil {
		t.Fatalf("Explain: %v", err)
	}
	if len(lines) == 0 || !strings.Contains(strings.Join(lines, "\n"), "ReadFromMergeTree") {
		t.Errorf("Explain = %v, want plan lines mentioning ReadFromMergeTree", lines)
	}

	if _, _, err := d.Query("SELECT * FROM no_such_table"); err == nil {
		t.Error("Query on a missing table returned no error")
	}
}

// TestClickHouseReadOnly proves the handshake setting refuses writes with code 164, and records
// the open question from research R5: can a session at readonly=1 raise the setting to 0?
func TestClickHouseReadOnly(t *testing.T) {
	url := chURL(t)

	control, err := driver.Open(url, driver.Options{})
	if err != nil {
		t.Fatalf("Open control: %v", err)
	}
	t.Cleanup(func() {
		if err := control.Close(); err != nil {
			t.Errorf("Close control: %v", err)
		}
	})
	before, err := control.RowCount("users")
	if err != nil {
		t.Fatalf("control RowCount users: %v", err)
	}

	readOnly, err := driver.Open(url, driver.Options{ReadOnly: true})
	if err != nil {
		t.Fatalf("Open read-only: %v", err)
	}
	t.Cleanup(func() {
		if err := readOnly.Close(); err != nil {
			t.Errorf("Close read-only: %v", err)
		}
	})

	names, rows, err := readOnly.Query("SELECT count() FROM " + readOnly.Quote("users"))
	if err != nil {
		t.Fatalf("Query on a read-only connection: %v", err)
	}
	if len(names) != 1 || len(rows) != 1 || fmt.Sprint(rows[0][0]) != fmt.Sprint(before) {
		t.Errorf("Query = %v %v, want one row holding %d", names, rows, before)
	}

	table, insert := "jmdb_ch_ro_"+strconv.FormatInt(time.Now().UnixNano(), 36),
		"INSERT INTO "+readOnly.Quote("users")+" (id, name, email, role) VALUES (999999, 'x', 'x', 'user')"
	for _, stmt := range []string{
		"CREATE TABLE " + readOnly.Quote(table) + " (id UInt64) ENGINE = Memory",
		insert,
	} {
		_, err := readOnly.Exec(stmt)
		if err == nil {
			t.Errorf("Exec %q on a read-only connection succeeded", stmt)
			continue
		}
		if !driver.ReadOnlyViolation("clickhouse", err) {
			t.Errorf("Exec %q error = %v, want code 164", stmt, err)
		}
	}

	// R5: clickhouse-go sends the connection settings with every query, so the SET itself carries
	// readonly=1 and the write after it is refused again. Record the answer the server gave.
	_, setErr := readOnly.Exec("SET readonly = 0")
	t.Logf("SET readonly = 0 on a read-only connection returned: %v", setErr)
	_, retryErr := readOnly.Exec(insert)
	t.Logf("INSERT after SET readonly = 0 returned: %v", retryErr)
	if retryErr == nil {
		t.Error("INSERT succeeded after SET readonly = 0")
	} else if !driver.ReadOnlyViolation("clickhouse", retryErr) {
		t.Errorf("INSERT after SET readonly = 0: error = %v, want code 164", retryErr)
	}

	after, err := control.RowCount("users")
	if err != nil {
		t.Fatalf("control RowCount users after: %v", err)
	}
	if after != before {
		t.Errorf("users row count = %d after the refused writes, want %d", after, before)
	}
	tables, err := control.Tables()
	if err != nil {
		t.Fatalf("control Tables: %v", err)
	}
	if slices.Contains(tables, table) {
		t.Errorf("Tables() = %v, want no %s", tables, table)
	}
}

// TestClickHouseURL pins the URL rules, including the HTTP port refusal, without a server.
func TestClickHouseURL(t *testing.T) {
	opts, err := driver.ClickHouseOptions("clickhouse://alice:s3cret@example.com/shop?secure=true", false)
	if err != nil {
		t.Fatalf("ClickHouseOptions: %v", err)
	}
	if !reflect.DeepEqual(opts.Addr, []string{"example.com:9000"}) {
		t.Errorf("Addr = %v, want the default native port 9000", opts.Addr)
	}
	if opts.Auth.Username != "alice" || opts.Auth.Password != "s3cret" || opts.Auth.Database != "shop" {
		t.Errorf("Auth = %+v", opts.Auth)
	}
	if opts.TLS == nil {
		t.Error("TLS = nil, want a config for secure=true")
	}
	if got := opts.Protocol.String(); got != "native" {
		t.Errorf("Protocol = %q, want native", got)
	}

	opts, err = driver.ClickHouseOptions("clickhouse://example.com:9440?read_timeout=5s&dial_timeout=2s&compress=zstd", false)
	if err != nil {
		t.Fatalf("ClickHouseOptions with params: %v", err)
	}
	if !reflect.DeepEqual(opts.Addr, []string{"example.com:9440"}) {
		t.Errorf("Addr = %v, want example.com:9440", opts.Addr)
	}
	if opts.Auth.Database != "default" {
		t.Errorf("Database = %q, want default", opts.Auth.Database)
	}
	if opts.ReadTimeout != 5*time.Second || opts.DialTimeout != 2*time.Second {
		t.Errorf("timeouts = %v/%v, want 5s/2s", opts.ReadTimeout, opts.DialTimeout)
	}
	if opts.Compression == nil || opts.Compression.Method != clickhouse.CompressionZSTD {
		t.Errorf("Compression = %+v, want zstd", opts.Compression)
	}

	for _, test := range []struct{ url, want string }{
		{"clickhouse://example.com:8123/shop", "port 8123 is HTTP"},
		{"clickhouse://example.com:8443/shop", "port 8443 is HTTP"},
		{"https://example.com:8443/shop", `unsupported scheme "https"`},
	} {
		_, err := driver.ClickHouseOptions(test.url, false)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("ClickHouseOptions(%q) error = %v, want it to contain %q", test.url, err, test.want)
		}
	}
}

func TestClickHouseHooks(t *testing.T) {
	d := &driver.ClickHouseDriver{}
	for _, test := range []struct{ ident, want string }{
		{"events", `"events"`},
		{`we"ird`, `"we""ird"`},
	} {
		if got := d.Quote(test.ident); got != test.want {
			t.Errorf("Quote(%q) = %q, want %q", test.ident, got, test.want)
		}
	}
	for _, test := range []struct{ typ, want string }{
		{"Int32", driver.ClassNumeric},
		{"UInt64", driver.ClassNumeric},
		{"Float64", driver.ClassNumeric},
		{"Decimal(10, 2)", driver.ClassNumeric},
		{"Nullable(UInt8)", driver.ClassNumeric},
		{"LowCardinality(Nullable(String))", driver.ClassText},
		{"Bool", driver.ClassBool},
		{"Nullable(Bool)", driver.ClassBool},
		{"Date", driver.ClassTemporal},
		{"DateTime64(3)", driver.ClassTemporal},
		{"LowCardinality(DateTime)", driver.ClassTemporal},
		{"String", driver.ClassText},
		{"FixedString(8)", driver.ClassText},
		{"UUID", driver.ClassText},
		{"Array(String)", driver.ClassText},
	} {
		if got := d.TypeClass(test.typ); got != test.want {
			t.Errorf("TypeClass(%q) = %q, want %q", test.typ, got, test.want)
		}
	}
}
