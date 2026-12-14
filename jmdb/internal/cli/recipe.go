package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/format"
)

// newRecipeCmd is the recipe family parent: run needs a connection, list and show never do.
func newRecipeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "recipe",
		Short: "List, show and run named read-only SQL recipes",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Help(); err != nil {
				return err
			}
			return dberr.Usage("no recipe command")
		},
	}
	cmd.AddCommand(newRecipeRunCmd(), newRecipeListCmd(), newRecipeShowCmd())
	return cmd
}

// newRecipeRunCmd runs one recipe through the same limit, budget and renderer as `jmdb q`.
func newRecipeRunCmd() *cobra.Command {
	var (
		outFormat string
		limit     int
		pretty    bool
	)
	cmd := &cobra.Command{
		Use:   "run <name>",
		Short: "Run one recipe against the active connection",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts, err := queryOptions(outFormat, pretty, limit)
			if err != nil {
				return err
			}
			return runRecipe(cmd, args[0], opts)
		},
	}
	cmd.Flags().StringVarP(&outFormat, "format", "f", "csv", "Output format: csv, tsv, json, jsonl")
	cmd.Flags().IntVar(&limit, "limit", 20, "Max rows (0=unlimited)")
	cmd.Flags().BoolVar(&pretty, "pretty", false, "Indent json/jsonl output")
	return cmd
}

// recipeEntry is one object of `recipe list --json`; the tags are the contract, so a field
// rename here is a contract change.
type recipeEntry struct {
	Name        string   `json:"name"`
	Engines     []string `json:"engines"`
	Origin      string   `json:"origin"`
	Path        string   `json:"path"`
	Overrides   []string `json:"overrides"`
	Description string   `json:"description"`
	Cost        string   `json:"cost"`
	MinVersion  int      `json:"min_version"`
	Requires    []string `json:"requires"`
	Source      string   `json:"source"`
	SQL         string   `json:"sql"`
}

// newRecipeListCmd prints the resolved catalog. It reads no config and opens no connection,
// so an agent can see what exists before it has one.
func newRecipeListCmd() *cobra.Command {
	var (
		asJSON bool
		pretty bool
		engine string
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List every recipe, with its origin and shadow marks",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if pretty && !asJSON {
				return dberr.Usage("--pretty requires --json")
			}
			cat := loadCatalog()
			problems := reportProblems(cmd, cat)
			recipes := catalogInOrder(cat, engine)
			if asJSON {
				if err := emitRecipeJSON(cmd, recipes, pretty); err != nil {
					return err
				}
				return problems
			}
			if err := emitRecipeLines(cmd, recipes); err != nil {
				return err
			}
			return problems
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit one JSON array with every field, including the SQL")
	cmd.Flags().BoolVar(&pretty, "pretty", false, "Indent --json output")
	cmd.Flags().StringVar(&engine, "engine", "", "Show only recipes declaring this engine")
	return cmd
}

// newRecipeShowCmd prints one recipe's header and body. Like list it reads no config and
// opens no connection, so a recipe can be read before it is run anywhere.
func newRecipeShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Print one recipe's header and SQL",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			cat := loadCatalog()
			problems := reportProblems(cmd, cat)
			r, err := resolveRecipe(cat, args[0])
			if err != nil {
				return err
			}
			if err := emit(cmd, recipeDetails(r)); err != nil {
				return err
			}
			return problems
		},
	}
	return cmd
}

// reportProblems prints every load problem and returns the config failure they add up to.
// Callers that still print healthy recipes return it last, so the data reaches stdout.
func reportProblems(cmd *cobra.Command, cat catalog) error {
	for _, p := range cat.Problems {
		report(cmd.ErrOrStderr(), p.String())
	}
	if len(cat.Problems) == 0 {
		return nil
	}
	return dberr.Config("%d recipe problem(s)", len(cat.Problems))
}

// catalogInOrder lists the recipes sorted by name, optionally narrowed to one engine.
func catalogInOrder(cat catalog, engine string) []recipe {
	recipes := make([]recipe, 0, len(cat.Recipes))
	for _, r := range cat.Recipes {
		if engine != "" && !slices.Contains(r.Engines, engine) {
			continue
		}
		recipes = append(recipes, r)
	}
	slices.SortFunc(recipes, func(a, b recipe) int { return cmp.Compare(a.Name, b.Name) })
	return recipes
}

