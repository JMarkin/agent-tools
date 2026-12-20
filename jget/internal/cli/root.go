// Package cli wires the command tree, flag parsing and exit codes.
package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sync"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade"
)

// version is reported by --version and `jget version`; a var, ldflags cannot set a const.
var version = "dev"

var notifyUpgrade = upgrade.Notify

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
	// project is the located project settings file when that file is the config.
	project ProjectSettings
	// cfgPath is the config file the run resolved, used to name it in hints.
	cfgPath string
	// Missing explicit files and broken imports must not silently enable defaults.
	configErr error
	// hosts caches the resolved code hosts: resolving twice would repeat the
	// duplicate-origin warning.
	hostsMu    sync.Mutex
	hostsOnce  sync.Once
	hosts      []fetch.Entry
	hostsErr   error
	hostTokens map[string]codeHostToken
	// warmFactory overrides the warm machine in tests; nil means the real one.
	warmFactory func() (browser.Warm, error)
	// forcedBrowserFactory keeps forced-render tests independent of engine discovery.
	forcedBrowserFactory func() (fetch.Browser, error)

	out       io.Writer
	errOut    io.Writer
	diag      output.Diagnostics
	log       liblog.Logger
	verbosity *int
	in        io.Reader
	printed   bool
}

// Main runs the command tree and returns the process exit code.
func Main(args []string, out, errOut io.Writer) int {
	return MainWithInput(args, out, errOut, os.Stdin)
}

