package ews

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func TestLegacyDebugKeepsWireDataOutOfStdout(t *testing.T) {
	t.Setenv("JMMMAIL_DEBUG", "1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte("<reply>private-response-canary</reply>"))
	}))
	defer server.Close()
	capture, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer capture.Close()
	original := os.Stdout
	os.Stdout = capture
	t.Cleanup(func() { os.Stdout = original })
	var logs bytes.Buffer
	transport := newTransport(server.URL, "private-user-canary", "private-password-canary", "basic", false,
		liblog.New(&logs, "jmmail", liblog.DefaultLevel))
	response, callErr := transport.call(context.Background(), "<request>private-request-canary</request>")
	os.Stdout = original
	if callErr != nil || !bytes.Contains(response, []byte("private-response-canary")) {
		t.Fatalf("read failed: %T", callErr)
	}
	if stat, err := capture.Stat(); err != nil || stat.Size() != 0 {
		t.Fatal("legacy debug wrote wire data to stdout")
	}
	if !strings.Contains(logs.String(), "trace: ews request: bytes=") || !strings.Contains(logs.String(), "trace: ews response: bytes=") {
		t.Fatal("legacy debug lost safe transport events")
	}
	if strings.Contains(logs.String(), "canary") {
		t.Fatal("legacy debug exposed private wire data")
	}
}
