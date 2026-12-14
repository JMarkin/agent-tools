package driver

import (
	sqldriver "database/sql/driver"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestOfflineServerStatements(t *testing.T) {
	for _, engine := range engines[1:] {
		t.Run(engine.name, func(t *testing.T) {
			countSQL, random := `SELECT COUNT(*) FROM "a""b"`, "RANDOM()"
			if engine.name == "clickhouse" {
				countSQL, random = `SELECT count() FROM "a""b"`, "rand()"
			}
			d := engine.build(offlineDB(t,
				offlineStep{query: countSQL, columns: "count", rows: [][]sqldriver.Value{{int64(7)}}},
				offlineStep{query: `UPDATE "a""b" SET id = 1`, exec: true, affected: 3},
				offlineStep{query: `SELECT * FROM "a""b" ORDER BY ` + random + ` LIMIT 2`, columns: "id payload",
					rows: [][]sqldriver.Value{{int64(1), []byte("hello")}, {int64(2), nil}}},
				offlineStep{query: "EXPLAIN SELECT 1", columns: "node cost", rows: [][]sqldriver.Value{{"scan", int64(4)}, {"end", nil}}},
			))
			count, err := d.RowCount(`a"b`)
			if err != nil || count != 7 {
				t.Fatalf("RowCount = %d, %v", count, err)
			}
			affected, err := d.Exec(`UPDATE "a""b" SET id = 1`)
			if err != nil || affected != 3 {
				t.Fatalf("Exec = %d, %v", affected, err)
			}
			cols, rows, err := d.Sample(`a"b`, 2)
			want := [][]any{{int64(1), "hello"}, {int64(2), nil}}
			if err != nil || !reflect.DeepEqual(cols, []string{"id", "payload"}) || !reflect.DeepEqual(rows, want) {
				t.Fatalf("Sample = %v, %#v, %v", cols, rows, err)
			}
			lines, err := d.Explain("SELECT 1")
			if err != nil || !reflect.DeepEqual(lines, []string{"scan | 4", "end | "}) {
				t.Fatalf("Explain = %v, %v", lines, err)
			}
		})
	}
}

func TestOfflinePostgresTimestampUTC(t *testing.T) {
	stamp := time.Date(2025, 1, 2, 3, 4, 5, 0, time.FixedZone("offset", 3*3600))
	d := &PostgresDriver{db: offlineDB(t, offlineStep{query: "SELECT stamp, label", columns: "stamp label",
		rows: [][]sqldriver.Value{{stamp, "unchanged"}}})}
	cols, rows, err := d.Query("SELECT stamp, label")
	want := [][]any{{stamp.UTC(), "unchanged"}}
	if err != nil || !reflect.DeepEqual(cols, []string{"stamp", "label"}) || !reflect.DeepEqual(rows, want) {
		t.Fatalf("Query = %v, %#v, %v; want %#v", cols, rows, err, want)
	}
}

func TestOfflineClickHouseDecimalQuery(t *testing.T) {
	d := &ClickHouseDriver{db: offlineDB(t, offlineStep{
		query: "SELECT amount, optional, count FROM prices", columns: "amount optional count",
		types: []string{"Decimal(12, 4)", "Nullable(Decimal(12, 2))", "UInt64"},
		rows:  [][]sqldriver.Value{{"1.2", nil, int64(3)}, {"2", "3.4", int64(4)}},
	})}
	cols, rows, err := d.Query("SELECT amount, optional, count FROM prices")
	want := [][]any{{"1.2000", nil, int64(3)}, {"2.0000", "3.40", int64(4)}}
	if err != nil || !reflect.DeepEqual(cols, []string{"amount", "optional", "count"}) || !reflect.DeepEqual(rows, want) {
		t.Fatalf("Query = %v, %#v, %v; want %#v", cols, rows, err, want)
	}
}

func TestOfflineExecResults(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine.name, func(t *testing.T) {
			d := engine.build(offlineDB(t,
				offlineStep{query: "UPDATE items SET n = 1", exec: true, err: errOffline},
				offlineStep{query: "UPDATE items SET n = 1", exec: true, affectedErr: errOffline},
				offlineStep{query: "UPDATE items SET n = 1", exec: true, affected: -1},
			))
			for range 2 {
				n, err := d.Exec("UPDATE items SET n = 1")
				if n != 0 || !errors.Is(err, errOffline) {
					t.Fatalf("Exec = %d, %v; want scripted failure", n, err)
				}
			}
			n, err := d.Exec("UPDATE items SET n = 1")
			if n != 0 || err != nil {
				t.Fatalf("negative RowsAffected: Exec = %d, %v", n, err)
			}
		})
	}
}

func TestOfflinePostgresReadOnlyBeginFailure(t *testing.T) {
	d := &PostgresDriver{db: offlineDB(t), readOnly: true}
	for name, run := range offlineOperations(d) {
		if name != "Query" && name != "Exec" && name != "Explain" && name != "Sample" {
			continue
		}
		if err := run(); !errors.Is(err, errOffline) {
			t.Errorf("%s = %v, want begin failure", name, err)
		}
	}
}
