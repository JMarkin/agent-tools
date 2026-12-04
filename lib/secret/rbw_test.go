package secret

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Golden stderr lines, copied verbatim from the rbw 1.15.0 probe (research R-06).
const (
	stderrAgentLocked    = "rbw unlocked: agent is locked"
	stderrNoAgent        = "rbw unlocked: agent not running"
	stderrPinentryIoctl  = "rbw get: failed to read password from pinentry: pinentry error: Inappropriate ioctl for device <Pinentry>"
	stderrPinentryNoDev  = "rbw get: failed to read password from pinentry: pinentry error: No such device or address <Pinentry>"
	stderrPinentryCancel = "rbw get: failed to read password from pinentry: pinentry error: pinentry cancelled" //nolint:misspell // verbatim rbw output
)

// call is one invocation the fake runner answers.
type call struct {
	name string
	args []string
}

// swapRun replaces the exec seam for one test and records every call.
func swapRun(t *testing.T, answer func(ctx context.Context, c call) (stdout, stderr []byte, err error)) *[]call {
	t.Helper()
	calls := &[]call{}
	previous := runKeyring
	runKeyring = func(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
		current := call{name: name, args: args}
		*calls = append(*calls, current)
		return answer(ctx, current)
	}
	t.Cleanup(func() { runKeyring = previous })
	return calls
}

// scripted answers the read with one failure and the agent probe with another.
func scripted(readOut, readStderr string, readErr error, probeStderr string, probeErr error) func(context.Context, call) ([]byte, []byte, error) {
	return func(_ context.Context, c call) ([]byte, []byte, error) {
		if len(c.args) > 0 && c.args[0] == "unlocked" {
			return nil, []byte(probeStderr), probeErr
		}
		return []byte(readOut), []byte(readStderr), readErr
	}
}

