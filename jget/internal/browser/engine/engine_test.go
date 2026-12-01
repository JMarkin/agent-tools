package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// writeArtifact drops a stub file at path, creating its parents.
func writeArtifact(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// checkFailure asserts an engine error and the message fragments it must carry.
func checkFailure(t *testing.T, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("want an engine failure, got nil")
	}
	if got := errs.CodeOf(err); got != errs.Failure {
		t.Fatalf("code = %d, want %d (%v)", got, errs.Failure, err)
	}
	for _, fragment := range want {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error %q does not mention %q", err.Error(), fragment)
		}
	}
}

// layout is one temporary nix-style tree: cache dir, exe and share dir.
type layout struct {
	cacheDir  string
	exePath   string
	envPath   string
	cachePath string
	sharePath string
}

func newLayout(t *testing.T) layout {
	t.Helper()
	root := t.TempDir()
	l := layout{
		cacheDir: filepath.Join(root, "cache", "jget"),
		exePath:  filepath.Join(root, "bin", "jget"),
		envPath:  filepath.Join(root, "env", artifactName),
	}
	l.cachePath = filepath.Join(l.cacheDir, artifactName)
	l.sharePath = filepath.Join(root, "share", "jget", artifactName)
	return l
}

func TestResolveOrder(t *testing.T) {
	t.Parallel()
	t.Run("env path wins", func(t *testing.T) {
		t.Parallel()
		l := newLayout(t)
		writeArtifact(t, l.sharePath, 0o755)
		writeArtifact(t, l.cachePath, 0o755)
		writeArtifact(t, l.envPath, 0o755)
		checkResolved(t, l.envPath, l.cacheDir, l.exePath, l.envPath)
	})
	t.Run("cache wins over share", func(t *testing.T) {
		t.Parallel()
		l := newLayout(t)
		writeArtifact(t, l.sharePath, 0o755)
		writeArtifact(t, l.cachePath, 0o755)
		checkResolved(t, "", l.cacheDir, l.exePath, l.cachePath)
	})
	t.Run("share is the last resort", func(t *testing.T) {
		t.Parallel()
		l := newLayout(t)
		writeArtifact(t, l.sharePath, 0o755)
		checkResolved(t, "", l.cacheDir, l.exePath, l.sharePath)
	})
	t.Run("an absent env path falls through to the cache", func(t *testing.T) {
		t.Parallel()
		l := newLayout(t)
		writeArtifact(t, l.cachePath, 0o755)
		checkResolved(t, l.envPath, l.cacheDir, l.exePath, l.cachePath)
	})
}

// TestResolveBrokenCandidate pins that an existing but unusable candidate is reported,
// never skipped: a stale cache artifact must fail loudly instead of hiding.
func TestResolveBrokenCandidate(t *testing.T) {
	t.Parallel()
	t.Run("directory", func(t *testing.T) {
		t.Parallel()
		l := newLayout(t)
		if err := os.MkdirAll(l.envPath, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", l.envPath, err)
		}
		writeArtifact(t, l.cachePath, 0o755)
		_, err := Resolve(l.envPath, l.cacheDir, l.exePath)
		checkFailure(t, err, "engine unavailable:", l.envPath, "is not a regular file", buildHint)
	})
	t.Run("not executable", func(t *testing.T) {
		t.Parallel()
		l := newLayout(t)
		writeArtifact(t, l.cachePath, 0o644)
		writeArtifact(t, l.sharePath, 0o755)
		_, err := Resolve("", l.cacheDir, l.exePath)
		checkFailure(t, err, "engine unavailable:", l.cachePath, "is not executable", buildHint)
	})
}

// checkResolved asserts the path Resolve picks for one layout.
func checkResolved(t *testing.T, envPath, cacheDir, exePath, want string) {
	t.Helper()
	got, err := Resolve(envPath, cacheDir, exePath)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Path != want {
		t.Fatalf("Path = %q, want %q", got.Path, want)
	}
	if !got.SingleFile {
		t.Fatal("a stub without a sidecar is a single-file artifact")
	}
}

