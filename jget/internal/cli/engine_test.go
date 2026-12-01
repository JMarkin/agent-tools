package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/warm"
)

// engineFixture builds an app whose warm machine is injected: no smolvm runs.
func engineFixture(t *testing.T) (*app, *fakeSmolvm, string) {
	t.Helper()
	inTempHome(t)
	port := healthStub(t)
	run := &fakeSmolvm{}
	dir := t.TempDir()
	a := newApp(&bytes.Buffer{}, &bytes.Buffer{}, strings.NewReader(""))
	a.cfg.StateDir = dir
	a.warmFactory = func() (browser.Warm, error) {
		return browser.Warm{
			Identity:   warm.Identity{Name: warm.MachineName, Image: "sha256:aaaa", Ref: "ghcr.io/x/y@sha256:aaaa"},
			Dir:        dir,
			Idle:       time.Hour,
			BootBudget: 2 * time.Second,
			PortAlloc:  func() (int, error) { return port, nil },
			Get:        loopbackGet,
			Run:        run.run,
		}, nil
	}
	return a, run, dir
}

// healthStub serves the engine's two probes and returns its port.
func healthStub(t *testing.T) int {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json/version" {
			_, _ = w.Write([]byte(`{"webSocketDebuggerUrl":"ws://127.0.0.1:1/devtools/browser"}`))
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	port, err := strconv.Atoi(strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
	if err != nil {
		t.Fatalf("server url %q: %v", srv.URL, err)
	}
	return port
}

// loopbackGet is the probe the injected machine uses.
func loopbackGet(_ context.Context, url string) (code int, body []byte, err error) {
	resp, err := http.Get(url) //nolint:gosec // a loopback httptest URL
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b := make([]byte, 512)
	n, _ := resp.Body.Read(b)
	return resp.StatusCode, b[:n], nil
}

// fakeSmolvm records the lifecycle argv.
type fakeSmolvm struct {
	mu    sync.Mutex
	calls [][]string
	fail  error
}

func (f *fakeSmolvm) run(_ context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args)
	if f.fail != nil {
		return []byte("boom"), f.fail
	}
	return nil, nil
}

func (f *fakeSmolvm) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeSmolvm) verbs() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		out = append(out, strings.Join(c[:2], " "))
	}
	return strings.Join(out, ",")
}

func TestEngineStatusReportsStoppedAndExitsZero(t *testing.T) {
	a, run, _ := engineFixture(t)
	if err := a.engineStatus(context.Background()); err != nil {
		t.Fatalf("engineStatus: %v", err)
	}
	if got := a.out.(*bytes.Buffer).String(); !strings.Contains(got, "jget-engine stopped") {
		t.Fatalf("stdout = %q, want the stopped line", got)
	}
	if run.count() != 0 {
		t.Fatalf("status exec'd smolvm: %s", run.verbs())
	}
}

// warmApp starts the machine once and returns the app, the fake smolvm and its dir.
func warmApp(t *testing.T) (*app, *fakeSmolvm, string) {
	t.Helper()
	a, run, dir := engineFixture(t)
	if err := a.engineStart(context.Background()); err != nil {
		t.Fatalf("engineStart: %v", err)
	}
	if !strings.Contains(a.out.(*bytes.Buffer).String(), "is warm on 127.0.0.1:") {
		t.Fatalf("stdout = %q, want the warm line", a.out.(*bytes.Buffer).String())
	}
	rec, err := warm.Load(dir + "/machine.json")
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if rec.Image != "sha256:aaaa" {
		t.Fatalf("record image = %q", rec.Image)
	}
	return a, run, dir
}

func TestEngineStartIsIdempotent(t *testing.T) {
	a, run, _ := warmApp(t)
	before := run.count()
	if err := a.engineStart(context.Background()); err != nil {
		t.Fatalf("second engineStart: %v", err)
	}
	if run.count() != before {
		t.Fatalf("second start exec'd smolvm: %s", run.verbs())
	}
}

