package cli

import (
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
)

// newConfigAdapter binds the shared config commands to jmdb's store and key space.
// SecretKey stays nil: a connection URL is only a credential when its userinfo
// carries one, which the shared renderer checks against the value itself.
func newConfigAdapter() configcmd.Adapter {
	return configcmd.Adapter{
		Tool:         store.Tool,
		ExplicitPath: explicitStorePath,
		Effective:    effectiveStore,
	}
}

// explicitStorePath reads the flag only: libconfig.Locate adds $JMDB_CONFIG itself.
func explicitStorePath(cmd *cobra.Command) string {
	path, _ := cmd.Root().PersistentFlags().GetString("config")
	return path
}

// effectiveStore reports the store as data plus the value readonly falls back to;
// unknown keys stay, because a document is not a schema.
func effectiveStore(loc libconfig.Location) ([]configcmd.Entry, error) {
	doc, err := libconfig.ReadDocument(loc.Path)
	if err != nil {
		return nil, err
	}
	entries := make([]configcmd.Entry, 0, len(doc))
	for key, value := range doc {
		entries = append(entries, configcmd.Entry{Key: key, Value: value, Origin: "file"})
	}
	return append(entries, readonlyDefaults(doc)...), nil
}

// readonlyDefaults reports the false store.Conn.ReadOnly takes when a connection
// leaves the key out, so show states the protection an alias really has.
func readonlyDefaults(doc map[string]any) []configcmd.Entry {
	connections, _ := doc["connections"].(map[string]any)
	var entries []configcmd.Entry
	for alias, raw := range connections {
		table, _ := raw.(map[string]any)
		if _, set := table["readonly"]; set {
			continue
		}
		entries = append(entries, configcmd.Entry{
			Key: "connections." + alias + ".readonly", Value: false, Origin: "default",
		})
	}
	return entries
}
