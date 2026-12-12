package cli

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

// benchSQL is the single statement both benchmarks run, so the delta is the recipe
// machinery and not different work behind each path.
const benchSQL = "SELECT 1 AS one"

// benchDriver answers every statement the two paths send: both probes and the limited body.
func benchDriver() *fakeDriver {
	return &fakeDriver{name: "postgres", probes: map[string][][]any{
		"SHOW server_version_num":          {{"160000"}},
		"SELECT extname FROM pg_extension": {{"pgstattuple"}},
		benchSQL + " LIMIT 21":             {{1}},
	}}
}

// dropCalls clears the recorded statements so b.N iterations do not grow the slice.
func (f *fakeDriver) dropCalls() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

// discardCmd renders into no stream, so a benchmark pays the formatting cost only.
func discardCmd() *cobra.Command {
	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	return cmd
}

// benchProject moves the benchmark into an empty project with one recipe file and no user
// recipe directory, so the catalog load is the same on every machine.
func benchProject(tb testing.TB) {
	tb.Helper()
	tb.Chdir(tb.TempDir())
	tb.Setenv("XDG_CONFIG_HOME", tb.TempDir())
	dir := filepath.Join(".jmdb", "recipes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		tb.Fatalf("mkdir %s: %v", dir, err)
	}
	text := "-- name: bench_recipe\n-- engines: postgres\n-- description: Benchmark recipe\n" +
		"-- min_version: 120000\n-- requires: pgstattuple\n\n" + benchSQL + ";\n"
	if err := os.WriteFile(filepath.Join(dir, "bench_recipe.sql"), []byte(text), 0o644); err != nil {
		tb.Fatalf("write bench recipe: %v", err)
	}
}

// BenchmarkRecipeOverhead times the whole run path a recipe adds before the same rendering
// the query command does: catalog load, name resolution, engine gate, both probes, render.
func BenchmarkRecipeOverhead(b *testing.B) {
	benchProject(b)
	opts, err := queryOptions("csv", false, 20)
	if err != nil {
		b.Fatalf("queryOptions: %v", err)
	}
	cmd := discardCmd()
	d := benchDriver()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.dropCalls()
		cat := loadCatalog()
		r, err := resolveRecipe(cat, "bench_recipe")
		if err != nil {
			b.Fatalf("resolveRecipe: %v", err)
		}
		noteOrigin(cmd, r)
		if err := engineRefusal(r, "postgres"); err != nil {
			b.Fatalf("engineRefusal: %v", err)
		}
		if err := preflight(r, d); err != nil {
			b.Fatalf("preflight: %v", err)
		}
		if err := executeRecipe(cmd, d, r, opts); err != nil {
			b.Fatalf("executeRecipe: %v", err)
		}
	}
}

// BenchmarkQueryEquivalent times the same statement through the existing query path, the
// baseline the overhead above is measured against.
func BenchmarkQueryEquivalent(b *testing.B) {
	opts, err := queryOptions("csv", false, 20)
	if err != nil {
		b.Fatalf("queryOptions: %v", err)
	}
	cmd := discardCmd()
	d := benchDriver()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.dropCalls()
		if _, err := runQuery(cmd, d, benchSQL, opts); err != nil {
			b.Fatalf("runQuery: %v", err)
		}
	}
}