func TestRBWReturnsThePassword(t *testing.T) {
	tests := []struct {
		name    string
		stdout  string
		want    string
		wantErr bool
	}{
		{name: "bare password line", stdout: "pa55word\n", want: "pa55word"},
		{name: "crlf trimmed", stdout: "pa55word\r\n", want: "pa55word"},
		{name: "no trailing newline", stdout: "pa55word", want: "pa55word"},
		{name: "empty output", stdout: "", wantErr: true},
		{name: "newline only", stdout: "\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			swapRun(t, scripted(tt.stdout, "", nil, "", nil))
			got, err := RBW("jmmail", "user@example.com")
			if tt.wantErr {
				if err == nil {
					t.Fatalf("empty output must fail, got %q", got)
				}
				if got != "" {
					t.Fatalf("value = %q, want empty", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("rbw: %v", err)
			}
			if got != tt.want {
				t.Fatalf("value = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRBWSendsGetWithoutRaw(t *testing.T) {
	calls := swapRun(t, scripted("pa55word\n", "", nil, "", nil))
	if _, err := RBW("jmmail", "user@example.com"); err != nil {
		t.Fatalf("rbw: %v", err)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(*calls))
	}
	first := (*calls)[0]
	if first.name != "rbw" {
		t.Errorf("binary = %q, want rbw", first.name)
	}
	want := []string{"get", "jmmail", "user@example.com"}
	if strings.Join(first.args, " ") != strings.Join(want, " ") {
		t.Errorf("argv = %v, want %v", first.args, want)
	}
	for _, arg := range first.args {
		if arg == "--raw" {
			t.Errorf("argv carries --raw: %v", first.args)
		}
	}
}

func TestRBWIsBoundedByTwoSeconds(t *testing.T) {
	swapRun(t, func(ctx context.Context, _ call) ([]byte, []byte, error) {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("the read got no deadline")
		} else if budget := time.Until(deadline); budget > 2*time.Second+100*time.Millisecond {
			t.Errorf("budget = %v, want about 2s", budget)
		}
		return []byte("pa55word\n"), nil, nil
	})
	if _, err := RBW("jmmail", "user@example.com"); err != nil {
		t.Fatalf("rbw: %v", err)
	}
}

func TestRBWFailsOnAMissingBinaryAndOnTimeout(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{name: "missing binary", err: exec.ErrNotFound},
		{name: "non-zero exit", err: errors.New("exit status 1")},
		{name: "timeout", err: context.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			swapRun(t, func(context.Context, call) ([]byte, []byte, error) {
				return nil, nil, tt.err
			})
			if _, err := RBW("jmmail", "user@example.com"); err == nil {
				t.Fatal("a failed read must fail")
			}
		})
	}
}

func TestRBWNeverSurfacesStderr(t *testing.T) {
	const sentinel = "p4ssword-from-stderr"
	swapRun(t, scripted("", sentinel, errors.New("exit status 1"), sentinel, errors.New("exit status 1")))
	_, err := RBW("jmmail", "user@example.com")
	if err == nil {
		t.Fatal("a failed read must fail")
	}
	if strings.Contains(err.Error(), sentinel) {
		t.Fatalf("stderr leaked into the error: %v", err)
	}
}

func TestRBWClassifiesTheLockedState(t *testing.T) {
	tests := []struct {
		name       string
		readStderr string
		probe      string
		probeErr   error
		wantLocked bool
	}{
		{name: "agent is locked", readStderr: stderrPinentryIoctl, probe: stderrAgentLocked, probeErr: errors.New("exit status 1"), wantLocked: true},
		{name: "agent not running", readStderr: stderrNoAgent, probe: stderrNoAgent, probeErr: errors.New("exit status 1"), wantLocked: true},
		{name: "probe succeeds", readStderr: stderrPinentryIoctl, probe: "unlocked"},
		{name: "pinentry failure", readStderr: stderrPinentryCancel, probe: stderrPinentryCancel, probeErr: errors.New("exit status 1")},
		{name: "inappropriate ioctl", readStderr: stderrPinentryIoctl, probe: stderrPinentryIoctl, probeErr: errors.New("exit status 1")},
		{name: "no such device", readStderr: stderrPinentryNoDev, probe: stderrPinentryNoDev, probeErr: errors.New("exit status 1")},
		{name: "any other failure", readStderr: "rbw get: entry not found", probe: "rbw unlocked: boom", probeErr: errors.New("exit status 2")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			swapRun(t, scripted("", tt.readStderr, errors.New("exit status 1"), tt.probe, tt.probeErr))
			_, err := RBW("jmmail", "user@example.com")
			if err == nil {
				t.Fatal("a failed read must fail")
			}
			if got := errors.Is(err, ErrLocked); got != tt.wantLocked {
				t.Fatalf("locked = %v, want %v (err %v)", got, tt.wantLocked, err)
			}
			if strings.Contains(err.Error(), tt.probe) {
				t.Fatalf("probe output leaked into the error: %v", err)
			}
		})
	}
}

func TestRBWProbesTheAgentOnceAndNeverUnlocks(t *testing.T) {
	tests := []struct {
		name      string
		readOut   string
		readErr   error
		wantCalls string
	}{
		{name: "successful read", readOut: "pa55word\n", wantCalls: "get jmmail user@example.com"},
		{name: "failed read with empty stdout", readErr: errors.New("exit status 1"), wantCalls: "get jmmail user@example.com,unlocked"},
		{name: "failed read that printed a value", readOut: "pa55word", readErr: errors.New("exit status 1"), wantCalls: "get jmmail user@example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := swapRun(t, scripted(tt.readOut, stderrAgentLocked, tt.readErr, "", nil))
			if _, err := RBW("jmmail", "user@example.com"); errors.Is(err, ErrLocked) {
				t.Fatalf("unexpected lock: %v", err)
			}
			got := make([]string, 0, len(*calls))
			for _, current := range *calls {
				if current.name != "rbw" {
					t.Errorf("binary = %q, want rbw", current.name)
				}
				for _, arg := range current.args {
					if arg == "unlock" || arg == "stop-agent" {
						t.Fatalf("rbw %s must never run: %v", arg, current.args)
					}
				}
				got = append(got, strings.Join(current.args, " "))
			}
			if strings.Join(got, ",") != tt.wantCalls {
				t.Fatalf("calls = %v, want %s", got, tt.wantCalls)
			}
		})
	}
}

// TestExecGroupKillsTheWholeTree proves the deadline kills a helper a backend
// spawned: killing only the direct child leaves a pinentry holding the terminal.
func TestExecGroupKillsTheWholeTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no process groups on windows")
	}
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}

	beat := filepath.Join(t.TempDir(), "beat")
	script := "(while :; do echo helper >> " + beat + "; sleep 0.05; done) & " +
		"while :; do echo main >> " + beat + "; sleep 0.05; done"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := execGroup(ctx, shell, "-c", script)
		done <- err
	}()

	waitForBeat(t, beat, "helper")
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the deadline did not end the process")
	}

	before := countBeat(t, beat, "helper")
	time.Sleep(300 * time.Millisecond)
	if after := countBeat(t, beat, "helper"); after != before {
		t.Fatalf("the helper survived the deadline: %d then %d ticks", before, after)
	}
}

func waitForBeat(t *testing.T, beat, marker string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if countBeat(t, beat, marker) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the %s process never started", marker)
}

func countBeat(t *testing.T, beat, marker string) int {
	t.Helper()
	raw, err := os.ReadFile(beat)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatalf("read beat: %v", err)
	}
	return strings.Count(string(raw), marker)
}
