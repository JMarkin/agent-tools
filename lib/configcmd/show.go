package configcmd

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
)

// masked replaces a whole value: no prefix, suffix or length of it survives.
const masked = "<masked>"

// conservativeRE is the fallback for keys the tool does not classify. It masks a
// little too much rather than printing a credential back.
var conservativeRE = regexp.MustCompile(`(?i)(password|token|secret|passwd|pwd|api_key|credential|auth)`)

// userinfoRE matches scheme://user:password@, a credential no key name reveals.
var userinfoRE = regexp.MustCompile(`://[^/@\s]+@`)

func showCommand(a Adapter) *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Print the effective configuration and where each value came from",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return show(cmd, a) },
	}
}

func pathCommand(a Adapter) *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Print the config file path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			loc, err := destination(cmd, a)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), loc.Path)
			return nil
		},
	}
}

// show prints the resolved path, then every effective setting with its origin.
func show(cmd *cobra.Command, a Adapter) error {
	loc, err := destination(cmd, a)
	if err != nil {
		return err
	}
	entries, err := a.Effective(loc)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "path = %s\n", loc.Path)
	entries = flattenAll(entries)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Key < entries[j].Key })
	for _, entry := range entries {
		fmt.Fprintf(out, "%s = %s # %s\n", entry.Key, render(a, entry), entry.Origin)
	}
	return nil
}

// Credential classification takes precedence over reference metadata from adapters.
func render(a Adapter, entry Entry) string {
	if _, isSecret := credential(a, entry.Key, entry.Value); isSecret {
		return masked
	}
	if reference, isRef := ref.Reference(entry.Ref); isRef {
		return formatValue(reference)
	}
	return formatValue(entry.Value)
}

// credential reports whether a setting carries a credential, from the tool's
// predicate, the conservative key pattern or userinfo in the value.
func credential(a Adapter, key string, value any) (envName string, secret bool) {
	if a.SecretKey != nil {
		if env, isSecret := a.SecretKey(key); isSecret {
			return env, true
		}
	}
	if conservativeRE.MatchString(key) {
		return "", true
	}
	text, ok := value.(string)
	return "", ok && userinfoRE.MatchString(text)
}

// flattenAll expands nested tables and arrays into one dotted-key list.
func flattenAll(entries []Entry) []Entry {
	flat := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		flat = flatten(entry, flat)
	}
	return flat
}

// flatten appends the leaves of entry, naming array items [n] so the printed key
// is the key `config set` accepts. An empty table or array has no leaves and
// stays visible as one.
func flatten(entry Entry, out []Entry) []Entry {
	switch value := entry.Value.(type) {
	case map[string]any:
		if len(value) == 0 {
			return append(out, entry)
		}
		for _, key := range sortedKeys(value) {
			out = flatten(Entry{Key: join(entry.Key, key), Value: value[key], Origin: entry.Origin}, out)
		}
		return out
	case []any:
		if len(value) == 0 {
			return append(out, entry)
		}
		for i, item := range value {
			key := entry.Key + "[" + strconv.Itoa(i) + "]"
			out = flatten(Entry{Key: key, Value: item, Origin: entry.Origin}, out)
		}
		return out
	}
	// Preserve reference text for non-secret fields without resolving it.
	if text, ok := entry.Value.(string); ok {
		if reference, isRef := ref.Reference(text); isRef {
			entry.Ref = reference
		}
	}
	return append(out, entry)
}

// formatValue renders a leaf the way the file would spell it, so the line reads
// back as valid config.
func formatValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strconv.Quote(typed)
	case map[string]any:
		return "{}"
	case []any:
		return "[]"
	}
	body, err := toml.Marshal(map[string]any{"v": value})
	if err != nil || !strings.HasPrefix(string(body), "v = ") {
		// A value toml cannot spell as a scalar still gets one readable line.
		return fmt.Sprint(value)
	}
	return strings.TrimSuffix(strings.TrimPrefix(string(body), "v = "), "\n")
}

// sortedKeys makes a table's expansion order deterministic.
func sortedKeys(table map[string]any) []string {
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// join appends a table name to a dotted key.
func join(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}
