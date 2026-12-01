// Package cli wires the command tree, flag parsing and exit codes.
package cli

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
)

// version is reported by --version and `jget version`; a var, ldflags cannot set a const.
var version = "dev"

// The engine build stamp: nix/package.nix sets both through ldflags, so what
// this binary expects can be printed without booting anything.
var (
	kitesurfDigest  = "unknown"
	kitesurfVersion = "unknown"
	kitesurfRef     = "unknown"
)

// app carries the resolved configuration and the output streams.
type app struct {
	cfg Config
	// project is the trusted .jget/settings.toml of the working tree, if any.
	project ProjectSettings
	// warmFactory overrides the warm machine in tests; nil means the real one.
	warmFactory func() (browser.Warm, error)

	out     io.Writer
	errOut  io.Writer
	diag    output.Diagnostics
	in      io.Reader
	printed bool
}

// Main runs the command tree and returns the process exit code.
func Main(args []string, out, errOut io.Writer) int {
	return MainWithInput(args, out, errOut, os.Stdin)
}

// MainWithInput runs the command tree with an explicit stdin.
func MainWithInput(args []string, out, errOut io.Writer, in io.Reader) int {
	a := newApp(out, errOut, in)
	root := newRoot(a)
	root.SetArgs(args)
	// An interrupt must reach the renderer so its machine stops with the process.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := root.ExecuteContext(ctx)
	if err == nil {
		return int(errs.OK)
	}
	// Flag and argument errors fail before preRun, so --color needs rebinding here.
	a.bindDiagnostics()
	a.diag.Notice("error", "%s", err)
	return int(errs.CodeOf(err))
}

// NewRoot builds the command tree bound to the given streams.
func NewRoot(out, errOut io.Writer) *cobra.Command {
	return NewRootWithInput(out, errOut, os.Stdin)
}

// NewRootWithInput builds the command tree with an explicit stdin.
func NewRootWithInput(out, errOut io.Writer, in io.Reader) *cobra.Command {
	return newRoot(newApp(out, errOut, in))
}

// newApp loads the configuration and binds the streams.
func newApp(out, errOut io.Writer, in io.Reader) *app {
	cfg, cfgErr := LoadConfig()
	a := &app{cfg: cfg, out: out, errOut: errOut, in: in}
	a.bindDiagnostics()
	if cfgErr != nil {
		// A broken config file must not stop the run, but the user has to hear about it.
		a.diag.Notice("warn", "config file ignored: %v", cfgErr)
	}
	a.loadSettings()
	return a
}

// loadSettings overlays the project file and reports why it was ignored.
func (a *app) loadSettings() {
	dir, err := os.Getwd()
	if err != nil {
		return
	}
	a.project = LoadSettings(&a.cfg, dir)
	if a.project.Refusal != "" {
		a.diag.Notice("warn", "%s", a.project.Refusal)
	}
	// A duplicate origin could send the wrong token, so it is never silent.
	for _, warning := range duplicateOrigins(a.project.Instances, a.cfg.Confluence.Instances) {
		a.diag.Notice("warn", "%s", warning)
	}
}

// bindDiagnostics points the diagnostic stream at the current --color value.
func (a *app) bindDiagnostics() {
	a.diag = output.NewDiagnostics(a.errOut, a.cfg.Color, a.cfg.Verbose)
}

// newRoot assembles the command tree around a resolved app.
func newRoot(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:               "jget",
		Short:             "Turn any URL into agent-ready markdown",
		Long:              "jget fetches a URL, extracts its content and prints markdown for an agent.\nDiagnostics go to stderr; stdout carries the payload only.",
		Version:           version,
		SilenceUsage:      true,
		SilenceErrors:     true,
		PersistentPreRunE: a.preRun,
		RunE: a.run(func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		}),
	}
	root.Args = noArgs
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		// Cobra's message is complete; formatting it as the wrap message doubles it.
		return errs.Wrap(errs.Usage, err, "bad command line")
	})
	a.registerFlags(root)
	root.AddCommand(a.versionCmd(), a.fetchCmd(), a.cacheCmd(), a.cookiesCmd(), a.sessionCmd(), a.contextCmd(), a.submitCmd(), a.loginCmd(), a.otpCmd(), a.doctorCmd(), a.validateCmd(), a.benchCmd(), a.fingerprintCmd(), a.browserCmd(), a.engineCmd())
	root.SetOut(a.out)
	root.SetErr(a.errOut)
	return root
}