// MainWithInput runs the command tree with an explicit stdin.
func MainWithInput(args []string, out, errOut io.Writer, in io.Reader) int {
	a := defaultApp(out, errOut, in)
	root := a.rootForArgs(args)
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

func defaultApp(out, errOut io.Writer, in io.Reader) *app {
	a := &app{cfg: Default(), out: out, errOut: errOut, in: in}
	a.bindDiagnostics()
	return a
}

func (a *app) rootForArgs(args []string) *cobra.Command {
	// Config supplies flag defaults and may access credentials. Resolve upgrade before loading it.
	if slices.Contains(args, "upgrade") {
		root := newRoot(a)
		if cmd, _, err := root.Find(args); err == nil && cmd.Name() == "upgrade" {
			return root
		}
	}
	a.loadConfig("")
	return newRoot(a)
}

// newApp loads the configuration and binds the streams.
func newApp(out, errOut io.Writer, in io.Reader) *app {
	a := defaultApp(out, errOut, in)
	a.loadConfig("")
	return a
}

// loadConfig resolves the config file and the environment, and reports why a
// file was ignored. Nothing is created and a missing file is not an error.
func (a *app) loadConfig(explicit string) {
	a.cfg, a.project, a.configErr = Default(), ProjectSettings{}, nil
	loc, err := locate(explicit)
	if err != nil {
		a.diag.Notice("warn", "config file ignored: %v", err)
		a.cfg.applyEnv()
		return
	}
	a.cfgPath = loc.Path
	switch {
	case loc.Missing && loc.Explicit:
		// An explicit path never falls through to a discovered file: the caller
		// asked for that file, so a missing one is a config failure, not a warning.
		a.configErr = errs.New(errs.Config, "no config at %s", loc.Path)
		return
	case loc.Missing:
	case loc.Trusted:
		if err := a.cfg.loadFile(loc); err != nil {
			if errors.Is(err, libconfig.ErrImport) {
				a.configErr = err
				return
			}
			a.diag.Notice("warn", "config file ignored: %v", err)
		}
	default:
		a.loadProjectConfig(loc.Path)
	}
	a.cfg.applyEnv()
	// A duplicate origin could send the wrong token, so it is never silent.
	for _, warning := range duplicateOrigins(a.project.Instances, a.cfg.Confluence.Instances) {
		a.diag.Notice("warn", "%s", warning)
	}
}

// File permissions permit literals, but never grant access to secret stores.
func (a *app) loadProjectConfig(path string) {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	a.project = LoadSettings(&a.cfg, path)
	if a.project.importErr != nil {
		a.configErr = a.project.importErr
		return
	}
	if a.project.Refusal != "" {
		a.diag.Notice("warn", "%s", a.project.Refusal)
	}
	a.LoadProjectCredentials()
}

// applyConfigFlag resolves the config again when --config names a file. The file
// was loaded before cobra parsed the flags, so the flags typed by the user are
// re-applied afterwards: they win over the file, as documented.
func (a *app) applyConfigFlag(cmd *cobra.Command) error {
	flags := cmd.Root().PersistentFlags()
	if !flags.Changed("config") {
		return nil
	}
	path, err := flags.GetString("config")
	if err != nil {
		return errs.Wrap(errs.Usage, err, "read --config")
	}
	typed := make(map[string]string)
	// VisitAll, not Visit: cobra parses through the command's set, so only there
	// is the set of flags actually given.
	flags.VisitAll(func(f *pflag.Flag) {
		if f.Changed {
			typed[f.Name] = f.Value.String()
		}
	})
	a.loadConfig(path)
	for name, value := range typed {
		if err := flags.Set(name, value); err != nil {
			return errs.Wrap(errs.Usage, err, "apply --%s", name)
		}
	}
	return nil
}

// bindDiagnostics points the diagnostic stream at the current --color value and
// rebuilds the logger from the -v count plus the config-level verbose switch.
func (a *app) bindDiagnostics() {
	n := 0
	if a.verbosity != nil {
		n = *a.verbosity
	}
	if n > 0 {
		a.cfg.Verbose = true
	}
	a.diag = output.NewDiagnostics(a.errOut, a.cfg.Color, a.cfg.Verbose)
	a.log = liblog.FromCount(a.errOut, "jget", n).WithColor(liblog.ParseColor(a.cfg.Color))
	if a.cfg.Verbose {
		a.log = a.log.Raise(liblog.LevelInfo)
	}
	if a.cfgPath != "" {
		a.log.Debugf("config: %s", a.cfgPath)
	}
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
	configcmd.Add(root, a.configAdapter(root))
	root.AddCommand(a.versionCmd(), a.fetchCmd(), a.cacheCmd(), a.cookiesCmd(), a.sessionCmd(), a.contextCmd(), a.submitCmd(), a.loginCmd(), a.otpCmd(), a.doctorCmd(), a.validateCmd(), a.benchCmd(), a.fingerprintCmd(), a.browserCmd(), a.engineCmd())
	root.SetOut(a.out)
	root.SetErr(a.errOut)
	upgrade.Register(root)
	return root
}

// registerFlags binds every documented flag to the resolved configuration.
func (a *app) registerFlags(root *cobra.Command) {
	f := root.PersistentFlags()
	c := &a.cfg
	f.String("config", "", "config file path; default: .jget/settings.toml, then the XDG config dir, then ~/.config")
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
	a.verbosity = liblog.BindFlag(f)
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
	// Completion and self-update must work even with a broken config.
	switch cmd.Name() {
	case "upgrade":
		if a.cfg.PrintConfig {
			return errs.New(errs.Usage, "--print-config cannot be used with upgrade")
		}
		return nil
	case cobra.ShellCompRequestCmd:
		return nil
	}
	if err := a.prepareConfig(cmd); err != nil {
		return err
	}
	if !a.cfg.PrintConfig {
		if !a.cfg.Offline {
			notifyUpgrade(cmd.Root())
		}
		return nil
	}
	rendered, err := a.printableConfig()
	if err != nil {
		return errs.Wrap(errs.Failure, err, "render configuration")
	}
	if _, err := io.WriteString(a.out, rendered); err != nil {
		return errs.Wrap(errs.Failure, err, "write configuration")
	}
	a.printed = true
	return nil
}

func (a *app) prepareConfig(cmd *cobra.Command) error {
	if err := a.applyConfigFlag(cmd); err != nil {
		return err
	}
	if a.configErr != nil {
		return a.configErr
	}
	a.bindDiagnostics()
	if err := a.cfg.Validate(); err != nil {
		return err
	}
	// Validate declarations without resolving credentials for unrelated commands.
	if _, err := a.codeHosts(); err != nil {
		return err
	}
	if a.cfg.GuardBypass {
		a.diag.Notice("warn", "guard bypass enabled: bodies are delivered unscanned")
	}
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
