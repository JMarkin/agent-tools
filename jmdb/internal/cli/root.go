// Package cli wires the jmdb commands to the driver, store and format packages.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade"
)

// Version is set at build time with -ldflags; release provenance is part of the agent contract.
var Version = "dev"

// Execute runs jmdb with the process streams and returns its exit code.
func Execute() int {
	return ExecuteArgs(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
}

// ExecuteArgs runs one invocation; tests pass buffers to capture the output.
func ExecuteArgs(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRoot(stdin, stdout)
	root.SetErr(stderr)
	root.SetArgs(args)
	upgrade.Notify(root)
	err := root.Execute()
	if err == nil {
		return dberr.CodeOK
	}
	classified := classify(err)
	report(stderr, classified.Error())
	return dberr.Code(classified)
}

func newRoot(stdin io.Reader, stdout io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           "jmdb",
		Short:         "jmdb — Database CLI for AI agents",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       Version,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Help(); err != nil {
				return err
			}
			return dberr.Usage("no command")
		},
	}
	root.SetOut(stdout)
	root.SetIn(stdin)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return dberr.Usage(err.Error()) })
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if cmd.Name() == "upgrade" {
			return nil
		}
		flags := cmd.Root().PersistentFlags()
		path, _ := flags.GetString("config")
		if flags.Changed("config") && path == "" {
			return dberr.Usage("--config needs a path")
		}
		store.SetPath(path)
		return nil
	}
	root.PersistentFlags().String("config", "",
		"connections file; default: ./.jmdb/config.toml, then the XDG config dir")
	liblog.BindFlag(root.PersistentFlags())
	root.AddCommand(
		newConnectCmd(), newUseCmd(), newStatusCmd(), newTablesCmd(),
		newSchemaCmd(), newDescribeCmd(), newIndexesCmd(), newFKsCmd(), newFindCmd(),
		newQueryCmd("q", "Execute a SELECT query (alias for query)"),
		newQueryCmd("query", "Execute a SELECT query"),
		newSampleCmd(), newCountCmd(),
		newExecCmd(), newExecFileCmd(), newExplainCmd(),
		newProfileCmd(), newSnapCmd(), newAuditCmd(), newERDCmd(), newDiffCmd(),
		newRecipeCmd(),
	)
	configcmd.Add(root, newConfigAdapter())
	upgrade.Register(root)
	return root
}

// classify tags cobra's own untyped errors: a mistyped command is a usage error, not SQL.
func classify(err error) error {
	// A refusal names "connect" in its recipe, so the needle table would call it conn_error.
	if errors.Is(err, store.ErrLegacyStore) {
		return dberr.Config("%v", err)
	}
	if strings.HasPrefix(err.Error(), "unknown command ") {
		return dberr.Usage(err.Error())
	}
	if shared, ok := sharedConfigError(err); ok {
		return shared
	}
	return dberr.Classify(err)
}

// sharedConfigError maps a lib/errs error onto jmdb's type table, so the shared
// config commands keep jmdb's exit codes instead of reading as a SQL failure.
func sharedConfigError(err error) (error, bool) {
	var shared *liberrs.Error
	if !errors.As(err, &shared) {
		return nil, false
	}
	switch shared.Code {
	case liberrs.Usage:
		return dberr.Usage(shared.Error()), true
	case liberrs.Upstream:
		// A secret store that did not answer is a connection failure, which is the
		// code 13 jmdb already documents. Collapsing it to no_conn would read as a
		// missing config file.
		return dberr.Conn(shared), true
	}
	return dberr.Config("%v", shared), true
}

// usageArgs turns cobra's argument-count errors into usage errors so the code is 5.
func usageArgs(check cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return dberr.Usage(err.Error())
		}
		return nil
	}
}

// loggerOf builds this invocation's logger from the root's -v count and stderr.
func loggerOf(cmd *cobra.Command) liblog.Logger {
	n, _ := cmd.Root().PersistentFlags().GetCount("verbose")
	return liblog.FromCount(cmd.Root().ErrOrStderr(), "jmdb", n)
}

