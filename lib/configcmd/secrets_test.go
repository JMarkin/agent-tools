package configcmd

import (
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// The four tools' own Tool values, so a wrong substitution shows up per tool.
var secretTools = []config.Tool{
	{Dir: "jconf", File: "config.toml", Env: "JCONF_CONFIG", Project: ".jconf"},
	{Dir: "jmdb", File: "config.toml", Env: "JMDB_CONFIG", Project: ".jmdb"},
	{Dir: "jmmail", File: "config.toml", Env: "JMMMAIL_CONFIG", Project: ".jmmail"},
	{Dir: "jget", File: "settings.toml", Env: "JGET_CONFIG", Project: ".jget"},
}

func TestSecretsHelpNamesEverySourceInTheToolOwnNames(t *testing.T) {
	for _, tool := range secretTools {
		t.Run(tool.Dir, func(t *testing.T) {
			a := credentialsAdapter(t)
			a.Tool = tool
			text := secretsHelp(a)
			for _, want := range []string{
				"security add-generic-password -s " + tool.Dir + " -a <account> -w",
				"{{keyring:" + tool.Dir + "/<account>}}",
				"rbw add " + tool.Dir + " <account>",
				"vault kv put kv/" + tool.Dir + "/<account> token=<...>",
				"{{vault:kv/" + tool.Dir + "/<account>#token}}",
				"export <variable>=<...>",
				tool.Dir + " config set <key>=<...>",
				"--config or " + tool.Env,
				tool.Project + "/",
				"[vault]",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("help is missing %q", want)
				}
			}
			// The caveats a silent failure needs: an untrusted config, the missing
			// vault field, and the sources a platform has none of.
			for _, caveat := range []string{
				"trusted config",
				"reaches",
				"needs #FIELD",
				"VAULT_TOKEN",
				"probes its own keyring pair",
				"Linux and Windows",
				"rbw unlock",
			} {
				if !strings.Contains(text, caveat) {
					t.Errorf("help is missing the %q caveat", caveat)
				}
			}
		})
	}
}

func TestSecretsCommandPrintsItsHelpAndReadsNothing(t *testing.T) {
	// No config file exists here and no keyring may be reached: the report is a
	// constant, so a run has to succeed on an empty home.
	stubKeyring(t, missing, func(_, _ string) (string, error) {
		t.Error("auth secrets reached a keyring")
		return "", nil
	})
	a := credentialsAdapter(t)
	printed, diagnostic, err := runTool(t, a, "auth", "secrets")
	if err != nil || errs.CodeOf(err) != errs.OK {
		t.Fatalf("err = %v, want none", err)
	}
	helped, _, err := runTool(t, a, "auth", "secrets", "--help")
	// cobra appends the usage section to --help; the template itself must match.
	if err != nil || !strings.HasPrefix(helped, printed) {
		t.Fatalf("err = %v, --help = %q, run = %q", err, helped, printed)
	}
	if diagnostic != "" {
		t.Errorf("stderr = %q, want the payload on stdout only", diagnostic)
	}
	if printed != secretsHelp(a) {
		t.Errorf("stdout = %q, want the template verbatim", printed)
	}
}
