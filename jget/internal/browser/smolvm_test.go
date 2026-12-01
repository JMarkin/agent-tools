package browser

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// hostPortArg is the -p value: a bare host port, then the guest port.
var hostPortArg = regexp.MustCompile(`^\d+:8787$`)

// fakeArtifact writes an executable stub that records its argv and pid, then runs body.
// The real artifact is a self-contained binary; the launcher cannot tell the difference.
func fakeArtifact(t *testing.T, body string) (artifact, argvFile, pidFile string) {
	t.Helper()
	dir := t.TempDir()
	artifact = filepath.Join(dir, "kitesurf.smolmachine")
	argvFile = filepath.Join(dir, "argv")
	pidFile = filepath.Join(dir, "pid")
	script := "#!/bin/sh\nprintf '%s\\n' \"$0\" \"$@\" > " + argvFile + "\necho $$ > " + pidFile + "\n" + body + "\n"
	if err := os.WriteFile(artifact, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return artifact, argvFile, pidFile
}

// recordedArgs reads the argv the stub wrote.
func recordedArgs(t *testing.T, argvFile string) []string {
	t.Helper()
	raw, err := os.ReadFile(argvFile) //nolint:gosec // the path is a test fixture
	if err != nil {
		t.Fatalf("the stub recorded no argv: %v", err)
	}
	return strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
}

// stubPid reads the pid the stub held.
func stubPid(t *testing.T, pidFile string) int {
	t.Helper()
	raw, err := os.ReadFile(pidFile) //nolint:gosec // the path is a test fixture
	if err != nil {
		t.Fatalf("the stub recorded no pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("stub pid %q is not a number: %v", raw, err)
	}
	return pid
}

// processAlive reports whether pid still exists, so a leaked stub fails the test.
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

// TestLauncherArgvKeepsTheMachineIsolated asserts the whole argv a failed start issued:
// no mount and no guest-to-host loopback grant, and no stub left behind.
func TestLauncherArgvKeepsTheMachineIsolated(t *testing.T) {
	artifact, argvFile, pidFile := fakeArtifact(t, "exit 1")
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	if _, _, err := (&Launcher{Artifact: artifact}).Start(ctx); errs.CodeOf(err) != errs.Failure {
		t.Fatalf("code = %d, want failure: %v", errs.CodeOf(err), err)
	}
	wantIsolationArgv(t, recordedArgs(t, argvFile), artifact)
	if pid := stubPid(t, pidFile); processAlive(pid) {
		t.Fatalf("the stub pid %d survives a failed start", pid)
	}
}

// wantIsolationArgv checks the argv is exactly the stub, run --net -p <port>:8787.
func wantIsolationArgv(t *testing.T, args []string, artifact string) {
	t.Helper()
	if len(args) != 5 || args[0] != artifact || args[1] != "run" || args[2] != "--net" || args[3] != "-p" {
		t.Fatalf("argv = %q, want the artifact then run --net -p <port>:8787", args)
	}
	if !hostPortArg.MatchString(args[4]) {
		t.Fatalf("port argument = %q, want <host port>:8787", args[4])
	}
	for _, arg := range args {
		if grantsHost(arg) {
			t.Fatalf("argv grants the machine a host capability: %q", args)
		}
	}
}

// grantsHost reports a mount or a capability flag the machine must never see.
func grantsHost(arg string) bool {
	return arg == "-v" || strings.HasPrefix(arg, "--volume") || arg == "--allow-system-mounts"
}

// TestLauncherStopKillsASleepingStub pins the stop path: a machine that never becomes
// healthy is terminated inside stopGrace, so no machine outlives the fetch.
func TestLauncherStopKillsASleepingStub(t *testing.T) {
	artifact, _, pidFile := fakeArtifact(t, "exec sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, _, err := (&Launcher{Artifact: artifact}).Start(ctx)
	elapsed := time.Since(start)
	if errs.CodeOf(err) != errs.Failure {
		t.Fatalf("code = %d, want failure: %v", errs.CodeOf(err), err)
	}
	if elapsed >= stopGrace {
		t.Fatalf("start took %v, want the stop inside %v", elapsed, stopGrace)
	}
	if pid := stubPid(t, pidFile); processAlive(pid) {
		t.Fatalf("the stub pid %d survives the stop", pid)
	}
}
