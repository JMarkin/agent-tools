package browser

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Renderer must keep the shape fetch.Browser declares.
var _ interface {
	Render(context.Context, string, []*http.Cookie) ([]byte, error)
} = (*Renderer)(nil)

func TestRenderUnreachableCDP(t *testing.T) {
	r := &Renderer{CDPURL: "http://127.0.0.1:1", Timeout: 5 * time.Second}
	start := time.Now()
	_, err := r.Render(context.Background(), "https://example.com", nil)
	if errs.CodeOf(err) != errs.Network {
		t.Fatalf("code = %v, err = %v", errs.CodeOf(err), err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("render took %v, want a fast failure", elapsed)
	}
}

func TestRenderHonoursTimeout(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-chrome")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := &Renderer{Path: script, Timeout: 300 * time.Millisecond}
	done := make(chan error, 1)
	go func() {
		_, err := r.Render(context.Background(), "https://example.com", nil)
		done <- err
	}()
	select {
	case err := <-done:
		if errs.CodeOf(err) != errs.Network {
			t.Fatalf("code = %v, err = %v", errs.CodeOf(err), err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("render did not stop at the timeout")
	}
}

func TestRenderWithoutBrowser(t *testing.T) {
	r := &Renderer{Path: "/nope/chrome", Timeout: time.Second}
	_, err := r.Render(context.Background(), "https://example.com", nil)
	if errs.CodeOf(err) != errs.Unreadable {
		t.Fatalf("code = %v, err = %v", errs.CodeOf(err), err)
	}
}

func TestCookieParamsMapEveryField(t *testing.T) {
	expiry := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	params := cookieParams([]*http.Cookie{
		{Name: "sid", Value: "v1", Domain: "example.com", Path: "/app", Secure: true, HttpOnly: true, Expires: expiry},
		{Name: "tmp", Value: "v2"},
	})
	if len(params) != 2 {
		t.Fatalf("params = %d, want 2", len(params))
	}
	got := params[0]
	if got.Name != "sid" || got.Value != "v1" || got.Domain != "example.com" || got.Path != "/app" ||
		!got.Secure || !got.HTTPOnly {
		t.Fatalf("params[0] = %+v", got)
	}
	if want := cdp.TimeSinceEpoch(float64(expiry.Unix())); got.Expires != want {
		t.Fatalf("expires = %v, want %v", got.Expires, want)
	}
	if params[1].Expires != 0 {
		t.Fatalf("a zero time emitted expiry %v", params[1].Expires)
	}
}

func TestRendererAvailable(t *testing.T) {
	cases := []struct {
		name string
		r    Renderer
		want bool
	}{
		{"cdp url", Renderer{CDPURL: "ws://127.0.0.1:9222/devtools/browser"}, true},
		{"browser path", Renderer{Path: "/usr/bin/chromium"}, true},
		{"artifact", Renderer{Artifact: "/tmp/kitesurf.smolmachine"}, true},
		{"nothing", Renderer{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.r.Available(); got != tc.want {
				t.Fatalf("Available() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestIdleWaiter(t *testing.T) {
	t.Parallel()
	w := &idleWaiter{last: time.Now().Add(-time.Second)}
	if !w.quiet(time.Millisecond) {
		t.Fatal("quiet with no request in flight")
	}
	w.event(&network.EventRequestWillBeSent{})
	if w.quiet(time.Millisecond) {
		t.Fatal("quiet while a request is in flight")
	}
	w.event(&network.EventLoadingFinished{})
	if w.quiet(time.Second) {
		t.Fatal("the quiet window was skipped")
	}
	w.event(&network.EventLoadingFailed{})
	if w.inflight != 0 {
		t.Fatalf("inflight = %d, want 0", w.inflight)
	}
}