// emitRecipeLines writes the text listing: name, engines, origin, cost, description, then
// the shadow mark only when the recipe replaced a lower source.
func emitRecipeLines(cmd *cobra.Command, recipes []recipe) error {
	lines := make([]string, len(recipes))
	for i, r := range recipes {
		lines[i] = strings.Join([]string{
			r.Name, strings.Join(r.Engines, ","), r.Origin.String(), r.Cost, r.Description,
		}, "\t")
		if len(r.Overrides) > 0 {
			lines[i] += "\toverrides=" + originsText(r.Overrides)
		}
	}
	return emitLines(cmd, lines)
}

// emitRecipeJSON writes the same listing as one array, so --json output always parses.
func emitRecipeJSON(cmd *cobra.Command, recipes []recipe, pretty bool) error {
	entries := make([]recipeEntry, len(recipes))
	for i, r := range recipes {
		entries[i] = r.entry()
	}
	var (
		data []byte
		err  error
	)
	if pretty {
		data, err = json.MarshalIndent(entries, "", "  ")
	} else {
		data, err = json.Marshal(entries)
	}
	if err != nil {
		return err
	}
	return emit(cmd, string(data))
}

// entry renders one recipe for the JSON listing. The list fields are never null, so a
// consumer can index them without a nil check.
func (r recipe) entry() recipeEntry {
	return recipeEntry{
		Name:        r.Name,
		Engines:     orEmpty(r.Engines),
		Origin:      r.Origin.String(),
		Path:        r.Path,
		Overrides:   originNames(r.Overrides),
		Description: r.Description,
		Cost:        r.Cost,
		MinVersion:  r.MinVersion,
		Requires:    orEmpty(r.Requires),
		Source:      r.Source,
		SQL:         r.SQL,
	}
}

