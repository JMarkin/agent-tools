package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// HealthURL is the probe that answers 503 until the engine has warmed up (research D6).
func HealthURL(hostPort int) string {
	return fmt.Sprintf("http://127.0.0.1:%d/health", hostPort)
}

// VersionURL is the probe that reports the DevTools browser endpoint.
func VersionURL(hostPort int) string {
	return fmt.Sprintf("http://127.0.0.1:%d/json/version", hostPort)
}

// Get is the injected HTTP probe: returns status code and body.
type Get func(ctx context.Context, url string) (int, []byte, error)

// HTTPGet is the real probe: one loopback GET, bounded by the context.
func HTTPGet(ctx context.Context, url string) (status int, body []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return 0, nil, err
	}
	resp, err := (&http.Client{Timeout: probeTimeout}).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

// WaitReady polls /health until it answers 200 inside the ctx deadline, then reads the
// CDP endpoint from /json/version.
func WaitReady(ctx context.Context, hostPort int, interval time.Duration, get Get) (string, error) {
	if interval <= 0 {
		interval = DefaultProbeInterval
	}
	if get == nil {
		get = HTTPGet
	}
	start := time.Now()
	health := HealthURL(hostPort)
	for {
		if code, _, err := get(ctx, health); err == nil && code == http.StatusOK {
			break
		}
		select {
		case <-ctx.Done():
			return "", notReady(start, ctx, hostPort)
		case <-time.After(interval):
		}
	}
	return cdpEndpoint(ctx, hostPort, get)
}

// notReady reports the measured budget, never a constant (contract cli-surface).
func notReady(start time.Time, ctx context.Context, hostPort int) error {
	budget := time.Since(start)
	if deadline, ok := ctx.Deadline(); ok {
		budget = deadline.Sub(start)
	}
	return errs.New(errs.Failure, "engine did not become ready within %s on 127.0.0.1:%d",
		budget.Round(time.Millisecond), hostPort)
}

// Probe answers whether the engine on this port is warm enough to attach to. It is
// one request, unlike WaitReady: a recorded machine is either alive or replaced.
func Probe(ctx context.Context, hostPort int, get Get) bool {
	if get == nil {
		get = HTTPGet
	}
	code, _, err := get(ctx, HealthURL(hostPort))
	return err == nil && code == http.StatusOK
}

// cdpEndpoint reads webSocketDebuggerUrl, falling back to the documented literal when
// the probe omits it.
func cdpEndpoint(ctx context.Context, hostPort int, get Get) (string, error) {
	if get == nil {
		get = HTTPGet
	}
	url := VersionURL(hostPort)
	code, body, err := get(ctx, url)
	if err != nil {
		return "", fmt.Errorf("probing %s: %w", url, err)
	}
	if code != http.StatusOK {
		return "", fmt.Errorf("probing %s: status %d", url, code)
	}
	var version struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &version); err != nil {
		return "", fmt.Errorf("probing %s: %w", url, err)
	}
	if version.WebSocketDebuggerURL != "" {
		return version.WebSocketDebuggerURL, nil
	}
	return fallbackCDPURL(hostPort), nil
}

// fallbackCDPURL is the endpoint the engine serves when /json/version is terse.
func fallbackCDPURL(hostPort int) string {
	return fmt.Sprintf("ws://127.0.0.1:%d/devtools/browser", hostPort)
}
