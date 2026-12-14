package driver

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

type urlFailureDriver struct{ SQLiteDriver }

func (*urlFailureDriver) Connect(raw string) error { return errors.New(raw) }

func TestURLLoggingConnectError(t *testing.T) {
	previous := registry["postgres"]
	registry["postgres"] = func() Driver { return &urlFailureDriver{} }
	t.Cleanup(func() { registry["postgres"] = previous })
	var logs bytes.Buffer
	_, err := Open("postgres://unregistered-user:unregistered-password@db.invalid/private-path?password=unregistered-query#unregistered-fragment", Options{Log: liblog.New(&logs, "jmdb", liblog.LevelTrace)})
	if err == nil {
		t.Fatal("expected failure")
	}
	got := logs.String()
	for _, secret := range []string{"unregistered-user", "unregistered-password", "unregistered-query", "unregistered-fragment", "private-path"} {
		if strings.Contains(got, secret) {
			t.Fatalf("private URL data in logs: %s", got)
		}
	}
	for _, event := range []string{"info: connect postgres postgres://db.invalid", "debug: connect postgres failed in", "*errors.errorString"} {
		if !strings.Contains(got, event) {
			t.Fatalf("missing %q: %s", event, got)
		}
	}
}
