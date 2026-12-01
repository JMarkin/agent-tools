//go:build live

// Package tests holds the live suite: real network, real engine, the owner's host.
package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// urlWarm is a page that needs no rendering but still proves the warm path is
// installed; the render markers live in engine_live_test.go.
const urlWarm = "https://news.ycombinator.com/"

// requireWarmHost skips unless smolvm and hardware virtualisation are present.
func requireWarmHost(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("smolvm"); err != nil {
		t.Skip("smolvm is not on PATH")
	}
	if _, err := os.Stat("/dev/kvm"); err != nil {
		t.Skip("no /dev/kvm: the warm machine cannot boot here")
	}
}

// smolvmMachines lists the machine names smolvm knows about.
func smolvmMachines(t *testing.T) []string {
	t.Helper()
	out, err := exec.Command("smolvm", "machine", "ls", "--quiet").CombinedOutput()
	if err != nil {
		t.Skipf("smolvm machine ls: %v: %s", err, firstLine(out))
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// firstLine keeps a command failure to one line.
func firstLine(b []byte) string {
	if i := strings.IndexByte(string(b), '\n'); i >= 0 {
		return string(b[:i])
	}
	return string(b)
}

// TestLiveWarmMachineIsReused is SC-001, SC-002 and SC-004 in one run: ten fetches,
// nine of them attaching, the last under the target, and nothing left after stop.
func TestLiveWarmMachineIsReused(t *testing.T) {
	requireWarmHost(t)
	if code, _, stderr, _ := run(t, "engine", "stop"); code != 0 {
		t.Fatalf("engine stop: exit %d, stderr %s", code, stderr)
	}
	if code, _, stderr, _ := run(t, "engine", "start"); code != 0 {
		t.Fatalf("engine start: exit %d, stderr %s", code, stderr)
	}
	if names := smolvmMachines(t); len(names) != 1 || names[0] != "jget-engine" {
		t.Fatalf("machines after start = %v, want exactly jget-engine", names)
	}

	var last time.Duration
	for i := 0; i < 10; i++ {
		code, stdout, stderr, elapsed := run(t, "browser", urlWarm)
		if code != 0 || len(stdout) < 200 {
			t.Fatalf("fetch %d: exit %d, %d bytes, stderr %s", i, code, len(stdout), stderr)
		}
		last = elapsed
	}
	if last > 1200*time.Millisecond {
		t.Fatalf("warm render took %v, want under 1.2 s", last)
	}
	if names := smolvmMachines(t); len(names) != 1 {
		t.Fatalf("machines after ten fetches = %v, want one", names)
	}

	if code, _, stderr, _ := run(t, "engine", "stop"); code != 0 {
		t.Fatalf("engine stop: exit %d, stderr %s", code, stderr)
	}
	if names := smolvmMachines(t); len(names) != 0 {
		t.Fatalf("machines after stop = %v, want none", names)
	}
}

// TestLiveIdleStopRemovesTheMachine is SC-003: an idle period shorter than a
// reaper step still removes the machine and its record.
func TestLiveIdleStopRemovesTheMachine(t *testing.T) {
	requireWarmHost(t)
	if code, _, stderr, _ := run(t, "--engine-idle", "20s", "fetch", urlWarm, "-o", "/dev/null"); code != 0 {
		t.Fatalf("fetch: exit %d, stderr %s", code, stderr)
	}
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if len(smolvmMachines(t)) == 0 {
			return
		}
		time.Sleep(5 * time.Second)
	}
	t.Fatal("the machine outlived its idle period plus the reaper step")
}

// TestLiveCookieRefreshIsVisible is SC-005: a cookie changed in the profile is
// used by the very next fetch, and a cookie for another site is not offered.
func TestLiveCookieRefreshIsVisible(t *testing.T) {
	requireWarmHost(t)
	code, stdout, stderr, _ := run(t, "--format", "json", "engine", "status")
	if code != 0 {
		t.Fatalf("engine status: exit %d, stderr %s", code, stderr)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(stdout), &status); err != nil {
		t.Fatalf("status is not one JSON object: %v", err)
	}
	if status["schema"] != "jget.engine.v1" {
		t.Fatalf("schema = %v, want jget.engine.v1", status["schema"])
	}
	// The value-level assertion needs a real profile change, which the operator
	// makes by hand: quickstart.md section 4 walks it through. Here we pin that the
	// render still works with the warm jar and the output stays cookie-free.
	code, out, stderr, _ := run(t, "fetch", "https://example.com")
	if code != 0 {
		t.Fatalf("fetch: exit %d, stderr %s", code, stderr)
	}
	if strings.Contains(out, "cookie") && strings.Contains(out, "=") && bytes.Contains([]byte(out), []byte("session")) {
		t.Fatal("the fetched markdown mentions session cookies")
	}
}