func TestResolveWithSidecar(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	writeArtifact(t, l.cachePath, 0o755)
	writeArtifact(t, l.cachePath+".smolmachine", 0o644)

	got, err := Resolve("", l.cacheDir, l.exePath)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.SingleFile {
		t.Fatal("a sidecar present means a split artifact")
	}
}

func TestResolveMissing(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	_, err := Resolve(l.envPath, l.cacheDir, l.exePath)
	checkFailure(t, err, l.envPath, l.cachePath, "missing", "engine unavailable:")
	if !strings.Contains(err.Error(), buildHint+l.cacheDir) {
		t.Fatalf("hint must name the build command and the cache dir, got %q", err.Error())
	}
	if got := strings.Count(err.Error(), "\n"); got != 1 {
		t.Fatalf("want one message line and one hint line, got %d newlines in %q", got, err.Error())
	}

	_, err = Resolve("", l.cacheDir, l.exePath)
	checkFailure(t, err, l.cachePath, "missing")
}

func TestUsable(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	executable := filepath.Join(root, artifactName)
	writeArtifact(t, executable, 0o755)
	plain := filepath.Join(root, "plain.smolmachine")
	writeArtifact(t, plain, 0o644)
	dir := filepath.Join(root, "dir.smolmachine")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}

	cases := []struct {
		name     string
		artifact Artifact
		want     string
	}{
		{"executable", Artifact{Path: executable, SingleFile: true}, ""},
		{"missing", Artifact{Path: filepath.Join(root, "gone")}, "is missing"},
		{"not executable", Artifact{Path: plain}, "is not executable"},
		{"directory", Artifact{Path: dir}, "is not a regular file"},
		{"no path", Artifact{}, "artifact is missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.artifact.Usable()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Usable() = %v, want nil", err)
				}
				return
			}
			checkFailure(t, err, tc.want, "engine unavailable:")
		})
	}
}

func TestPreflight(t *testing.T) {
	t.Parallel()
	okLook := func(string) (string, error) { return "/nix/store/smolvm/bin/smolvm", nil }
	noLook := func(string) (string, error) { return "", errors.New("executable file not found in $PATH") }
	yes := func() bool { return true }
	no := func() bool { return false }

	cases := []struct {
		name    string
		look    func(string) (string, error)
		kvm     func() bool
		goos    string
		want    string
		wantNil bool
	}{
		{"ready", okLook, yes, "linux", "", true},
		{"no smolvm", noLook, yes, "linux", "engine unavailable: cannot run smolvm", false},
		{"no kvm", okLook, no, "linux", "hardware virtualisation is not available", false},
		{"darwin has no /dev/kvm", okLook, no, "darwin", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := Preflight(tc.look, tc.kvm, tc.goos)
			if tc.wantNil {
				if err != nil {
					t.Fatalf("Preflight() = %v, want nil", err)
				}
				return
			}
			checkFailure(t, err, tc.want)
			if !strings.Contains(err.Error(), "hint:") {
				t.Fatalf("every unavailable engine carries a hint, got %q", err.Error())
			}
		})
	}
}

func TestPreflightHints(t *testing.T) {
	t.Parallel()
	noLook := func(string) (string, error) { return "", errors.New("not found") }
	err := Preflight(noLook, func() bool { return true }, "linux")
	checkFailure(t, err, smolvmHint)

	err = Preflight(func(string) (string, error) { return "/smolvm", nil }, func() bool { return false }, "linux")
	checkFailure(t, err, kvmHint)
}

func TestPreflightChecksRuntimeBeforeKVM(t *testing.T) {
	t.Parallel()
	kvm := func() bool {
		t.Error("/dev/kvm must not be probed when smolvm is missing")
		return false
	}
	err := Preflight(func(string) (string, error) { return "", errors.New("not found") }, kvm, "linux")
	checkFailure(t, err, "cannot run smolvm")
}

