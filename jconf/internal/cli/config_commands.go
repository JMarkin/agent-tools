package cli

import (
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// newConfigAdapter binds the shared config commands to jconf's file and key space.
// Effective receives no command, so the adapter captures the root to read the
// global overrides a run applies.
func newConfigAdapter(root *cobra.Command) configcmd.Adapter {
	return configcmd.Adapter{
		Tool:         config.Tool,
		ExplicitPath: explicitConfigPath,
		Effective:    func(loc config.Location) ([]configcmd.Entry, error) { return effectiveConfig(root, loc) },
		SecretKey:    tokenEnv,
		Credentials:  targetCredentials,
		Setup:        setupConfig,
	}
}

// targetCredentials lists one token per configured target. Only the default
// target's token is required: a run without --target cannot work without it.
func targetCredentials(loc libconfig.Location) ([]secret.Credential, error) {
	doc, err := libconfig.ReadDocument(loc.Path)
	if err != nil {
		return nil, err
	}
	targets, _ := doc["targets"].(map[string]any)
	fallback, _ := doc["default"].(string)
	names := make([]string, 0, len(targets))
	for name := range targets {
		names = append(names, name)
	}
	sort.Strings(names)
	creds := make([]secret.Credential, 0, len(names))
	for _, name := range names {
		table, _ := targets[name].(map[string]any)
		token, _ := table["token"].(string)
		if err := ref.Validate("targets."+name+".token", token); err != nil {
			return nil, err
		}
		reference, _ := ref.Reference(token)
		creds = append(creds, secret.Credential{
			Name:        "targets." + name + ".token",
			EnvName:     config.TokenEnv(name),
			Service:     config.KeychainService,
			Account:     name,
			ConfigKey:   "targets." + name + ".token",
			ConfigValue: token,
			Ref:         reference,
			Trusted:     loc.Trusted,
			Required:    name == fallback,
		})
	}
	return creds, nil
}

// explicitConfigPath reads the flag only: libconfig.Locate adds $JCONF_CONFIG itself.
func explicitConfigPath(cmd *cobra.Command) string {
	path, _ := cmd.Root().PersistentFlags().GetString("config")
	return path
}

// tokenEnv names the variable that replaces a target token; every target token is
// a credential, whatever the file spells.
func tokenEnv(path string) (string, bool) {
	name, ok := strings.CutSuffix(path, ".token")
	if !ok {
		return "", false
	}
	if name, ok = strings.CutPrefix(name, "targets."); !ok || name == "" {
		return "", false
	}
	return config.TokenEnv(strings.ReplaceAll(name, `"`, "")), true
}

// effectiveConfig merges the file document with the defaults and the overrides
// this run applies, so show prints the values a request would really use.
func effectiveConfig(root *cobra.Command, loc config.Location) ([]configcmd.Entry, error) {
	doc, err := libconfig.ReadDocument(loc.Path)
	if err != nil {
		return nil, err
	}
	lifted := liftOverrides(root, doc)
	entries := make([]configcmd.Entry, 0, len(doc)+len(lifted))
	for key, value := range doc {
		entries = append(entries, configcmd.Entry{Key: key, Value: value, Origin: "file"})
	}
	entries = append(entries, lifted...)
	for _, entry := range targetDefaults(doc) {
		if !hasKey(lifted, entry.Key) {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// hasKey reports whether entries already covers key, so a default never competes
// with the override that replaced it.
func hasKey(entries []configcmd.Entry, key string) bool {
	for _, entry := range entries {
		if entry.Key == key {
			return true
		}
	}
	return false
}

// liftOverrides moves the leaves this invocation overrides out of the target table
// and returns them with their real origin, so a key is never printed twice.
func liftOverrides(root *cobra.Command, doc map[string]any) []configcmd.Entry {
	name := selectedTarget(root, doc)
	targets, _ := doc["targets"].(map[string]any)
	table, _ := targets[name].(map[string]any)
	if table == nil {
		return nil
	}
	prefix := "targets." + name
	var lifted []configcmd.Entry
	if token, _ := root.PersistentFlags().GetString("token"); token != "" {
		lifted = append(lifted, lift(table, prefix, "token", "flag"))
	} else if os.Getenv(config.TokenEnv(name)) != "" {
		lifted = append(lifted, lift(table, prefix, "token", "env"))
	}
	if root.PersistentFlags().Changed("timeout") {
		timeout, _ := root.PersistentFlags().GetDuration("timeout")
		entry := lift(table, prefix, "timeout", "flag")
		entry.Value = timeout.String()
		lifted = append(lifted, entry)
	}
	return lifted
}

// lift removes name from table and returns it as its own leaf; an absent value
// stays nil, which the shared renderer masks for a credential.
func lift(table map[string]any, prefix, name, origin string) configcmd.Entry {
	value := table[name]
	delete(table, name)
	return configcmd.Entry{Key: prefix + "." + name, Value: value, Origin: origin}
}

// selectedTarget names the target this run would talk to: --target, then the
// file's default, then the only configured target.
func selectedTarget(root *cobra.Command, doc map[string]any) string {
	if name, _ := root.PersistentFlags().GetString("target"); name != "" {
		return name
	}
	if name, _ := doc["default"].(string); name != "" {
		return name
	}
	targets, _ := doc["targets"].(map[string]any)
	if len(targets) != 1 {
		return ""
	}
	for name := range targets {
		return name
	}
	return ""
}

// targetDefaults adds the per-target defaults jconf applies to a silent file.
func targetDefaults(doc map[string]any) []configcmd.Entry {
	targets, _ := doc["targets"].(map[string]any)
	var entries []configcmd.Entry
	for name, raw := range targets {
		table, _ := raw.(map[string]any)
		prefix := "targets." + name
		if _, set := table["timeout"]; !set {
			entries = append(entries, configcmd.Entry{
				Key: prefix + ".timeout", Value: config.DefaultTimeout.String(), Origin: "default",
			})
		}
		if _, set := table["max_download"]; !set {
			entries = append(entries, configcmd.Entry{
				Key: prefix + ".max_download", Value: config.DefaultDownloadCap, Origin: "default",
			})
		}
	}
	return entries
}