// registerFlags binds every documented flag to the resolved configuration.
func (a *app) registerFlags(root *cobra.Command) {
	f := root.PersistentFlags()
	c := &a.cfg
	f.StringVar(&c.Format, "format", c.Format, "output format: md, json or jsonl")
	f.BoolVar(&c.Meta, "meta", c.Meta, "prepend YAML front matter to md output")
	f.IntVar(&c.MaxTokens, "max-tokens", c.MaxTokens, "cap the payload tokens, 0 turns the cap off")
	f.Int64Var(&c.MaxBodyBytes, "max-body-bytes", c.MaxBodyBytes, "cap the response body in bytes before parsing")
	f.DurationVar(&c.Timeout.Duration, "timeout", c.Timeout.Duration, "per-request timeout")
	f.StringVar(&c.Proxy, "proxy", c.Proxy, "proxy URL for every request")
	f.BoolVar(&c.NoImpersonate, "no-impersonate", c.NoImpersonate, "disable TLS fingerprint impersonation")
	f.BoolVar(&c.HTTP3, "http3", c.HTTP3, "try HTTP/3 and fall back to HTTP/2")
	f.BoolVar(&c.NoCache, "no-cache", c.NoCache, "skip the archive for this run")
	f.BoolVar(&c.Refresh, "refresh", c.Refresh, "force revalidation of a stored version")
	f.DurationVar(&c.MaxStale.Duration, "max-stale", c.MaxStale.Duration, "serve a stored version up to this age without revalidating")
	f.BoolVar(&c.Offline, "offline", c.Offline, "serve from the archive only")
	f.BoolVar(&c.NoArchive, "no-archive", c.NoArchive, "never write to the archive")
	f.BoolVar(&c.NoRaw, "no-raw", c.NoRaw, "store metadata and markdown, not raw bodies")
	f.StringVar(&c.ArchiveDir, "archive-dir", c.ArchiveDir, "archive root directory")
	// The detached reaper carries the state directory on its own argv.
	f.StringVar(&c.StateDir, "state-dir", c.StateDir, "state directory")
	_ = f.MarkHidden("state-dir")
	f.BoolVar(&c.NoBrowser, "no-browser", c.NoBrowser, "never start a browser")
	f.StringVar(&c.CDPURL, "cdp-url", c.CDPURL, "Chrome DevTools endpoint to attach to")
	f.StringVar(&c.BrowserPath, "browser-path", c.BrowserPath, "Chrome executable to launch")
	f.StringVar(&c.KitesurfArtifact, "kitesurf-artifact", c.KitesurfArtifact, "engine image the render machines start from")
	f.BoolVar(&c.NoVMCookies, "no-vm-cookies", c.NoVMCookies, "do not import browser cookies into the engine session")
	f.DurationVar(&c.EngineIdle.Duration, "engine-idle", c.EngineIdle.Duration, "stop the warm engine machine after this much idle time, 0 never stops it")
	f.BoolVar(&c.NoWarmEngine, "no-warm-engine", c.NoWarmEngine, "use a machine per render instead of the warm engine machine")
	f.StringVar(&c.Color, "color", c.Color, "color: auto, always or never")
	f.BoolVar(&c.Verbose, "verbose", c.Verbose, "print info diagnostics on stderr")
	f.StringVar(&c.Cookies, "cookies", c.Cookies, "cookie source: auto, chrome, brave, firefox, safari, edge or none")
	f.StringVar(&c.FirefoxProfile, "firefox-profile", c.FirefoxProfile, "Firefox profile dir or cookies.sqlite, overrides discovery")
	f.StringVar(&c.Session, "session", c.Session, "named encrypted cookie jar")
	f.StringVar(&c.Focus, "focus", c.Focus, "keep only the blocks that answer this query")
	f.BoolVar(&c.PrintConfig, "print-config", false, "print the resolved configuration and exit")
	// Completing a flag must stay offline: no engine boot, no request.
	_ = root.RegisterFlagCompletionFunc("format",
		cobra.FixedCompletions([]string{"md", "json", "jsonl"}, cobrahelp.NoFileComp))
	_ = root.RegisterFlagCompletionFunc("color",
		cobra.FixedCompletions([]string{"auto", "always", "never"}, cobrahelp.NoFileComp))
	_ = root.RegisterFlagCompletionFunc("cookies",
		cobra.FixedCompletions([]string{"auto", "chrome", "brave", "firefox", "safari", "edge", "none"},
			cobrahelp.NoFileComp))
}

// noArgs rejects unexpected positional arguments with a usage error.
func noArgs(_ *cobra.Command, args []string) error {
	if len(args) > 0 {
		return errs.New(errs.Usage, "unknown command %q", args[0])
	}
	return nil
}

// exactlyOne requires a single positional argument.
func exactlyOne(name string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != 1 {
			return errs.New(errs.Usage, "%s needs exactly one URL, got %d", name, len(args))
		}
		return nil
	}
}

// preRun validates the configuration and handles --print-config.
func (a *app) preRun(cmd *cobra.Command, _ []string) error {
	// Tab must work even with a broken config; cobra runs this hook for __complete too.
	if cmd.Name() == cobra.ShellCompRequestCmd {
		return nil
	}
	a.bindDiagnostics()
	if err := a.cfg.Validate(); err != nil {
		return err
	}
	if a.cfg.GuardBypass {
		a.diag.Notice("warn", "guard bypass enabled: bodies are delivered unscanned")
	}
	if !a.cfg.PrintConfig {
		return nil
	}
	rendered, err := a.cfg.Render()
	if err != nil {
		return errs.Wrap(errs.Failure, err, "render configuration")
	}
	if _, err := io.WriteString(a.out, rendered); err != nil {
		return errs.Wrap(errs.Failure, err, "write configuration")
	}
	a.printed = true
	return nil
}

// run wraps a command body so --print-config short-circuits every command.
func (a *app) run(fn func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if a.printed {
			return nil
		}
		return fn(cmd, args)
	}
}

// versionCmd prints the build version.
func (a *app) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  noArgs,
		RunE: a.run(func(cmd *cobra.Command, _ []string) error {
			_, err := io.WriteString(cmd.OutOrStdout(), "jget "+version+"\n")
			return err
		}),
	}
}