func TestRunArgs(t *testing.T) {
	t.Parallel()
	artifact := "/cache/jget/kitesurf.smolmachine"
	got := RunArgs(artifact, 49152)
	want := []string{artifact, "run", "--net", "-p", "49152:8787"}
	if !slices.Equal(got, want) {
		t.Fatalf("RunArgs() = %q, want %q", got, want)
	}
}

// TestRunArgsPublishesOnlyThePort pins the shape smolvm accepts: no mount, no ssh agent,
// no system mounts, and -p carrying bare port numbers (an IP there is rejected).
func TestRunArgsPublishesOnlyThePort(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	artifact := filepath.Join(root, artifactName)
	writeArtifact(t, artifact, 0o755)

	argv := RunArgs(artifact, 5000)
	forbidden := []string{"-v", "--volume", "--allow-system-mounts", "--ssh-agent", "machine", "--from"}
	last := len(argv) - 1
	for i, arg := range argv {
		if i < last && strings.Contains(arg, ":") {
			t.Fatalf("argv %q carries a colon before the port pair", argv)
		}
		if slices.Contains(forbidden, arg) {
			t.Fatalf("argv %q must not carry %q", argv, arg)
		}
		if strings.Contains(arg, root) && arg != artifact {
			t.Fatalf("argv %q carries the host path %q", argv, arg)
		}
	}
	pair := argv[last]
	if strings.Contains(pair, "127.0.0.1") || strings.Count(pair, ":") != 1 {
		t.Fatalf("port pair = %q, want <hostPort>:<guestPort>", pair)
	}
	if want := "5000:8787"; pair != want {
		t.Fatalf("port pair = %q, want %q", pair, want)
	}
}

func TestGuestPort(t *testing.T) {
	t.Parallel()
	if GuestPort != 8787 {
		t.Fatalf("GuestPort = %d, want 8787", GuestPort)
	}
}

func TestDecidePrecedence(t *testing.T) {
	t.Parallel()
	noPort := func() (int, error) {
		t.Error("port allocation must not happen on a non-machine path")
		return 0, errors.New("unexpected")
	}
	cases := []struct {
		name string
		in   Input
		want Mode
	}{
		{
			"no-browser beats everything",
			Input{NoBrowser: true, CDPURL: "ws://host:9222", BrowserPath: "/chrome",
				Artifact: Artifact{Path: "/elsewhere"}, PortAlloc: noPort},
			ModeNone,
		},
		{
			"cdp-url beats browser-path and the machine",
			Input{CDPURL: "ws://host:9222", BrowserPath: "/chrome",
				Artifact: Artifact{Path: "/elsewhere"}, PortAlloc: noPort},
			ModeAttach,
		},
		{
			"browser-path beats the machine",
			Input{BrowserPath: "/chrome", Artifact: Artifact{Path: "/elsewhere"}, PortAlloc: noPort},
			ModeLocal,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Decide(tc.in)
			if err != nil {
				t.Fatalf("Decide: %v", err)
			}
			if got.Mode != tc.want {
				t.Fatalf("Mode = %q, want %q", got.Mode, tc.want)
			}
		})
	}
}

func TestDecideAttach(t *testing.T) {
	t.Parallel()
	got, err := Decide(Input{CDPURL: "ws://127.0.0.1:9222/devtools/browser/x"})
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if got.CDPURL != "ws://127.0.0.1:9222/devtools/browser/x" {
		t.Fatalf("CDPURL = %q", got.CDPURL)
	}
	if got.ExecPath != "" || got.HostPort != 0 {
		t.Fatalf("attach plan must carry no machine: %+v", got)
	}
}

func TestDecideLocalBrowser(t *testing.T) {
	t.Parallel()
	got, err := Decide(Input{BrowserPath: "/usr/bin/chromium"})
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if got.ExecPath != "/usr/bin/chromium" {
		t.Fatalf("ExecPath = %q", got.ExecPath)
	}
	if got.HostPort != 0 {
		t.Fatalf("local plan must carry no machine: %+v", got)
	}
}

