// Package cli wires the jmmail commands to config, cache and the backends.
package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade"
)

// Version is set at build time with -ldflags.
var Version = "dev"

var notifyUpgrade = upgrade.Notify

// Execute runs jmmail with the process streams and returns its exit code.
func Execute() int {
	return ExecuteArgs(os.Args[1:], os.Stdout, os.Stderr)
}

// ExecuteArgs runs one invocation; tests pass buffers to capture the output.
func ExecuteArgs(args []string, stdout, stderr io.Writer) int {
	root := newRoot(stdout)
	root.SetErr(stderr)
	root.SetArgs(args)
	err := root.Execute()
	if err == nil {
		return errs.CodeOK
	}
	report(stderr, err)
	return errs.Code(err)
}

func newRoot(stdout io.Writer) *cobra.Command {
	var account, syncMode, configPath string
	root := &cobra.Command{
		Use:           "jmmail",
		Short:         "jmmail — read-only mail CLI for AI agents (EWS + IMAP)",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       Version,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Help(); err != nil {
				return err
			}
			return errs.Config("no command")
		},
	}
	root.SetOut(stdout)
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if cmd.Name() == "upgrade" {
			return nil
		}
		if err := validateEnumFlags(cmd); err != nil {
			return err
		}
		if syncMode != syncNever {
			notifyUpgrade(root)
		}
		return nil
	}
	root.PersistentFlags().StringVarP(&account, "account", "a", "", "account name from the config")
	root.PersistentFlags().StringVar(&syncMode, "sync", syncAuto, "sync policy: auto|never|force")
	root.PersistentFlags().StringVar(&configPath, "config", "",
		"config file (default ./.jmmail/config.toml, XDG, ~/.config/jmmail)")
	liblog.BindFlag(root.PersistentFlags())
	cobrahelp.CompleteFlag(root, "account", completeAccounts)
	cobrahelp.CompleteFlag(root, "sync", cobra.FixedCompletions(
		[]string{syncAuto, syncNever, syncForce}, cobrahelp.NoFileComp))
	configcmd.Add(root, configAdapter())
	root.AddCommand(
		newStatusCmd(),
		newListCmd(),
		newReadCmd(),
		newConversationCmd(),
		newSearchCmd(),
		newSyncCmd(),
		newFoldersCmd(),
		newAttachmentCmd(),
		newCalendarCmd(),
		newContactsCmd(),
		newTasksCmd(),
		newSnapCmd(),
	)
	upgrade.Register(root)
	return root
}

// loggerOf builds this invocation's logger from the root's -v count and stderr.
func loggerOf(cmd *cobra.Command) liblog.Logger {
	n, _ := cmd.Root().PersistentFlags().GetCount("verbose")
	return liblog.FromCount(cmd.ErrOrStderr(), "jmmail", n)
}

// report writes one line to stderr; a failing stderr has nowhere left to report.
func report(w io.Writer, err error) {
	_, _ = fmt.Fprintf(w, "jmmail: %s\n", errs.Scrub(err.Error()))
}

// enumFlags are the enumerated flags, checked before any command does work.
var enumFlags = []struct {
	name     string
	accepted []string
}{
	{"sync", []string{syncAuto, syncNever, syncForce}},
	{"format", []string{formatText, formatJSON, formatJSONL}},
}

// validateEnumFlags rejects a value outside its accepted set: a silent default
// would answer a different command than the agent asked for.
func validateEnumFlags(cmd *cobra.Command) error {
	for _, flag := range enumFlags {
		if cmd.Flags().Lookup(flag.name) == nil {
			continue // this command does not offer the flag
		}
		value, _ := cmd.Flags().GetString(flag.name)
		if !slices.Contains(flag.accepted, value) {
			return liberrs.New(liberrs.Usage, "invalid --%s %q (want %s)",
				flag.name, value, strings.Join(flag.accepted, "|"))
		}
	}
	return nil
}
