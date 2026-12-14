package driver

import (
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"strings"
	"testing"
)

func TestOfflineMetadataFailures(t *testing.T) {
	cases := []struct {
		name      string
		build     func(*sql.DB) Driver
		operation string
		prefix    []offlineStep
		step      offlineStep
	}{
		{"pg-tables", engines[1].build, "Tables", nil, offlineStep{query: pgTablesSQL, columns: "name"}},
		{"pg-fks", engines[1].build, "ForeignKeys", nil, offlineStep{query: pgForeignKeysSQL, args: []any{"items"}, columns: "column table ref"}},
		{"pg-indexes", engines[1].build, "Indexes", nil, offlineStep{query: pgIndexesSQL, args: []any{"items"}, columns: "name unique column"}},
		{"pg-columns", engines[1].build, "Columns", []offlineStep{{query: pgForeignKeysSQL, args: []any{"items"}, columns: "column table ref"}},
			offlineStep{query: pgColumnsSQL, args: []any{"items", "items"}, columns: "name type pk"}},
		{"ch-tables", engines[2].build, "Tables", nil, offlineStep{query: chTablesSQL, columns: "name"}},
		{"ch-indexes", engines[2].build, "Indexes", nil, offlineStep{query: chIndexesSQL, args: []any{"", "items"}, columns: "name expr"}},
		{"ch-columns", engines[2].build, "Columns", []offlineStep{{query: chPrimaryKeySQL, args: []any{"", "items"}, columns: "name"}},
			offlineStep{query: chColumnsSQL, args: []any{"", "items"}, columns: "name type"}},
	}
	for _, tc := range cases {
		for _, mode := range []string{"query", "scan", "iteration"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				step := offlineFailingStep(tc.step, mode)
				steps := append(append([]offlineStep{}, tc.prefix...), step)
				d := tc.build(offlineDB(t, steps...))
				err := offlineOperations(d)[tc.operation]()
				offlineCheckFailure(t, err, mode)
			})
		}
	}
}

func offlineFailingStep(step offlineStep, mode string) offlineStep {
	switch mode {
	case "query":
		step.err = errOffline
	case "scan":
		step.rows = [][]sqldriver.Value{make([]sqldriver.Value, len(strings.Fields(step.columns)))}
	case "iteration":
		step.nextErr = errOffline
	}
	return step
}

func offlineCheckFailure(t *testing.T, err error, mode string) {
	t.Helper()
	if mode == "scan" {
		if err == nil || !strings.Contains(err.Error(), "Scan error") {
			t.Fatalf("got %v, want scan failure", err)
		}
		return
	}
	if !errors.Is(err, errOffline) {
		t.Fatalf("got %v, want scripted failure", err)
	}
}

func TestOfflineColumnsPrerequisiteFailures(t *testing.T) {
	for _, engine := range engines[1:] {
		t.Run(engine.name, func(t *testing.T) {
			step := offlineStep{query: pgForeignKeysSQL, args: []any{"items"}, err: errOffline}
			if engine.name == "clickhouse" {
				step.query, step.args = chPrimaryKeySQL, []any{"", "items"}
			}
			d := engine.build(offlineDB(t, step))
			columns, err := d.Columns("items")
			if columns != nil || !errors.Is(err, errOffline) {
				t.Fatalf("Columns = %v, %v", columns, err)
			}
		})
	}
}

func TestOfflineStatementReadFailures(t *testing.T) {
	for _, engine := range engines {
		for _, operation := range []string{"Query", "Catalog", "RowCount", "Explain"} {
			for _, mode := range []string{"query", "iteration"} {
				t.Run(engine.name+"/"+operation+"/"+mode, func(t *testing.T) {
					step := offlineReadStep(engine.name, operation)
					d := engine.build(offlineDB(t, offlineFailingStep(step, mode)))
					offlineCheckFailure(t, offlineOperations(d)[operation](), mode)
				})
			}
		}
	}
}

func offlineReadStep(engine, operation string) offlineStep {
	switch operation {
	case "Catalog":
		query := map[string]string{"sqlite": sqliteCatalogSQL, "postgres": pgCatalogSQL, "clickhouse": chCatalogSQL}[engine]
		return offlineStep{query: query, columns: "kind schema object column type"}
	case "RowCount":
		query := `SELECT COUNT(*) FROM "items"`
		if engine == "clickhouse" {
			query = `SELECT count() FROM "items"`
		}
		return offlineStep{query: query, columns: "count"}
	case "Explain":
		query, columns := "EXPLAIN SELECT 1", "plan"
		if engine == "sqlite" {
			query, columns = "EXPLAIN QUERY PLAN SELECT 1", "id parent unused detail"
		}
		return offlineStep{query: query, columns: columns}
	default:
		return offlineStep{query: "SELECT 1", columns: "value"}
	}
}
