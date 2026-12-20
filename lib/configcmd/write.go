package configcmd

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"

	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// managedHint names the two ways past a destination another program owns.
const managedHint = "write another file with --config <path>, or use --local"

func setCommand(a Adapter) *cobra.Command {
	return &cobra.Command{
		Use:   "set <key>=<value> [<key>=<value> ...]",
		Short: "Set one or more values, or none of them",
		Args:  cobra.MinimumNArgs(1),
		RunE:  func(cmd *cobra.Command, args []string) error { return setValues(cmd, a, args) },
	}
}

func unsetCommand(a Adapter) *cobra.Command {
	return &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove one value",
		Args:  cobra.ExactArgs(1),
		RunE:  func(cmd *cobra.Command, args []string) error { return unsetValue(cmd, a, args[0]) },
	}
}

// setValues applies the whole batch or none of it, then publishes the document.
// The secret check runs after the parse so a malformed key is reported as one.
func setValues(cmd *cobra.Command, a Adapter, assignments []string) error {
	loc, err := destination(cmd, a)
	if err != nil {
		return err
	}
	doc, err := config.ReadDocument(loc.Path)
	if err != nil {
		return err
	}
	if err := loc.SetValues(doc, assignments); err != nil {
		return err
	}
	undo, err := prepareLocal(cmd, loc)
	if err != nil {
		return err
	}
	if err := refuseSecrets(a, loc.Path, assignments); err != nil {
		undo()
		return err
	}
	if err := publish(loc, doc); err != nil {
		undo()
		return err
	}
	return nil
}

// prepareLocal readies the project directory and the ignore file this command
// owns, so the secret check sees the coverage the write itself creates (FR-009).
func prepareLocal(cmd *cobra.Command, loc config.Location) (func(), error) {
	chosen, err := scope(cmd)
	if err != nil || chosen != config.ScopeLocal {
		return func() {}, err
	}
	if _, inRepo := config.SecretAllowed(loc.Path); !inRepo {
		return func() {}, nil
	}
	return config.PrepareLocal(loc.Path)
}

// unsetValue reports an absent key on stderr and leaves the file alone.
func unsetValue(cmd *cobra.Command, a Adapter, key string) error {
	loc, err := destination(cmd, a)
	if err != nil {
		return err
	}
	doc, err := config.ReadDocument(loc.Path)
	if err != nil {
		return err
	}
	found, err := loc.UnsetValue(doc, key)
	if err != nil {
		return err
	}
	if !found {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s: %s is not set\n", loc.Path, key)
		return nil
	}
	undo, err := prepareLocal(cmd, loc)
	if err != nil {
		return err
	}
	if err := publish(loc, doc); err != nil {
		undo()
		return err
	}
	return nil
}

// publish encodes the document and replaces the file, or creates it when this
// command would be its first writer.
func publish(loc config.Location, doc map[string]any) error {
	if _, err := config.MergeImports(loc, doc); err != nil {
		return err
	}
	body, err := toml.Marshal(doc)
	if err != nil {
		return errs.Wrap(errs.Config, err, "encode %s", loc.Path)
	}
	if loc.Missing {
		return managedDestination(loc.Path, config.WriteNew(loc.Path, body))
	}
	return managedDestination(loc.Path, config.WriteAtomic(loc.Path, body))
}

// refuseSecrets stops a credential from landing in a file git would publish; the
// batch is refused as a whole, naming the key and the variable that replaces it.
func refuseSecrets(a Adapter, path string, assignments []string) error {
	for _, assignment := range assignments {
		key, value, _ := strings.Cut(assignment, "=")
		envName, isSecret := credential(a, key, value)
		if !isSecret {
			continue
		}
		if allowed, _ := config.SecretAllowed(path); allowed {
			continue
		}
		return refusedSecret(path, key, envName)
	}
	return nil
}

// refusedSecret names the destination, the offending key and the way out.
func refusedSecret(path, key, envName string) error {
	hint := "set the value from the environment instead"
	if envName != "" {
		hint = "set $" + envName + " instead"
	}
	return errs.New(errs.Config, "refusing to write %s to %s: git would publish it", key, path).
		WithHint("%s", hint)
}

// managedDestination points at the two ways past a read-only destination, which
// a package manager usually owns. Every other failure passes through unchanged.
func managedDestination(path string, err error) error {
	if !errors.Is(err, os.ErrPermission) && !errors.Is(err, syscall.EROFS) {
		return err
	}
	var typed *errs.Error
	if errors.As(err, &typed) {
		return typed.WithHint("%s", managedHint)
	}
	return errs.Wrap(errs.Config, err, "cannot write %s", path).WithHint("%s", managedHint)
}
