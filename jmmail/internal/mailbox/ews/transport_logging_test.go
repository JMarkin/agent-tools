package ews

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func TestSOAPLoggingKeepsContentPrivate(t *testing.T) {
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
	const request = "<Body>private-mail-request-canary-916</Body>"
	const response = "<Body>private-mail-response-canary-916</Body>"
	for _, level := range []liblog.Level{liblog.DefaultLevel, liblog.LevelDebug, liblog.LevelTrace} {
		t.Run(fmt.Sprint(level), func(t *testing.T) {
			var logs bytes.Buffer
			tr := &transport{
				log: liblog.New(&logs, "jmmail", level),
				client: clientFunc(func(body []byte) ([]byte, error) {
					if string(body) != request {
						return nil, errors.New("request changed")
					}
					return []byte(response), nil
				}),
			}
			raw, err := tr.call(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != response {
				t.Fatalf("response changed: %q", raw)
			}
			output := logs.String()
			for _, canary := range []string{"private-mail-request-canary-916", "private-mail-response-canary-916"} {
				if strings.Contains(output, canary) {
					t.Fatalf("private data in log: %s", output)
				}
			}
			if level == liblog.DefaultLevel && output != "" {
				t.Fatalf("default log: %s", output)
			}
			if level >= liblog.LevelDebug && strings.Count(output, "debug: ews soap:") != 2 {
				t.Fatalf("missing debug events: %s", output)
			}
			if level == liblog.LevelTrace {
				for _, want := range []string{
					fmt.Sprintf("trace: ews request: bytes=%d", len(request)),
					fmt.Sprintf("trace: ews response: bytes=%d", len(response)),
				} {
					if !strings.Contains(output, want) {
						t.Fatalf("missing %q: %s", want, output)
					}
				}
			}
		})
	}
}

func TestSOAPFailureLoggingKeepsFaultPrivate(t *testing.T) {
	const canary = "unregistered-private-soap-fault-canary-916"
	var logs bytes.Buffer
	tr := &transport{
		log:    liblog.New(&logs, "jmmail", liblog.LevelTrace),
		client: clientFunc(func([]byte) ([]byte, error) { return nil, errors.New(canary) }),
	}
	if _, err := tr.call(context.Background(), "<Body/>"); err == nil {
		t.Fatal("expected failure")
	}
	if output := logs.String(); strings.Contains(output, canary) || !strings.Contains(output, "debug: ews soap: failed after") {
		t.Fatalf("unsafe or missing failure event: %s", output)
	}
}
