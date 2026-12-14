package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func TestResponseLoggingKeepsContentPrivate(t *testing.T) {
	stdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	t.Cleanup(func() {
		os.Stdout = stdout
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
		output, err := io.ReadAll(reader)
		if err != nil {
			t.Error(err)
		}
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
		if len(output) != 0 {
			t.Errorf("logging changed stdout: %q", output)
		}
	})
	const body = "private-page-canary-714"
	const credential = "unregistered-auth-cookie-canary-714"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", credential)
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	for _, level := range []liblog.Level{liblog.DefaultLevel, liblog.LevelDebug, liblog.LevelTrace} {
		t.Run(fmt.Sprint(level), func(t *testing.T) {
			var logs bytes.Buffer
			c := newTestClient(t, func(o *Options) { o.Log = liblog.New(&logs, "jget", level) })
			resp, err := c.Get(context.Background(), srv.URL+"/page?private="+credential,
				http.Header{"Authorization": {"Bearer " + credential}, "Cookie": {credential}})
			if err != nil {
				t.Fatal(err)
			}
			if string(resp.Body) != body {
				t.Fatalf("response changed: %q", resp.Body)
			}
			output := logs.String()
			for _, canary := range []string{body, credential, "Authorization", "Set-Cookie"} {
				if strings.Contains(output, canary) {
					t.Fatalf("private data in log: %s", output)
				}
			}
			if level == liblog.DefaultLevel && output != "" {
				t.Fatalf("default log: %s", output)
			}
			if level >= liblog.LevelDebug && !strings.Contains(output, "debug: GET ") {
				t.Fatalf("missing debug event: %s", output)
			}
			if level == liblog.LevelTrace {
				want := fmt.Sprintf("status=200 bytes=%d", len(body))
				if !strings.Contains(output, "trace: response ") || !strings.Contains(output, want) {
					t.Fatalf("missing trace metadata: %s", output)
				}
			}
		})
	}
}

type loggingTransportFunc func(context.Context, *Request) (*Response, error)

func (f loggingTransportFunc) Do(ctx context.Context, req *Request) (*Response, error) {
	return f(ctx, req)
}

func TestFailureLoggingKeepsTransportErrorPrivate(t *testing.T) {
	const canary = "unregistered-private-http-error-canary-714"
	var logs bytes.Buffer
	c := newTestClient(t, func(o *Options) { o.Log = liblog.New(&logs, "jget", liblog.LevelTrace) })
	c.transport = loggingTransportFunc(func(context.Context, *Request) (*Response, error) {
		return nil, errors.New(canary)
	})
	if _, err := c.Get(context.Background(), "http://127.0.0.1/page", nil); err == nil {
		t.Fatal("expected failure")
	}
	if output := logs.String(); strings.Contains(output, canary) || !strings.Contains(output, "debug: GET http://127.0.0.1 failed in") {
		t.Fatalf("unsafe or missing failure event: %s", output)
	}
}
