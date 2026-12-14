package driver

import (
	sqldriver "database/sql/driver"
	"reflect"
	"testing"
)

func TestOfflinePostgresColumns(t *testing.T) {
	db := offlineDB(t,
		offlineStep{query: pgForeignKeysSQL, args: []any{"orders"}, columns: "column table ref",
			rows: [][]sqldriver.Value{{"user_id", "users", "id"}}},
		offlineStep{query: pgColumnsSQL, args: []any{"orders", "orders"}, columns: "name type pk",
			rows: [][]sqldriver.Value{{"id", "bigint", true}, {"user_id", "integer", false}, {"note", "text", false}}},
	)
	d := &PostgresDriver{db: db}
	got, err := d.Columns("orders")
	want := []ColumnInfo{
		{Name: "id", Type: "BIGINT", IsPK: true},
		{Name: "user_id", Type: "INTEGER", FK: "users.id"},
		{Name: "note", Type: "TEXT"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Columns = %#v, %v; want %#v", got, err, want)
	}
}

func TestOfflinePostgresIndexes(t *testing.T) {
	d := &PostgresDriver{db: offlineDB(t, offlineStep{
		query: pgIndexesSQL, args: []any{"orders"}, columns: "name unique column",
		rows: [][]sqldriver.Value{{"composite", true, "user,id"}, {"composite", true, "created"}, {"note_idx", false, "note"}},
	})}
	got, err := d.Indexes("orders")
	want := []IndexInfo{
		{Name: "composite", Unique: true, Columns: []string{"user,id", "created"}},
		{Name: "note_idx", Columns: []string{"note"}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Indexes = %#v, %v; want %#v", got, err, want)
	}
}

func TestOfflineClickHouseColumns(t *testing.T) {
	d := &ClickHouseDriver{database: "analytics", db: offlineDB(t,
		offlineStep{query: chPrimaryKeySQL, args: []any{"analytics", "events"}, columns: "name",
			rows: [][]sqldriver.Value{{"time"}, {"tenant"}}},
		offlineStep{query: chColumnsSQL, args: []any{"analytics", "events"}, columns: "name type",
			rows: [][]sqldriver.Value{{"tenant", "UInt64"}, {"payload", "Nullable(String)"}, {"time", "DateTime"}}},
	)}
	got, err := d.Columns("events")
	want := []ColumnInfo{
		{Name: "tenant", Type: "UInt64", IsPK: true},
		{Name: "payload", Type: "Nullable(String)"},
		{Name: "time", Type: "DateTime", IsPK: true},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Columns = %#v, %v; want %#v", got, err, want)
	}
}

func TestOfflineClickHouseIndexes(t *testing.T) {
	d := &ClickHouseDriver{database: "analytics", db: offlineDB(t, offlineStep{
		query: chIndexesSQL, args: []any{"analytics", "events"}, columns: "name expr",
		rows: [][]sqldriver.Value{{"skip_idx", "cityHash64(tenant, payload)"}},
	})}
	got, err := d.Indexes("events")
	want := []IndexInfo{{Name: "skip_idx", Columns: []string{"cityHash64(tenant, payload)"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Indexes = %#v, %v; want %#v", got, err, want)
	}
	fks, err := d.ForeignKeys("events")
	if err != nil || len(fks) != 0 {
		t.Fatalf("ForeignKeys = %v, %v", fks, err)
	}
}

func TestOfflineServerTablesAndCatalog(t *testing.T) {
	for _, engine := range engines[1:] {
		t.Run(engine.name, func(t *testing.T) {
			tablesSQL, catalogSQL := pgTablesSQL, pgCatalogSQL
			tables := [][]sqldriver.Value{{"a"}, {"z"}}
			if engine.name == "clickhouse" {
				tablesSQL, catalogSQL = chTablesSQL, chCatalogSQL
				tables = [][]sqldriver.Value{{"z"}, {"a"}}
			}
			d := engine.build(offlineDB(t,
				offlineStep{query: tablesSQL, columns: "name", rows: tables},
				offlineStep{query: catalogSQL, columns: "kind schema object column type",
					rows: [][]sqldriver.Value{{"table", "app", "empty", nil, nil}, {"view", "app", "v", []byte("id"), "Int64"}}},
			))
			got, err := d.Tables()
			if err != nil || !reflect.DeepEqual(got, []string{"a", "z"}) {
				t.Fatalf("Tables = %v, %v", got, err)
			}
			objects, err := d.Catalog()
			want := []Object{
				{Kind: "table", Schema: "app", Object: "empty"},
				{Kind: "view", Schema: "app", Object: "v", Column: "id", Type: "Int64"},
			}
			if err != nil || !reflect.DeepEqual(objects, want) {
				t.Fatalf("Catalog = %#v, %v; want %#v", objects, err, want)
			}
		})
	}
}
