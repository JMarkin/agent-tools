package cli

import (
	"sort"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// newConfigAdapter binds the shared config commands to jmdb's store and key space.
// SecretKey stays nil: a connection URL is only a credential when its userinfo
// carries one, which the shared renderer checks against the value itself.
func newConfigAdapter() configcmd.Adapter {
	return configcmd.Adapter{
		Tool:         store.Tool,
		ExplicitPath: explicitStorePath,
		Effective:    effectiveStore,
		Credentials:  aliasCredentials,
		Setup:        setupConfig,
	}
}

// aliasCredentials lists one password per configured alias. Only the active
// connection is required, and only when its URL carries no password: that is the
// case a run cannot recover from on its own.
func aliasCredentials(loc libconfig.Location) ([]secret.Credential, error) {
	doc, err := libconfig.ReadDocument(loc.Path)
	if err != nil {
		return nil, err
	}
	connections, _ := doc["connections"].(map[string]any)
	active, _ := doc["active"].(string)
	aliases := make([]string, 0, len(connections))
	for alias := range connections {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	creds := make([]secret.Credential, 0, len(aliases))
	for _, alias := range aliases {
		table, _ := connections[alias].(map[string]any)
		rawURL, _ := table["url"].(string)
		if err := ref.Validate("connections."+alias+".url", rawURL); err != nil {
			return nil, err
		}
		// Only a URL that names a password answers for the credential.
		password := ""
		if store.WithoutPassword(rawURL) != rawURL {
			password = rawURL
		}
		reference, _ := ref.Reference(rawURL)
		creds = append(creds, secret.Credential{
			Name:        "connections." + alias + ".url",
			EnvName:     store.PasswordEnv(alias),
			Service:     store.KeychainService,
			Account:     alias,
			ConfigKey:   "connections." + alias + ".url",
			ConfigValue: password,
			Ref:         reference,
			Trusted:     loc.Trusted,
			Required:    alias == active && password == "" && reference == "",
		})
	}
	return creds, nil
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
