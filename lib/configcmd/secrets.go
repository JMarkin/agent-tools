package configcmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// secretsCommand prints one how-to per secret source. It reads nothing and
// writes nothing: every command it names runs in the user's own terminal.
func secretsCommand(a Adapter) *cobra.Command {
	return &cobra.Command{
		Use:   "secrets",
		Short: "How to add each kind of secret",
		Long:  secretsHelp(a),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			fmt.Fprint(cmd.OutOrStdout(), cmd.Long)
			return nil
		},
	}
}

// secretsHelp writes every source with the command that fills it. Only the tool's
// own names appear: its config paths, its keyring service. The account, the config
// key and the environment variable are left as placeholders, because they differ
// per credential and per tool -- a run supplies them from the config, and
// `auth status` already prints the exact pair and variable.
func secretsHelp(a Adapter) string {
	service := a.Tool.Dir
	lines := []string{
		"How to add each secret this tool reads, in the order it resolves them.",
		"<account> is the resource and <key> its config key: `auth status` prints the",
		"exact keyring pair and the exact variable of every credential, `config show`",
		"the keys.",
		"",
		"macOS keychain (macOS only)",
		fmt.Sprintf("  security add-generic-password -s %s -a <account> -w", service),
		"Without a value after -w, security asks for the secret, so it stays out of",
		"the shell history. Then name the entry where the credential belongs:",
		fmt.Sprintf("  <key> = \"{{keyring:%s/<account>}}\"", service),
		"A tool that probes its own keyring pair picks the entry up with no reference",
		"in the file; `auth status` says which source a run reads.",
		"",
		"rbw (bitwarden-cli, every OS; rbw answers before the keychain)",
		fmt.Sprintf("  rbw add %s <account>", service),
		"A locked vault stays locked: run `rbw unlock` in your own terminal.",
		"",
		"Vault KV",
		fmt.Sprintf("  vault kv put kv/%s/<account> token=<...>", service),
		fmt.Sprintf("  <key> = \"{{vault:kv/%s/<account>#token}}\"", service),
		"A {{vault:...}} reference needs #FIELD. The vault token itself comes from",
		"VAULT_TOKEN or the keyring pair vault/token.",
		"",
		"environment",
		"  export <variable>=<...>",
		"One shape does not cover every variable: set the name `auth status` prints.",
		"",
		"config file (plaintext, read by every config trusted or not)",
		fmt.Sprintf("  %s config set <key>=<...>", service),
		"",
		"Order: an explicit credential, then a reference the file writes, then the",
		"keyring (rbw, then the macOS keychain), then the environment, then the file.",
		fmt.Sprintf("Keyring and environment need a trusted config: one named by --config or %s,", a.Tool.Env),
		fmt.Sprintf("or living in the XDG or home directory. A config found in %s/ reaches", a.Tool.Project),
		"nothing outside its own file, so those two sources are not applicable to it.",
		"Linux and Windows have no macOS keychain: rbw, the environment and the file remain.",
		"",
		"Example trusted fragment, the same in every tool. The credential key it",
		"belongs to is the one `config show` lists:",
		"",
		"  [vault]",
		"  address = \"https://vault.example.com\"",
		"  kv = 2",
	}
	return strings.Join(lines, "\n") + "\n"
}
