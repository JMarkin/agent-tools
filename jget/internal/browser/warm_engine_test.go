package browser

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/warm"
)

// engineStub serves /health and /json/version for the warm path's probes.
func engineStub(t *testing.T) int {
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

// fakeRun records argv and can fail on demand.
type fakeRun struct {
	mu    sync.Mutex
	calls [][]string
	fail  error
}

func (f *fakeRun) run(_ context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args)
	if f.fail != nil {
		return []byte("boom"), f.fail
	}
	return nil, nil
}

func (f *fakeRun) verbs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		out = append(out, strings.Join(c[:2], " "))
	}
	return out
}

func (f *fakeRun) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// warmFixture is one Warm with a temp state dir, a live health stub and a fake smolvm.
func warmFixture(t *testing.T, port int) (Warm, *fakeRun, string) {
	t.Helper()
	dir := t.TempDir()
	run := &fakeRun{}
	w := Warm{
		Identity:   warm.Identity{Name: warm.MachineName, Image: "sha256:aaaa", Ref: "ghcr.io/x/y@sha256:aaaa"},
		Dir:        dir,
		Idle:       time.Hour,
		BootBudget: 4 * time.Second,
		Now:        func() time.Time { return time.Unix(10000, 0) },
		PortAlloc:  func() (int, error) { return port, nil },
		Get: func(_ context.Context, url string) (int, []byte, error) {
			resp, err := http.Get(url) //nolint:gosec // a loopback httptest URL
			if err != nil {
				return 0, nil, err
			}
			defer func() { _ = resp.Body.Close() }()
			b := make([]byte, 512)
			n, _ := resp.Body.Read(b)
			return resp.StatusCode, b[:n], nil
		},
		Run: run.run,
	}
	return w, run, dir
}

func TestWarmAttachesWithoutExec(t *testing.T) {
	port := engineStub(t)
	w, run, dir := warmFixture(t, port)
	rec := warm.New(w.Identity, port, w.Now())
	if err := warm.Save(filepath.Join(dir, "machine.json"), rec); err != nil {
		t.Fatalf("save: %v", err)
	}
	url, release, err := w.Start(context.Background())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if url != rec.CDPURL() {
		t.Fatalf("cdpURL = %q, want %q", url, rec.CDPURL())
	}
	if run.count() != 0 {
		t.Fatalf("attach exec'd smolvm: %v", run.verbs())
	}
	release()
	after, err := warm.Load(filepath.Join(dir, "machine.json"))
	if err != nil {
		t.Fatalf("load after release: %v", err)
	}
	if !after.Used.Equal(rec.Used) {
		t.Fatalf("release moved Used to %s, want %s", after.Used, rec.Used)
	}
}

func TestWarmBootsInOrderWhenNoRecord(t *testing.T) {
	port := engineStub(t)
	w, run, dir := warmFixture(t, port)
	if _, _, err := w.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// A leftover of the same name is removed first, then the machine is created.
	want := []string{"machine create", "machine start"}
	got := run.verbs()
	if len(got) < len(want) || got[len(got)-2] != want[0] || got[len(got)-1] != want[1] {
		t.Fatalf("argv order = %v, want it to end %v", got, want)
	}
	rec, err := warm.Load(filepath.Join(dir, "machine.json"))
	if err != nil {
		t.Fatalf("record was not saved: %v", err)
	}
	if rec.Port != port || rec.Image != w.Identity.Image {
		t.Fatalf("record = %+v, want port %d image %s", rec, port, w.Identity.Image)
	}
}

func TestWarmReplacesAStaleImage(t *testing.T) {
	port := engineStub(t)
	w, run, dir := warmFixture(t, port)
	stale := warm.New(warm.Identity{Name: warm.MachineName, Image: "sha256:bbbb"}, port, w.Now())
	if err := warm.Save(filepath.Join(dir, "machine.json"), stale); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, _, err := w.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	verbs := run.verbs()
	if len(verbs) == 0 || verbs[0] != "machine stop" {
		t.Fatalf("argv = %v, want the stale machine stopped first", verbs)
	}
	rec, err := warm.Load(filepath.Join(dir, "machine.json"))
	if err != nil || rec.Image != w.Identity.Image {
		t.Fatalf("record = %+v (err %v), want the new image", rec, err)
	}
}

// TestStartBudgetOutlivesTheReadinessBudget pins the cold-pull split: starting a machine
// pulls the image and must not be killed by the 15 s readiness budget (a real host got
// "signal: killed" here).
func TestStartBudgetOutlivesTheReadinessBudget(t *testing.T) {
	dir := t.TempDir()
	var deadlined time.Duration
	run := func(ctx context.Context, _ ...string) ([]byte, error) {
		if deadline, ok := ctx.Deadline(); ok {
			deadlined = time.Until(deadline)
		}
		return nil, nil
	}
	w := Warm{
		Identity:    warm.Identity{Name: warm.MachineName, Image: "sha256:aaaa", Ref: "ghcr.io/x/y@sha256:aaaa"},
		Dir:         dir,
		BootBudget:  50 * time.Millisecond,
		StartBudget: 2 * time.Second,
		PortAlloc:   func() (int, error) { return 41999, nil },
		Run:         run,
	}
	_, err := w.Ensure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "wait for the engine machine") {
		t.Fatalf("err = %v, want the readiness timeout", err)
	}
	if deadlined < time.Second {
		t.Fatalf("the start ran on a %v budget, want the start budget", deadlined)
	}
}

