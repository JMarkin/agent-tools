package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/warm"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// doctorOrder is the check order the contract pins.
var doctorOrder = []string{"version", "archive", "state", "browser", "engine", "cdp", "cookies", "proxy", "guard", "config"}

func TestDoctorReportsReadyOnPreparedHome(t *testing.T) {
	home := inTempHome(t)
	code, out, errOut := runAgain(t, "doctor")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	want := filepath.Join(home, "data", "jget", "archive")
	if !strings.Contains(out, "| archive | ok | "+want) {
		t.Fatalf("archive check missing from:\n%s", out)
	}
	for _, name := range doctorOrder {
		if !strings.Contains(out, "| "+name+" |") {
			t.Fatalf("check %q missing from:\n%s", name, out)
		}
	}
	if !strings.Contains(out, "```toml") {
		t.Fatalf("the effective configuration is missing:\n%s", out)
	}
}

func TestDoctorFailsOnUnwritableArchive(t *testing.T) {
	dir := inTempHome(t)
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runAgain(t, "doctor", "--archive-dir", filepath.Join(blocker, "archive"))
	if code != int(errs.Unreadable) {
		t.Fatalf("exit = %d, want 10", code)
	}
	if !strings.Contains(out, "| archive | fail |") {
		t.Fatalf("archive should fail:\n%s", out)
	}
	if !strings.Contains(errOut, "cannot fetch") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestDoctorJSONKeepsOrderAndRedactsProxy(t *testing.T) {
	inTempHome(t)
	code, out, errOut := runAgain(t, "doctor", "--format=json", "--proxy", "http://user:s3cr3t@proxy.example:3128")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	var report doctorReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if !report.Ready || len(report.Checks) != len(doctorOrder) {
		t.Fatalf("report = %+v", report)
	}
	for i, name := range doctorOrder {
		if report.Checks[i].Name != name {
			t.Fatalf("check %d = %q, want %q", i, report.Checks[i].Name, name)
		}
	}
	if strings.Contains(out, "s3cr3t") {
		t.Fatalf("the proxy password leaked: %s", out)
	}
	if !strings.Contains(report.Config, "user:***@proxy.example") {
		t.Fatalf("proxy not redacted in the configuration: %s", report.Config)
	}
}

func TestValidateReportsOneLinePerCheck(t *testing.T) {
	inTempHome(t)
	srv, _ := fixture(t, pageHTML, "text/html")
	restore := validateURLs
	validateURLs = []string{srv.URL}
	t.Cleanup(func() { validateURLs = restore })

	code, out, errOut := runAgain(t, "validate")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if strings.Count(out, "\n") != 1 || !strings.HasPrefix(out, "ok    ") {
		t.Fatalf("report = %q", out)
	}
	if !strings.Contains(out, srv.URL) {
		t.Fatalf("report lost the URL: %q", out)
	}
}

func TestValidateFailsWhenACheckFails(t *testing.T) {
	inTempHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	restore := validateURLs
	validateURLs = []string{srv.URL}
	t.Cleanup(func() { validateURLs = restore })

	code, out, errOut := runAgain(t, "validate", "--format=json")
	if code != int(errs.Failure) {
		t.Fatalf("exit = %d, want 1", code)
	}
	var results []smokeResult
	if err := json.Unmarshal([]byte(out), &results); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if len(results) != 1 || results[0].OK || results[0].Detail == "" {
		t.Fatalf("results = %+v", results)
	}
	if !strings.Contains(errOut, "1 of 1 smoke checks failed") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestBenchReportsMedian(t *testing.T) {
	inTempHome(t)
	srv, _ := fixture(t, pageHTML, "text/html")
	code, out, errOut := runAgain(t, "bench", srv.URL, "--iterations=3", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	var results []benchResult
	if err := json.Unmarshal([]byte(out), &results); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if len(results) != 1 || results[0].Iterations != 3 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].MedianMS < results[0].MinMS || results[0].MedianMS > results[0].MaxMS {
		t.Fatalf("median outside the sample range: %+v", results[0])
	}
	if results[0].MedianMS <= 0 {
		t.Fatalf("median = %v, want a positive wall time", results[0].MedianMS)
	}
}

func TestBenchAcceptsSeveralURLs(t *testing.T) {
	inTempHome(t)
	srv, _ := fixture(t, pageHTML, "text/html")
	code, out, errOut := runAgain(t, "bench", srv.URL+","+srv.URL, "--iterations=2")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if rows := strings.Count(out, "\n") - 2; rows != 2 {
		t.Fatalf("table has %d rows, want 2:\n%s", rows, out)
	}
}

func TestBenchRejectsZeroIterations(t *testing.T) {
	inTempHome(t)
	code, _, errOut := runAgain(t, "bench", "https://example.com/", "--iterations=0")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "--iterations") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// engineRow runs doctor with an injected warm machine and returns its row.
func engineRow(t *testing.T, w browser.Warm) check {
	t.Helper()
	inTempHome(t)
	a := newApp(&bytes.Buffer{}, &bytes.Buffer{}, strings.NewReader(""))
	a.cfg.StateDir = w.Dir
	a.warmFactory = func() (browser.Warm, error) { return w, nil }
	report, err := a.diagnose(context.Background())
	if err != nil {
		t.Fatalf("diagnose: %v", err)
	}
	for _, c := range report.Checks {
		if c.Name == "engine" {
			return c
		}
	}
	t.Fatal("doctor has no engine row")
	return check{}
}

func TestDoctorEngineRowStates(t *testing.T) {
	port := healthStub(t)
	dir := t.TempDir()
	identity := warm.Identity{Name: warm.MachineName, Image: "sha256:aaaa"}
	base := browser.Warm{Dir: dir, Get: loopbackGet, Identity: identity, Idle: time.Hour}

	stopped := engineRow(t, base)
	if stopped.Status != statusOK || !strings.Contains(stopped.Detail, "stopped") {
		t.Fatalf("stopped row = %+v", stopped)
	}

	if err := warm.Save(filepath.Join(dir, "machine.json"), warm.New(identity, port, time.Now())); err != nil {
		t.Fatalf("save: %v", err)
	}
	running := engineRow(t, base)
	if running.Status != statusOK || !strings.Contains(running.Detail, "running") {
		t.Fatalf("running row = %+v", running)
	}

	stale := base
	stale.Identity = warm.Identity{Name: warm.MachineName, Image: "sha256:bbbb"}
	row := engineRow(t, stale)
	if row.Status != statusWarn || !strings.Contains(row.Detail, "stale image") {
		t.Fatalf("stale row = %+v", row)
	}

	unresponsive := base
	unresponsive.Get = func(context.Context, string) (int, []byte, error) { return 503, nil, nil }
	row = engineRow(t, unresponsive)
	if row.Status != statusWarn || !strings.Contains(row.Detail, "unresponsive") {
		t.Fatalf("unresponsive row = %+v", row)
	}
}

func TestDoctorEngineRowWhenTheHostCannotRunOne(t *testing.T) {
	inTempHome(t)
	a := newApp(&bytes.Buffer{}, &bytes.Buffer{}, strings.NewReader(""))
	a.warmFactory = func() (browser.Warm, error) { return browser.Warm{}, errors.New("cannot run smolvm") }
	report, err := a.diagnose(context.Background())
	if err != nil {
		t.Fatalf("diagnose: %v", err)
	}
	for _, c := range report.Checks {
		if c.Name == "engine" {
			if c.Status != statusWarn || !strings.Contains(c.Detail, "warm engine unavailable") {
				t.Fatalf("engine row = %+v", c)
			}
			return
		}
	}
	t.Fatal("doctor has no engine row")
}
