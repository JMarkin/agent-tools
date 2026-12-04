package cli

import (
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
)

// configAdapter binds the shared `config` commands to the accounts file. jmmail
// overrides no setting from the environment or a flag, so an entry is either from
// the file or a loader default.
func configAdapter() configcmd.Adapter {
	return configcmd.Adapter{
		Tool: config.Tool,
		ExplicitPath: func(cmd *cobra.Command) string {
			path, _ := cmd.Root().PersistentFlags().GetString("config")
			return path
		},
		Effective: effectiveEntries,
		SecretKey: passwordKey,
	}
}

// effectiveEntries loads the file the way a run does, defaults included, and
// flattens the result into entries carrying their origin.
func effectiveEntries(loc libconfig.Location) ([]configcmd.Entry, error) {
	doc, err := libconfig.ReadDocument(loc.Path)
	if err != nil {
		return nil, err
	}
	cfg := &config.Config{}
	if !loc.Missing {
		if cfg, err = config.Load(loc.Path); err != nil {
			return nil, err
		}
	}
	tree, err := document(cfg)
	if err != nil {
		return nil, err
	}
	return entries(tree, doc), nil
}

// document renders the effective config in the shape the file has, so the same
// flattening serves the values and the document.
func document(cfg *config.Config) (map[string]any, error) {
	body, err := toml.Marshal(cfg)
	if err != nil {
		return nil, errs.Config("render config: %v", err)
	}
	tree := map[string]any{}
	if err := toml.Unmarshal(body, &tree); err != nil {
		return nil, errs.Config("render config: %v", err)
	}
	return tree, nil
}

// entries flattens the tree, then appends the document keys jmmail does not know:
// a write keeps them, so a show that hides them would misreport the file.
func entries(tree, doc map[string]any) []configcmd.Entry {
	flat := leaves("", tree, any(doc))
	if len(doc) == 0 {
		return flat
	}
	known := make(map[string]struct{}, len(flat))
	for _, entry := range flat {
		known[entry.Key] = struct{}{}
	}
	for _, entry := range leaves("", any(doc), any(doc)) {
		if _, ok := known[entry.Key]; !ok {
			flat = append(flat, entry)
		}
	}
	return flat
}

// leaves flattens node into dotted keys, naming array items [n] so a printed key
// is one `config set` accepts. A leaf the document holds is from the file; the
// rest come from the loader's defaults.
func leaves(key string, node, file any) []configcmd.Entry {
	switch typed := node.(type) {
	case map[string]any:
		if len(typed) == 0 {
			return []configcmd.Entry{{Key: key, Value: typed, Origin: originOf(file)}}
		}
		out := make([]configcmd.Entry, 0, len(typed))
		for name, child := range typed {
			out = append(out, leaves(join(key, name), child, table(file, name))...)
		}
		return out
	case []any:
		if len(typed) == 0 {
			return []configcmd.Entry{{Key: key, Value: typed, Origin: originOf(file)}}
		}
		out := make([]configcmd.Entry, 0, len(typed))
		for i, item := range typed {
			out = append(out, leaves(key+"["+strconv.Itoa(i)+"]", item, element(file, i))...)
		}
		return out
	}
	return []configcmd.Entry{{Key: key, Value: node, Origin: originOf(file)}}
}

// originOf labels a leaf the document holds as a file value, everything else as
// a default the loader supplied.
func originOf(file any) string {
	if file == nil {
		return "default"
	}
	return "file"
}

// table returns the document subtree under name, nil when it is absent.
func table(file any, name string) any {
	values, ok := file.(map[string]any)
	if !ok {
		return nil
	}
	return values[name]
}

// element returns the document subtree of one array item, nil when it is absent.
func element(file any, i int) any {
	items, ok := file.([]any)
	if !ok || i < 0 || i >= len(items) {
		return nil
	}
	return items[i]
}

// join appends a table or array name to a dotted key.
func join(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

// passwordKey names the credential of accounts.<name>.password and the variable
// that replaces it.
func passwordKey(key string) (string, bool) {
	rest, ok := strings.CutPrefix(key, "accounts.")
	if !ok {
		return "", false
	}
	name, ok := strings.CutSuffix(rest, ".password")
	if !ok || name == "" {
		return "", false
	}
	return (&config.Account{Name: name}).EnvPasswordName(), true
}