// active resolves the active connection. A missing store never prompts: setup is
// the explicit `config init`, so an ordinary command only reports where to start.
func active(cmd *cobra.Command) (store.Info, bool, error) {
	log := loggerOf(cmd)
	// JMDB_URL names the database directly, so it must not meet the store refusal at all.
	if os.Getenv("JMDB_URL") != "" {
		log.Debugf("connection from JMDB_URL")
		log.Infof("credential source=environment")
		return store.Active()
	}
	location, err := store.Locate()
	if err != nil {
		return store.Info{}, false, dberr.Config("%v", err)
	}
	log.Debugf("store: %s", location.Path)
	if location.Missing {
		return store.Info{}, false, dberr.Config("no config at %s\nhint: run jmdb config init to create it", location.Path)
	}
	log.Infof("credential resolution started")
	log.Debugf("credential policy: trusted=%t", location.Trusted)
	info, ok, err := store.Active()
	logCredentialOutcome(log, ok, err)
	return info, ok, err
}

// openActiveDriver resolves the active connection, opens it with open and always closes it.
// open sees the whole connection, so the read-only policy and the pool cap stay one decision.
func openActiveDriver(cmd *cobra.Command, open func(liblog.Logger, store.Info) (driver.Driver, error),
	fn func(driver.Driver) error) (err error) {
	log := loggerOf(cmd)
	info, ok, err := active(cmd)
	if err != nil {
		return err
	}
	if !ok {
		return dberr.NoConn()
	}
	log.Infof("connection %s (%s, read-only=%t)", info.Alias, driver.Detect(info.URL), info.ReadOnly)
	d, err := open(log, info)
	if err != nil {
		return lockedHint(info, dberr.Conn(err))
	}
	defer func() {
		if closeErr := d.Close(); closeErr != nil && err == nil {
			err = dberr.Conn(closeErr)
		}
	}()
	return readOnlyRefusal(info, d.Name(), fn(d))
}

// lockedHint names the manual unlock when a locked vault is why the connection had
// no password. jmdb never unlocks: the vault belongs to the user's own terminal.
func lockedHint(info store.Info, err error) error {
	if !info.KeyringLocked {
		return err
	}
	var classified *dberr.Error
	if errors.As(err, &classified) {
		classified.Msg += "\nhint: unlock the keyring in your own terminal first: rbw unlock"
	}
	return err
}

// activeDriver opens the active connection, runs fn and always closes the driver.
func activeDriver(cmd *cobra.Command, fn func(driver.Driver) error) error {
	return openActiveDriver(cmd, openActive, fn)
}

// activeDriverLimited is activeDriver with this invocation's pool capped at limit.
func activeDriverLimited(cmd *cobra.Command, limit int, fn func(driver.Driver) error) error {
	open := func(l liblog.Logger, info store.Info) (driver.Driver, error) {
		return driver.Open(info.URL, driver.Options{ReadOnly: info.ReadOnly, MaxConns: limit, Log: l})
	}
	return openActiveDriver(cmd, open, fn)
}

// openActive opens info under its read-only policy with the pool left at the defaults.
func openActive(l liblog.Logger, info store.Info) (driver.Driver, error) {
	return driver.Open(info.URL, driver.Options{ReadOnly: info.ReadOnly, Log: l})
}

// readOnlyRefusal renders a write the engine refused on a protected connection as the
// contract's two-line sql_error; every other error passes through untouched.
func readOnlyRefusal(info store.Info, engine string, err error) error {
	if !info.ReadOnly || !driver.ReadOnlyViolation(engine, err) {
		return err
	}
	// The two lines live in one message: a new dberr type would change the agent-facing
	// prefix and exit code the contract pins.
	msg := fmt.Sprintf("connection %q is read-only by configuration in %q\n  > %s",
		info.Alias, info.ConfigPath, err.Error())
	return &dberr.Error{Type: "sql_error", Msg: msg}
}

// emit writes one newline-terminated item.
func emit(cmd *cobra.Command, item string) error {
	_, err := fmt.Fprintln(cmd.OutOrStdout(), item)
	return err
}

// emitLines writes lines as one block; no lines means no output at all.
func emitLines(cmd *cobra.Command, lines []string) error {
	if len(lines) == 0 {
		return nil
	}
	return emit(cmd, strings.Join(lines, "\n"))
}

// report writes a line to stderr, scrubbed: a resolved secret must not reach a
// log or a terminal through the one channel no budget limits.
func report(w io.Writer, line string) {
	_, _ = io.WriteString(w, liberrs.Scrub(line)+"\n")
}

// budgetFromEnv reads JMDB_BUDGET: bytes of rendered output allowed, -1 (the default) means
// unlimited.
func budgetFromEnv() (int, error) {
	raw := os.Getenv("JMDB_BUDGET")
	budget, ok := textcap.ParseBudget(raw)
	if !ok {
		return 0, dberr.Usage("invalid JMDB_BUDGET: " + raw)
	}
	return budget, nil
}