// orEmpty keeps an absent list out of JSON as [] instead of null.
func orEmpty(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

// recipeDetails is what show prints: the header fields that are set, a blank line, the body
// verbatim. Path appears only for a file recipe, which is the only one that has one.
func recipeDetails(r recipe) string {
	lines := []string{
		"name: " + r.Name,
		"engines: " + strings.Join(r.Engines, ", "),
		"origin: " + r.Origin.String(),
		"cost: " + r.Cost,
		"description: " + r.Description,
	}
	if r.MinVersion > 0 {
		lines = append(lines, "min_version: "+strconv.Itoa(r.MinVersion))
	}
	if len(r.Requires) > 0 {
		lines = append(lines, "requires: "+strings.Join(r.Requires, ", "))
	}
	if r.Source != "" {
		lines = append(lines, "source: "+r.Source)
	}
	if r.Path != "" {
		lines = append(lines, "path: "+r.Path)
	}
	return strings.Join(lines, "\n") + "\n\n" + r.SQL
}

// runRecipe resolves the name, gates on the engine before connecting, then preflights and
// executes. Only the requested recipe decides the exit code: a broken unrelated file is a
// stderr line, never a failure.
func runRecipe(cmd *cobra.Command, name string, opts format.Options) error {
	cat := loadCatalog()
	for _, p := range cat.Problems {
		report(cmd.ErrOrStderr(), p.String())
	}
	r, err := resolveRecipe(cat, name)
	if err != nil {
		return err
	}
	noteOrigin(cmd, r)
	loggerOf(cmd).Infof("recipe %s (engines: %s)", r.Name, strings.Join(r.Engines, ","))
	info, ok, err := active(cmd)
	if err != nil {
		return err
	}
	if !ok {
		return dberr.NoConn()
	}
	// A refusal before openActive keeps a wrong engine from costing a socket.
	if err := engineRefusal(r, cmp.Or(driver.Detect(info.URL), "unknown")); err != nil {
		return err
	}
	return activeDriver(cmd, func(d driver.Driver) error {
		if err := preflight(r, d); err != nil {
			return err
		}
		return executeRecipe(cmd, d, r, opts)
	})
}

// resolveRecipe names the requested recipe or says why it is absent. A name whose own file
// failed to load is a config failure: the file is there and the detail explains it.
func resolveRecipe(cat catalog, name string) (recipe, error) {
	if r, ok := cat.Recipes[name]; ok {
		return r, nil
	}
	for _, p := range cat.Problems {
		if strings.TrimSuffix(filepath.Base(p.Path), ".sql") == name {
			return recipe{}, dberr.Config("recipe %s failed to load\nhint: jmdb recipe list", name)
		}
	}
	return recipe{}, dberr.NotFound("unknown recipe " + name + "\nhint: jmdb recipe list")
}

// noteOrigin names the file a non-shipped recipe came from, so a substituted SQL body is
// never invisible.
func noteOrigin(cmd *cobra.Command, r recipe) {
	if r.Origin == originShipped {
		return
	}
	note := fmt.Sprintf("note:recipe %s from %s", r.Name, r.Path)
	if len(r.Overrides) > 0 {
		note += " (overrides " + originsText(r.Overrides) + ")"
	}
	report(cmd.ErrOrStderr(), note)
}

// originsText renders shadowed sources the way the note prints them.
func originsText(origins []origin) string { return strings.Join(originNames(origins), ", ") }

// originNames renders origins in order, for the note and for the JSON listing.
func originNames(origins []origin) []string {
	names := make([]string, 0, len(origins))
	for _, o := range origins {
		names = append(names, o.String())
	}
	return names
}

// engineRefusal refuses a recipe whose declared engines exclude the active connection's.
func engineRefusal(r recipe, engine string) error {
	if slices.Contains(r.Engines, engine) {
		return nil
	}
	return dberr.Usage(fmt.Sprintf("recipe %s needs engines %s, active connection is %s",
		r.Name, strings.Join(r.Engines, ", "), engine))
}

// preflight refuses a recipe the connected server cannot run: the version floor first,
// then the required extensions. Neither probe touches data.
func preflight(r recipe, d driver.Driver) error {
	if r.MinVersion > 0 {
		version, err := probeVersion(d)
		if err != nil {
			return err
		}
		if version < r.MinVersion {
			return dberr.Usage(fmt.Sprintf("recipe %s needs PostgreSQL %s or newer, server is %s",
				r.Name, versionText(r.MinVersion), versionText(version)))
		}
	}
	if len(r.Requires) == 0 {
		return nil
	}
	installed, err := probeExtensions(d)
	if err != nil {
		return err
	}
	for _, want := range r.Requires {
		if !slices.Contains(installed, want) {
			return dberr.Usage(fmt.Sprintf(
				"recipe %s requires extension %s (not installed); CREATE EXTENSION %s;", r.Name, want, want))
		}
	}
	return nil
}

// probeVersion reads server_version_num: an integer since 8.2, so no version text is parsed.
func probeVersion(d driver.Driver) (int, error) {
	_, rows, err := d.Query("SHOW server_version_num")
	if err != nil {
		return 0, dberr.SQL(fmt.Errorf("version probe: %w", err))
	}
	if len(rows) != 1 || len(rows[0]) != 1 {
		return 0, dberr.SQL(fmt.Errorf("version probe: want one value, got %d rows", len(rows)))
	}
	version, err := strconv.Atoi(fmt.Sprint(rows[0][0]))
	if err != nil {
		return 0, dberr.SQL(fmt.Errorf("version probe: %v is not a number", rows[0][0]))
	}
	return version, nil
}

// probeExtensions lists the extensions the server has installed.
func probeExtensions(d driver.Driver) ([]string, error) {
	_, rows, err := d.Query("SELECT extname FROM pg_extension")
	if err != nil {
		return nil, dberr.SQL(fmt.Errorf("extension probe: %w", err))
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		if len(row) > 0 {
			names = append(names, fmt.Sprint(row[0]))
		}
	}
	return names, nil
}

// versionText renders server_version_num the way the server's own version reads: 10 and up
// spend the second component on the minor version, so 110009 is 11.9 and 90600 is 9.6.
func versionText(n int) string {
	major, minor, patch := n/10000, n%10000/100, n%100
	if major >= 10 {
		return strings.TrimSuffix(fmt.Sprintf("%d.%d", major, patch), ".0")
	}
	return strings.TrimSuffix(fmt.Sprintf("%d.%d.%d", major, minor, patch), ".0")
}

// executeRecipe runs the body exactly as `jmdb q` runs one statement, then reports a server
// rejection as this recipe's sql_error and no rows.
func executeRecipe(cmd *cobra.Command, d driver.Driver, r recipe, opts format.Options) error {
	probe := 0 // no probe row when the caller asked for unlimited
	if opts.Limit > 0 {
		probe = opts.Limit + 1
	}
	statement, limited := applyLimit(r.SQL, probe)
	if !limited {
		opts.Limit = 0
	}
	columns, rows, err := d.Query(statement)
	if err != nil {
		return dberr.SQL(fmt.Errorf("recipe %s: %w", r.Name, err))
	}
	_, err = renderResult(cmd, columns, rows, opts)
	return err
}