func TestDecideMachine(t *testing.T) {
	t.Parallel()
	artifact := Artifact{Path: writeExecutable(t), SingleFile: true}
	got, err := Decide(Input{
		Artifact:      artifact,
		Remaining:     30 * time.Second,
		InjectCookies: true,
		PortAlloc:     func() (int, error) { return 4242, nil },
	})
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	want := Plan{
		Mode:          ModeMachine,
		Artifact:      artifact,
		HostPort:      4242,
		BootBudget:    DefaultBootBudget,
		RenderBudget:  30 * time.Second,
		InjectCookies: true,
	}
	if got != want {
		t.Fatalf("Plan = %+v, want %+v", got, want)
	}
}

// writeExecutable returns a fresh executable artifact path inside a temp dir.
func writeExecutable(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), artifactName)
	writeArtifact(t, path, 0o755)
	return path
}

func TestDecideBudgets(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		remaining time.Duration
		wantBoot  time.Duration
		wantTotal time.Duration
	}{
		{"unset falls back to the boot budget", 0, DefaultBootBudget, DefaultBootBudget},
		{"short budget is the boot budget", 4 * time.Second, 4 * time.Second, 4 * time.Second},
		{"long budget keeps the rest for the render", 2 * time.Minute, DefaultBootBudget, 2 * time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Decide(Input{
				Artifact:  Artifact{Path: writeExecutable(t), SingleFile: true},
				Remaining: tc.remaining,
				PortAlloc: func() (int, error) { return 4242, nil },
			})
			if err != nil {
				t.Fatalf("Decide: %v", err)
			}
			if got.BootBudget != tc.wantBoot || got.RenderBudget != tc.wantTotal {
				t.Fatalf("budgets = %v/%v, want %v/%v", got.BootBudget, got.RenderBudget, tc.wantBoot, tc.wantTotal)
			}
		})
	}
}

func TestDecideRejectsUnusableArtifact(t *testing.T) {
	t.Parallel()
	_, err := Decide(Input{Artifact: Artifact{Path: filepath.Join(t.TempDir(), artifactName)}})
	checkFailure(t, err, "engine unavailable:", "is missing")
}

func TestDecidePortFailure(t *testing.T) {
	t.Parallel()
	boom := errors.New("no free port")
	_, err := Decide(Input{
		Artifact:  Artifact{Path: writeExecutable(t), SingleFile: true},
		PortAlloc: func() (int, error) { return 0, boom },
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Decide() = %v, want the allocation error", err)
	}
}

// TestDecideRejectsInvalidPort pins that a broken allocator never reaches the argv.
func TestDecideRejectsInvalidPort(t *testing.T) {
	t.Parallel()
	for _, port := range []int{0, -1, 65536} {
		_, err := Decide(Input{
			Artifact:  Artifact{Path: writeExecutable(t), SingleFile: true},
			PortAlloc: func() (int, error) { return port, nil },
		})
		if got := errs.CodeOf(err); got != errs.Usage {
			t.Fatalf("port %d: code = %d, want %d (%v)", port, got, errs.Usage, err)
		}
		if !strings.Contains(err.Error(), "invalid host port") {
			t.Fatalf("port %d: error %q must name the invalid host port", port, err.Error())
		}
	}
}

func TestDecideDefaultPortAllocator(t *testing.T) {
	t.Parallel()
	got, err := Decide(Input{Artifact: Artifact{Path: writeExecutable(t), SingleFile: true}})
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if got.HostPort <= 0 || got.HostPort > 65535 {
		t.Fatalf("HostPort = %d, want a real port", got.HostPort)
	}
}

func TestUnavailable(t *testing.T) {
	t.Parallel()
	if err := Unavailable(nil); err != nil {
		t.Fatalf("Unavailable(nil) = %v, want nil", err)
	}
	got := Unavailable(errors.New("boom"))
	checkFailure(t, got, "engine unavailable: boom")

	usage := errs.New(errs.Usage, "malformed artifact path")
	if passed := Unavailable(usage); passed != error(usage) {
		t.Fatalf("a coded error must pass through unchanged, got %v", passed)
	}
}
