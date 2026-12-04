package configcmd

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// keyringLookups is the production pair; tests swap it so nothing reaches a real
// keyring.
var keyringLookups = struct{ rbw, keychain secret.Lookup }{rbw: secret.RBW, keychain: secret.Keychain}

// authCommand is the read-only credential report: it names sources and never
// prints a value.
func authCommand(a Adapter) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Show where credentials come from",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Report each credential's sources in order, never a value",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return credentialStatus(cmd, a) },
	})
	return cmd
}

// credentialStatus prints one block per credential and fails only when a required
// one has no source at all.
func credentialStatus(cmd *cobra.Command, a Adapter) error {
	loc, err := destination(cmd, a)
	if err != nil {
		return err
	}
	creds, err := a.Credentials(loc)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	var blocked *secret.Credential
	locked := false
	for _, c := range creds {
		missing, isLocked := renderCredential(out, c)
		locked = locked || isLocked
		if missing && blocked == nil {
			blocked = &c
		}
	}
	if blocked != nil {
		return errs.New(errs.Config, "no source answers for required credential %s", blocked.Name).
			WithHint("%s", blockedHint(blocked, locked))
	}
	return nil
}

// renderCredential prints one block and reports whether a required credential has
// no answer and whether a lock is what stands in the way.
func renderCredential(out io.Writer, c secret.Credential) (missing, locked bool) {
	result := secret.Status(c, keyringLookups.rbw, keyringLookups.keychain)
	fmt.Fprintf(out, "credential: %s (%s)\n", c.Name, requirement(c.Required))
	for _, source := range result.Sources {
		fmt.Fprintf(out, "  %s: %s - %s\n", source.Source, sourceName(c, source), source.State)
	}
	if result.Selected != "" {
		return false, false
	}
	return c.Required, hasLockedSource(result.Sources)
}

// blockedHint names the action that unblocks a required credential: the manual
// unlock first, because the tool will never do it.
func blockedHint(blocked *secret.Credential, locked bool) string {
	if locked {
		return "unlock the keyring in your own terminal first: rbw unlock"
	}
	if blocked.EnvName == "" {
		return "store it in the keyring"
	}
	return "set $" + blocked.EnvName + " or store it in the keyring"
}

// hasLockedSource reports a vault that holds an answer but wants unlocking first.
func hasLockedSource(sources []secret.SourceStatus) bool {
	for _, source := range sources {
		if source.State == secret.StateLocked {
			return true
		}
	}
	return false
}

// requirement spells the credential's weight, which drives the exit code only.
func requirement(required bool) string {
	if required {
		return "required"
	}
	return "optional"
}

// sourceName spells the lookup a source made: lib/secret keeps only the service of
// a keyring entry, while the report names service/account.
func sourceName(c secret.Credential, status secret.SourceStatus) string {
	switch status.Source {
	case secret.SourceRBW, secret.SourceSecurity:
		return c.Service + "/" + c.Account
	}
	return status.Name
}
