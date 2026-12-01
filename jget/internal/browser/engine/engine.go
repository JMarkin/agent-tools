// Package engine holds the render-engine decisions that start no process:
// artifact resolution, pre-flight checks, the argv of the runtime stub and
// readiness probing. Every outside effect is injected, so each branch is tested.
package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

const (
	// GuestPort is the engine control port inside the machine.
	GuestPort = 8787
	// DefaultBootBudget caps the readiness wait inside the caller's budget.
	DefaultBootBudget = 15 * time.Second
	// DefaultStartBudget caps create, image pull and start. The first start of a cold
	// host pulls the kitesurf image, which 15 s cannot cover.
	DefaultStartBudget = 20 * time.Minute
	// DefaultProbeInterval is the gap between /health probes (research D6).
	DefaultProbeInterval = 250 * time.Millisecond
	// probeTimeout bounds one probe on its own, so a hung engine cannot eat the budget.
	probeTimeout = 5 * time.Second
	// artifactName is fixed by the builder script, so nothing else names it (contract B1).
	artifactName = "kitesurf.smolmachine"
	// buildHint is the one command that produces the artifact (contract cli-surface).
	buildHint = "nix build .#kitesurf-smolmachine && ./result/bin/create-kitesurf-smolmachine "
	// smolvmHint points at the devShell that provides the sandbox runtime.
	smolvmHint = "nix develop"
	// kvmHint names the escape hatches on a host without hardware virtualisation.
	kvmHint = "pass --browser-path or --cdp-url, or run on a host with KVM"
)

// Artifact is the resolved engine image and whether it is one self-contained file.
type Artifact struct {
	Path       string
	SingleFile bool
}

// Resolve returns the first candidate that exists — configured path, then the cache
// directory, then the share directory next to the executable — after checking it runs.
// An existing but broken candidate is an error, never a reason to look further.
func Resolve(envPath, cacheDir, exePath string) (Artifact, error) {
	candidates := candidatePaths(envPath, cacheDir, exePath)
	for _, path := range candidates {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		artifact := Artifact{Path: path, SingleFile: !hasSidecar(path)}
		if err := artifact.Usable(); err != nil {
			return Artifact{}, err
		}
		return artifact, nil
	}
	return Artifact{}, missingArtifact(candidates, cacheDir)
}

// candidatePaths lists the lookup order the operator sees in the error message.
func candidatePaths(envPath, cacheDir, exePath string) []string {
	// exeDir/../share mirrors the installed layout: $out/bin/jget, $out/share/jget.
	sharePath := filepath.Join(filepath.Dir(exePath), "..", "share", "jget", artifactName)
	candidates := make([]string, 0, 3)
	if envPath != "" {
		candidates = append(candidates, envPath)
	}
	return append(candidates, filepath.Join(cacheDir, artifactName), sharePath)
}

// hasSidecar reports a split artifact; the builder packs a single file (contract B1),
// so a sidecar only appears when the operator packed without --single-file.
//
// shortcut: the sidecar is guessed as <artifact>.smolmachine, revisit when smolvm documents it
func hasSidecar(path string) bool {
	_, err := os.Stat(path + ".smolmachine")
	return err == nil
}

// missingArtifact names every place jget looked, so the operator edits the right path.
func missingArtifact(candidates []string, cacheDir string) error {
	verb := "is"
	if len(candidates) > 1 {
		verb = "are"
	}
	return errs.New(errs.Failure, "engine unavailable: %s %s missing",
		strings.Join(candidates, " and "), verb).
		WithHint("%s%s", buildHint, cacheDir)
}

// artifactFailure is the shared shape of an unusable-artifact error.
func artifactFailure(path, state, dir string) error {
	if path == "" {
		return errs.New(errs.Failure, "engine unavailable: artifact is missing").
			WithHint("%s<cache home>/jget", buildHint)
	}
	return errs.New(errs.Failure, "engine unavailable: %s %s", path, state).
		WithHint("%s%s", buildHint, dir)
}

// Usable reports whether the path is a regular executable file. A missing sidecar is
// not an error: a single-file artifact needs none (contract B1).
func (a Artifact) Usable() error {
	info, err := os.Stat(a.Path)
	switch {
	case err != nil:
		return artifactFailure(a.Path, "is missing", filepath.Dir(a.Path))
	case !info.Mode().IsRegular():
		return artifactFailure(a.Path, "is not a regular file", filepath.Dir(a.Path))
	case info.Mode().Perm()&0o111 == 0:
		return artifactFailure(a.Path, "is not executable", filepath.Dir(a.Path))
	}
	return nil
}

