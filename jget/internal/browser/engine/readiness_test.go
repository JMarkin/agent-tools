package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// response is one scripted answer of the fake probe.
type response struct {
	code int
	body string
	err  error
}

// probeGet replays one response script per URL, repeating the last entry.
type probeGet struct {
	mu     sync.Mutex
	script map[string][]response
	calls  map[string]int
}

func newProbe(script map[string][]response) *probeGet {
	return &probeGet{script: script, calls: map[string]int{}}
}

func (p *probeGet) get(_ context.Context, url string) (code int, body []byte, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	script, ok := p.script[url]
	if !ok {
		return 0, nil, fmt.Errorf("unexpected probe url %s", url)
	}
	i := min(p.calls[url], len(script)-1)
	p.calls[url]++
	return script[i].code, []byte(script[i].body), script[i].err
}

func (p *probeGet) count(url string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[url]
}

const cdpBody = `{"Browser":"Kitesurf","webSocketDebuggerUrl":"ws://127.0.0.1:4242/devtools/browser/abc"}`

func TestProbeURLs(t *testing.T) {
	t.Parallel()
	if got, want := HealthURL(4242), "http://127.0.0.1:4242/health"; got != want {
		t.Fatalf("HealthURL() = %q, want %q", got, want)
	}
	if got, want := VersionURL(4242), "http://127.0.0.1:4242/json/version"; got != want {
		t.Fatalf("VersionURL() = %q, want %q", got, want)
	}
}

func TestWaitReady(t *testing.T) {
	t.Parallel()
	health := HealthURL(4242)
	version := VersionURL(4242)
	cases := []struct {
		name   string
		health []response
		ver    []response
		want   string
		wantN  int
	}{
		{
			"warm engine answers 200 at once",
			[]response{{code: 200}}, []response{{code: 200, body: cdpBody}},
			"ws://127.0.0.1:4242/devtools/browser/abc", 1,
		},
		{
			"503 until the warm-up ends",
			[]response{{code: 503}, {code: 503}, {code: 200}}, []response{{code: 200, body: cdpBody}},
			"ws://127.0.0.1:4242/devtools/browser/abc", 3,
		},
		{
			"transport errors before the engine listens",
			[]response{{err: errors.New("connection refused")}, {code: 200}},
			[]response{{code: 200, body: cdpBody}},
			"ws://127.0.0.1:4242/devtools/browser/abc", 2,
		},
		{
			"omitted webSocketDebuggerUrl falls back to the literal",
			[]response{{code: 200}}, []response{{code: 200, body: `{"Browser":"Kitesurf"}`}},
			"ws://127.0.0.1:4242/devtools/browser", 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			probe := newProbe(map[string][]response{health: tc.health, version: tc.ver})
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			got, err := WaitReady(ctx, 4242, time.Millisecond, probe.get)
			if err != nil {
				t.Fatalf("WaitReady: %v", err)
			}
			if got != tc.want {
				t.Fatalf("CDP url = %q, want %q", got, tc.want)
			}
			if n := probe.count(health); n != tc.wantN {
				t.Fatalf("health probes = %d, want %d", n, tc.wantN)
			}
		})
	}
}

func TestWaitReadyTimeout(t *testing.T) {
	t.Parallel()
	probe := newProbe(map[string][]response{
		HealthURL(4242): {response{code: 503}},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := WaitReady(ctx, 4242, 5*time.Millisecond, probe.get)
	checkFailure(t, err, "engine did not become ready within", "127.0.0.1:4242")
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("readiness gave up after %v, want the caller budget", elapsed)
	}
	if n := probe.count(HealthURL(4242)); n < 2 {
		t.Fatalf("health probes = %d, want repeated probes", n)
	}
}

func TestWaitReadyVersionFailure(t *testing.T) {
	t.Parallel()
	health := HealthURL(4242)
	cases := []struct {
		name string
		resp response
		want string
	}{
		{"bad status", response{code: 500}, "status 500"},
		{"bad json", response{code: 200, body: "not json"}, "invalid character"},
		{"transport error", response{err: errors.New("connection reset")}, "connection reset"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			probe := newProbe(map[string][]response{
				health:           {response{code: 200}},
				VersionURL(4242): {tc.resp},
			})
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := WaitReady(ctx, 4242, time.Millisecond, probe.get)
			checkFailure(t, err, tc.want)
		})
	}
}

func TestWaitReadyDefaultInterval(t *testing.T) {
	t.Parallel()
	probe := newProbe(map[string][]response{
		HealthURL(4242):  {response{code: 200}},
		VersionURL(4242): {response{code: 200, body: cdpBody}},
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := WaitReady(ctx, 4242, 0, probe.get); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
}

func TestWaitReadyHonorsCanceledContext(t *testing.T) {
	t.Parallel()
	probe := newProbe(map[string][]response{
		HealthURL(4242): {response{code: 503}},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := WaitReady(ctx, 4242, time.Millisecond, probe.get)
	if err == nil {
		t.Fatal("a canceled context must end the wait")
	}
	if !strings.Contains(err.Error(), "127.0.0.1:4242") {
		t.Fatalf("error must name the port, got %q", err.Error())
	}
}

func TestProbeTable(t *testing.T) {
	cases := []struct {
		name string
		resp response
		want bool
	}{
		{"warm", response{code: 200, body: "ok"}, true},
		{"still warming", response{code: 503}, false},
		{"transport error", response{err: errors.New("dial refused")}, false},
	}
	for _, tc := range cases {
		get := newProbe(map[string][]response{HealthURL(41234): {tc.resp}})
		if got := Probe(context.Background(), 41234, get.get); got != tc.want {
			t.Fatalf("%s: Probe = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A nil probe once panicked WaitReady and made every attach fail: the default has to
// reach the real endpoint.
func TestNilProbeFallsBackToHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte("ok"))
		case "/json/version":
			_, _ = w.Write([]byte(cdpBody))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port

	if !Probe(context.Background(), port, nil) {
		t.Fatal("Probe with a nil probe did not reach the engine")
	}
	got, err := WaitReady(context.Background(), port, DefaultProbeInterval, nil)
	if err != nil {
		t.Fatalf("WaitReady with a nil probe: %v", err)
	}
	var version struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal([]byte(cdpBody), &version); err != nil {
		t.Fatalf("decode the fixture: %v", err)
	}
	if got != version.WebSocketDebuggerURL {
		t.Fatalf("cdp = %q, want %q", got, version.WebSocketDebuggerURL)
	}
}
