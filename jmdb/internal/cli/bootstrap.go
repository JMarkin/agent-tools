package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// prompt writes the labels to stderr with the rest of the diagnostics; the shared
// console only reads the answers, from the controlling terminal.
type prompt struct {
	*libconfig.Console
	out io.Writer
}

// ask writes the label and reads one visible line.
func (p *prompt) ask(label string) (string, error) {
	fmt.Fprint(p.out, label)
	return p.Line()
}

// bootstrap asks for a connection URL and an alias, writes the project store and
// leaves that alias active for the command that called it.
func bootstrap(cmd *cobra.Command, path string) error {
	out := cmd.ErrOrStderr()
	console, err := libconfig.OpenConsole(out)
	if err != nil {
		return dberr.Config("no config at %s: %v", path, err)
	}
	defer func() { _ = console.Close() }()
	p := &prompt{Console: console, out: out}
	fmt.Fprintf(out, "\nNo config found, creating %s\n\n", path)
	rawURL, err := askURL(p)
	if err != nil {
		return err
	}
	alias, err := askAlias(p)
	if err != nil {
		return err
	}
	keepPassword, err := store.CreateNew(path, alias, rawURL, driver.Detect(rawURL))
	if err != nil {
		return dberr.Config("write %s: %v", path, err)
	}
	if !keepPassword {
		report(out, fmt.Sprintf("password not written: %s is not git-ignored", path))
		report(out, fmt.Sprintf("hint: set %s or add the password to the keychain (service %q, account %q)",
			store.PasswordEnv(alias), store.KeychainService, alias))
	}
	report(out, "wrote "+path)
	return nil
}

// askURL re-asks once on a URL no driver can open, then gives up.
func askURL(p *prompt) (string, error) {
	label := "Connection URL: "
	for range 2 {
		raw, err := p.ask(label)
		if err != nil {
			return "", canceled()
		}
		if raw = strings.TrimSpace(raw); raw == "" {
			return "", canceled()
		}
		if driver.Detect(raw) != "" {
			return raw, nil
		}
		label = "URL must be sqlite, a path, postgres or clickhouse: "
	}
	return "", canceled()
}

// askAlias reads the alias the new connection gets; an empty answer cancels.
func askAlias(p *prompt) (string, error) {
	raw, err := p.ask("Connection alias: ")
	if err != nil {
		return "", canceled()
	}
	if raw = strings.TrimSpace(raw); raw == "" {
		return "", canceled()
	}
	return raw, nil
}

// canceled ends setup with the usage code, having written nothing.
func canceled() error { return dberr.Usage(libconfig.ErrCancelled.Error()) }