// Preflight fails fast on the host conditions that make a machine impossible, so the
// operator waits for an error instead of for a boot that cannot finish.
func Preflight(lookPath func(string) (string, error), kvmExists func() bool, goos string) error {
	if _, err := lookPath("smolvm"); err != nil {
		return errs.New(errs.Failure, "engine unavailable: cannot run smolvm").WithHint("%s", smolvmHint)
	}
	// macOS uses Hypervisor.framework, so /dev/kvm only gates Linux hosts.
	if goos == "linux" && !kvmExists() {
		return errs.New(errs.Failure,
			"engine unavailable: hardware virtualisation is not available (no /dev/kvm)").
			WithHint("%s", kvmHint)
	}
	return nil
}

// Mode is the render path the plan selected; it never changes inside one command.
type Mode string

// The four render paths. A machine render still reports resolved_mode=browser.
const (
	ModeNone    Mode = "none"
	ModeAttach  Mode = "attach"
	ModeLocal   Mode = "local-browser"
	ModeMachine Mode = "machine"
)

// Input is everything the render path decision reads, all of it injected.
type Input struct {
	NoBrowser     bool
	CDPURL        string
	BrowserPath   string
	Artifact      Artifact
	Remaining     time.Duration
	InjectCookies bool
	PortAlloc     func() (int, error)
}

// Plan is the decision record produced before any process starts.
type Plan struct {
	Mode          Mode
	CDPURL        string
	ExecPath      string
	Artifact      Artifact
	HostPort      int
	BootBudget    time.Duration
	RenderBudget  time.Duration
	InjectCookies bool
}

// Decide picks the render path once per command:
// no-browser > cdp-url > browser-path > machine.
func Decide(in Input) (Plan, error) {
	switch {
	case in.NoBrowser:
		return Plan{Mode: ModeNone}, nil
	case in.CDPURL != "":
		return Plan{Mode: ModeAttach, CDPURL: in.CDPURL}, nil
	case in.BrowserPath != "":
		return Plan{Mode: ModeLocal, ExecPath: in.BrowserPath}, nil
	}
	return machinePlan(in)
}

// machinePlan prepares the ephemeral machine: a usable artifact and a free port, before
// any process starts. A stub takes no name, so ownership needs no bookkeeping.
func machinePlan(in Input) (Plan, error) {
	if err := in.Artifact.Usable(); err != nil {
		return Plan{}, err
	}
	port, err := allocate(in.PortAlloc)
	if err != nil {
		return Plan{}, err
	}
	if port < 1 || port > 65535 {
		return Plan{}, errs.New(errs.Usage, "invalid host port: %d", port)
	}
	// The caller budget pays for boot and render, so nothing renders once it is gone.
	budget := in.Remaining
	if budget <= 0 {
		budget = DefaultBootBudget
	}
	return Plan{
		Mode:          ModeMachine,
		Artifact:      in.Artifact,
		HostPort:      port,
		BootBudget:    min(budget, DefaultBootBudget),
		RenderBudget:  budget,
		InjectCookies: in.InjectCookies,
	}, nil
}

// allocate uses the injected allocator, so the plan stays testable without sockets.
func allocate(fn func() (int, error)) (int, error) {
	if fn == nil {
		return FreePort()
	}
	return fn()
}

// RunArgs is the full argv for the artifact stub: it boots the image entrypoint in an
// ephemeral machine and tears it down when the process exits. --net gates egress and -p
// takes bare port numbers; smolvm rejects an address in -p.
func RunArgs(artifactPath string, hostPort int) []string {
	return []string{artifactPath, "run", "--net", "-p", fmt.Sprintf("%d:%d", hostPort, GuestPort)}
}

// Unavailable gives a pre-flight or artifact failure the documented message and exit
// code. An error that already carries a code keeps it: a malformed path is Usage.
func Unavailable(err error) error {
	if err == nil {
		return nil
	}
	var coded *errs.Error
	if errors.As(err, &coded) {
		return coded
	}
	// The cause is folded into the message, not attached: errs.Error appends a wrapped
	// cause to that line, and the contract fixes the line word for word.
	return errs.New(errs.Failure, "engine unavailable: %s", err.Error())
}
