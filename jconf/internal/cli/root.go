// Package cli wires the commands: global flags, exit codes and one stderr line per failure.
package cli

import (
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade"
)

// version is stamped by the nix build; a plain go build reports dev.
var version = "dev"

var notifyUpgrade = upgrade.Notify

// Execute runs jconf with the process streams and returns its exit code.
func Execute() int {
	return ExecuteArgs(os.Args[1:], os.Stdout, os.Stderr)
}

// ExecuteArgs runs one invocation; tests pass buffers to capture the output.
func ExecuteArgs(args []string, stdout, stderr io.Writer) int {
	errs.ResetSecrets() // the registry is per run, so a stale secret scrubs nothing here
	root := newRoot(stdout)
	root.SetErr(stderr)
	root.SetArgs(args)
	notifyOnline(args, func() { notifyUpgrade(root) })
	err := root.Execute()
	if err == nil {
		return int(errs.OK)
	}
	classified := classify(err)
	report(stderr, errs.Render(classified))
	return int(errs.CodeOf(classified))
}

func notifyOnline(args []string, notify func()) {
	for _, arg := range args {
		if arg == "--offline" || strings.HasPrefix(arg, "--offline=") && arg != "--offline=false" {
			return
		}
	}
	notify()
}

// classify tags cobra's own untyped errors as usage failures.
func classify(err error) error {
	if err != nil && strings.HasPrefix(err.Error(), "unknown command ") {
		return errs.New(errs.Usage, "%s", err.Error())
	}
	return err
}

// options are the global flags every command reads.
type options struct {
	format   string
	maxBytes int
	config   string
	target   string
	token    string
	timeout  time.Duration
	verbose  int
}

func newRoot(stdout io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           "jconf",
		Short:         "jconf — agent-facing CLI",
		Version:       version,
		Args:          usageArgs(cobra.NoArgs),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Help(); err != nil {
				return err
			}
			return errs.New(errs.Usage, "no command")
		},
	}
	root.SetOut(stdout)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return errs.New(errs.Usage, "%s", err.Error())
	})
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		opts := optionsOf(cmd)
		if opts.token != "" { // a diagnostic can echo a flag value, so mask it before any check
			errs.Register(opts.token)
		}
		if cmd.Name() == "upgrade" {
			return nil
		}
		return output.CheckFormat(opts.format)
	}
	flags := root.PersistentFlags()
	flags.StringP("format", "f", output.Text, "output format: text, json or jsonl")
	flags.Int("max-bytes", 20000, "cap on output bytes; 0 disables the cap")
	flags.String("config", "", "config file path; default: ./.jconf/config.toml, then the XDG config dir")
	flags.String("target", "", "target name from the config; default: its default")
	flags.String("token", "", "access token, at least 3 characters; wins over the keyring, the environment and the config")
	flags.Duration("timeout", 0, "per-request HTTP timeout (default: the target's timeout)")
	liblog.BindFlag(flags)
	cobrahelp.CompleteFlag(root, "target", completeTargets)
	root.AddCommand(newPageCmd(), newCommentCmd(), newAttachmentCmd(), newLabelCmd(), newSearchCmd())
	configcmd.Add(root, newConfigAdapter(root))
	upgrade.Register(root)
	return root
}

// optionsOf reads the global flags; timeout stays 0 unless the user set it, so the target wins.
func optionsOf(cmd *cobra.Command) options {
	flags := cmd.Root().PersistentFlags()
	format, _ := flags.GetString("format")
	maxBytes, _ := flags.GetInt("max-bytes")
	// An explicit --config outranks the environment; anything else is discovered later.
	path, _ := flags.GetString("config")
	if !flags.Changed("config") {
		path = os.Getenv(config.EnvPath)
	}
	target, _ := flags.GetString("target")
	token, _ := flags.GetString("token")
	verbose, _ := flags.GetCount("verbose")
	out := options{format: format, maxBytes: maxBytes, config: path, target: target, token: token, verbose: verbose}
	if flags.Changed("timeout") {
		out.timeout, _ = flags.GetDuration("timeout")
	}
	return out
}

// loggerOf builds this invocation's logger from the root's -v count and stderr.
func loggerOf(cmd *cobra.Command) liblog.Logger {
	opts := optionsOf(cmd)
	return liblog.FromCount(cmd.ErrOrStderr(), "jconf", opts.verbose)
}

// usageArgs turns cobra's argument-count errors into usage errors, code 2.
func usageArgs(check cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return errs.New(errs.Usage, "%s", err.Error())
		}
		return nil
	}
}

// report writes one line to stderr, scrubbed; a failing stderr has nowhere left to report.
func report(w io.Writer, line string) {
	if line == "" {
		return
	}
	_, _ = io.WriteString(w, errs.Scrub(strings.TrimSuffix(line, "\n"))+"\n")
}