func TestEngineStatusThenStop(t *testing.T) {
	a, run, dir := warmApp(t)
	ctx := context.Background()
	a.out.(*bytes.Buffer).Reset()
	if err := a.engineStatus(ctx); err != nil {
		t.Fatalf("engineStatus: %v", err)
	}
	if got := a.out.(*bytes.Buffer).String(); !strings.Contains(got, "running") {
		t.Fatalf("status = %q, want running", got)
	}

	a.out.(*bytes.Buffer).Reset()
	if err := a.engineStop(ctx); err != nil {
		t.Fatalf("engineStop: %v", err)
	}
	if !strings.Contains(a.out.(*bytes.Buffer).String(), "jget-engine removed") {
		t.Fatalf("stop = %q, want the removed line", a.out.(*bytes.Buffer).String())
	}
	if verbs := run.verbs(); !strings.Contains(verbs, "machine stop") || !strings.Contains(verbs, "machine delete") {
		t.Fatalf("stop exec'd %q, want stop then delete", verbs)
	}
	if _, err := warm.Load(dir + "/machine.json"); err == nil {
		t.Fatal("stop left the record behind")
	}
}

func TestEngineStopWithoutAMachineExitsZero(t *testing.T) {
	a, run, _ := engineFixture(t)
	if err := a.engineStop(context.Background()); err != nil {
		t.Fatalf("engineStop: %v", err)
	}
	if got := a.out.(*bytes.Buffer).String(); !strings.Contains(got, "no engine machine") {
		t.Fatalf("stdout = %q, want the no-machine line", got)
	}
	if run.count() != 0 {
		t.Fatalf("stop exec'd smolvm on an empty host: %s", run.verbs())
	}
}

func TestEngineStopIsBusyWhileARenderHoldsTheLock(t *testing.T) {
	a, _, dir := engineFixture(t)
	port := healthStub(t)
	path := dir + "/machine.json"
	if err := warm.Save(path, warm.New(warm.Identity{Name: warm.MachineName, Image: "sha256:aaaa"}, port, time.Now())); err != nil {
		t.Fatalf("save: %v", err)
	}
	held, err := warm.Open(dir + "/render.lock")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = held.Close() }()
	if err := held.Shared(context.Background()); err != nil {
		t.Fatalf("shared: %v", err)
	}
	a.cfg.Timeout.Duration = 100 * time.Millisecond
	err = a.engineStop(context.Background())
	if err == nil || !strings.Contains(err.Error(), "engine is busy with a render") {
		t.Fatalf("err = %v, want the busy message", err)
	}
}

func TestEngineStatusJSONShape(t *testing.T) {
	a, _, dir := engineFixture(t)
	port := healthStub(t)
	if err := warm.Save(dir+"/machine.json", warm.New(warm.Identity{Name: warm.MachineName, Image: "sha256:aaaa"}, port, time.Now())); err != nil {
		t.Fatalf("save: %v", err)
	}
	a.cfg.Format = "json"
	if err := a.engineStatus(context.Background()); err != nil {
		t.Fatalf("engineStatus: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(a.out.(*bytes.Buffer).Bytes(), &got); err != nil {
		t.Fatalf("stdout is not one JSON object: %v", err)
	}
	for _, key := range []string{"schema", "machine", "state", "port", "healthy", "image", "age_s", "idle_rem"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("status object lacks %q: %v", key, got)
		}
	}
	if got["state"] != "running" {
		t.Fatalf("state = %v, want running", got["state"])
	}
}

func TestEngineReapWithoutSmolvmSucceeds(t *testing.T) {
	inTempHome(t)
	a := newApp(&bytes.Buffer{}, &bytes.Buffer{}, strings.NewReader(""))
	a.warmFactory = func() (browser.Warm, error) { return browser.Warm{}, errors.New("cannot run smolvm") }
	if err := a.engineReap(context.Background()); err != nil {
		t.Fatalf("engineReap = %v, want nil so the child exits quietly", err)
	}
}

func TestNoCookieValueReachesTheEngineOutputOrArgv(t *testing.T) {
	a, run, dir := engineFixture(t)
	secret := "SESSION-COOKIE-VALUE"
	if err := a.engineStart(context.Background()); err != nil {
		t.Fatalf("engineStart: %v", err)
	}
	out := a.out.(*bytes.Buffer).String()
	rec, _ := warm.Load(dir + "/machine.json")
	if strings.Contains(out, secret) || strings.Contains(rec.Ref, secret) {
		t.Fatal("a cookie value reached the engine output or the record")
	}
	for _, call := range run.calls {
		if strings.Contains(strings.Join(call, " "), secret) {
			t.Fatal("a cookie value reached the smolvm argv")
		}
	}
}
