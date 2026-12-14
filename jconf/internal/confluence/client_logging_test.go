package confluence

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func TestBodyLoggingKeepsContentPrivate(t *testing.T) {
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
	const request = "private-page-edit-canary-815"
	const response = `{"body":"private-page-response-canary-815"}`
	const credential = "unregistered-auth-cookie-canary-815"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", credential)
		fmt.Fprint(w, response)
	}))
	defer srv.Close()
	for _, level := range []liblog.Level{liblog.DefaultLevel, liblog.LevelDebug, liblog.LevelTrace} {
		t.Run(fmt.Sprint(level), func(t *testing.T) {
			var logs bytes.Buffer
			c := testClient(t, srv.URL, Options{Log: liblog.New(&logs, "jconf", level)})
			c.token = credential
			body := map[string]string{"body": request}
			raw, err := c.Do(context.Background(), http.MethodPost, "/content", url.Values{"private": {credential}}, body)
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != response {
				t.Fatalf("response changed: %q", raw)
			}
			output := logs.String()
			for _, canary := range []string{request, "private-page-response-canary-815", credential, "Authorization", "Set-Cookie"} {
				if strings.Contains(output, canary) {
					t.Fatalf("private data in log: %s", output)
				}
			}
			if level == liblog.DefaultLevel && output != "" {
				t.Fatalf("default log: %s", output)
			}
			if level >= liblog.LevelDebug && strings.Count(output, "debug: POST /content") != 2 {
				t.Fatalf("missing debug events: %s", output)
			}
			if level == liblog.LevelTrace {
				payload, err := marshalBody(body)
				if err != nil {
					t.Fatal(err)
				}
				for _, want := range []string{
					fmt.Sprintf("trace: request POST /content: bytes=%d", len(payload)),
					fmt.Sprintf("trace: response POST /content: status=200 bytes=%d", len(response)),
				} {
					if !strings.Contains(output, want) {
						t.Fatalf("missing %q: %s", want, output)
					}
				}
			}
		})
	}
}

type loggingRoundTripFunc func(*http.Request) (*http.Response, error)

func (f loggingRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestFailureLoggingKeepsTransportErrorPrivate(t *testing.T) {
	const canary = "unregistered-private-http-error-canary-815"
	var logs bytes.Buffer
	c := testClient(t, "http://wiki.example.test", Options{Log: liblog.New(&logs, "jconf", liblog.LevelTrace)})
	c.http.Transport = loggingRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New(canary)
	})
	if _, err := c.Do(context.Background(), http.MethodGet, "/content", nil, nil); err == nil {
		t.Fatal("expected failure")
	}
	if output := logs.String(); strings.Contains(output, canary) || !strings.Contains(output, "debug: GET /content failed in") {
		t.Fatalf("unsafe or missing failure event: %s", output)
	}
}