func TestWarmFallsBackWhenBootFails(t *testing.T) {
	w, run, dir := warmFixture(t, 1)
	run.fail = errors.New("smolvm exploded")
	_, _, err := w.Start(context.Background())
	if err == nil {
		t.Fatal("Start returned no error although every path failed")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "machine.json")); statErr == nil {
		t.Fatal("a failed boot wrote a record")
	}
}

func TestWarmEnsureIsIdempotent(t *testing.T) {
	port := engineStub(t)
	w, run, _ := warmFixture(t, port)
	if _, err := w.Ensure(context.Background()); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	first := run.count()
	if _, err := w.Ensure(context.Background()); err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	if run.count() != first {
		t.Fatalf("second Ensure exec'd smolvm again: %v", run.verbs())
	}
}

func TestWarmStatusNeverExecs(t *testing.T) {
	port := engineStub(t)
	w, run, dir := warmFixture(t, port)
	if err := warm.Save(filepath.Join(dir, "machine.json"), warm.New(w.Identity, port, w.Now())); err != nil {
		t.Fatalf("save: %v", err)
	}
	rec, err, healthy := w.Status(context.Background())
	if err != nil || !healthy || rec.Port != port {
		t.Fatalf("Status = %+v (err %v, healthy %v)", rec, err, healthy)
	}
	if run.count() != 0 {
		t.Fatalf("status exec'd smolvm: %v", run.verbs())
	}
}

func TestWarmStopRemovesTheRecord(t *testing.T) {
	port := engineStub(t)
	w, run, dir := warmFixture(t, port)
	path := filepath.Join(dir, "machine.json")
	if err := warm.Save(path, warm.New(w.Identity, port, w.Now())); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := w.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("Stop left the record behind")
	}
	verbs := strings.Join(run.verbs(), ",")
	if !strings.Contains(verbs, "machine stop") || !strings.Contains(verbs, "machine delete") {
		t.Fatalf("argv = %v, want stop then delete", run.verbs())
	}
}

func TestWarmReapStopsAnIdleMachine(t *testing.T) {
	port := engineStub(t)
	w, run, dir := warmFixture(t, port)
	w.Idle = 20 * time.Millisecond
	old := warm.New(w.Identity, port, time.Unix(1000, 0))
	path := filepath.Join(dir, "machine.json")
	if err := warm.Save(path, old); err != nil {
		t.Fatalf("save: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := w.Reap(ctx); err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("Reap left the record behind")
	}
	if run.count() == 0 {
		t.Fatal("Reap did not stop the machine")
	}
}

func TestWarmReapExitsWhenTheStopIsOff(t *testing.T) {
	port := engineStub(t)
	w, run, dir := warmFixture(t, port)
	w.Idle = 0
	if err := warm.Save(filepath.Join(dir, "machine.json"), warm.New(w.Identity, port, time.Unix(1000, 0))); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := w.Reap(context.Background()); err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if run.count() != 0 {
		t.Fatalf("Reap stopped a machine with the idle stop off: %v", run.verbs())
	}
}

func TestWarmReapDeletesAForeignRecord(t *testing.T) {
	port := engineStub(t)
	w, run, dir := warmFixture(t, port)
	foreign := warm.New(w.Identity, port, time.Unix(1000, 0))
	foreign.Version = warm.RecordVersion + 1
	path := filepath.Join(dir, "machine.json")
	if err := warm.Save(path, foreign); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := w.Reap(context.Background()); err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("Reap trusted a record from another version")
	}
	if run.count() == 0 {
		t.Fatal("Reap did not remove the machine the record described")
	}
}

func TestWarmReapDefersWhileARenderHoldsTheLock(t *testing.T) {
	port := engineStub(t)
	w, run, dir := warmFixture(t, port)
	w.Idle = time.Millisecond
	if err := warm.Save(filepath.Join(dir, "machine.json"), warm.New(w.Identity, port, time.Unix(1000, 0))); err != nil {
		t.Fatalf("save: %v", err)
	}
	held, err := warm.Open(filepath.Join(dir, "render.lock"))
	if err != nil {
		t.Fatalf("open lock: %v", err)
	}
	defer func() { _ = held.Close() }()
	if err := held.Shared(context.Background()); err != nil {
		t.Fatalf("shared lock: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := w.Reap(ctx); err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if run.count() != 0 {
		t.Fatalf("Reap stopped the machine during a render: %v", run.verbs())
	}
}
