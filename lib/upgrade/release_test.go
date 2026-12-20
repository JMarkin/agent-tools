package upgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		tag, current string
		want         bool
	}{
		{"v0.10.0", "v0.9.9", true}, {"1.0.0", "v1.0.0-test", true}, {"v1.0.0", "1.0.0", false}, {"v2.0.0", "v10.0.0", false}, {"v2.0.0", "dev", false}, {"v2.0.0-rc", "v1.0.0", false}, {"../foo", "v1.0.0", false},
	} {
		if newer(c.tag, c.current) != c.want {
			t.Errorf("%+v", c)
		}
	}
	if asset("jget", "v1.2.3", "windows", "amd64") != "jget-v1.2.3-windows-amd64.zip" || asset("jconf", "v1.0.0", "darwin", "arm64") != "jconf-v1.0.0-darwin-arm64.tar.gz" {
		t.Fatal("wrong asset name")
	}
}

type transport func(string) string

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(f(req.URL.String())))}, nil
}
func mock(t *testing.T, f transport) {
	old := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: f}
	t.Cleanup(func() { http.DefaultClient = old })
}

func TestVerifiedDownload(t *testing.T) {
	const tag = "v1.0.2"
	name := asset("jmdb", tag, runtime.GOOS, runtime.GOARCH)
	body := "archive"
	mock(t, func(url string) string {
		switch url {
		case downloadURL + tag + "/checksums-sha256.txt":
			return fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte("archive")), name)
		case downloadURL + tag + "/" + name:
			return body
		default:
			t.Fatal(url)
			return ""
		}
	})
	file, err := download(context.Background(), "jmdb", tag)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(file)
	body = "bad"
	if _, err = download(context.Background(), "jmdb", tag); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatal(err)
	}
}

func TestDailyCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-tools", "latest")
	calls := 0
	mock(t, func(url string) string {
		calls++
		if url != latestURL {
			t.Fatal(url)
		}
		if calls > 1 {
			return "invalid"
		}
		return `[{"tag_name":"v3.0.0-test"},{"tag_name":"v3.0.0","prerelease":true},{"tag_name":"v2.0.0"}]`
	})
	refresh(path)
	refresh(path)
	if b, err := os.ReadFile(path); err != nil || string(b) != "v2.0.0" || calls != 1 {
		t.Fatalf("cache %q calls %d: %v", b, calls, err)
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	refresh(path)
	refresh(path)
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestCachedNotification(t *testing.T) {
	path := filepath.Join(t.TempDir(), "latest")
	if err := os.WriteFile(path, []byte("v2.0.0"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	root := &cobra.Command{Use: "jmmail", Version: "v1.0.0"}
	root.SetOut(&out)
	root.SetErr(&diagnostics)
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	notifyCached(root, path)
	if out.Len() != 0 || !strings.Contains(diagnostics.String(), "jmmail upgrade") {
		t.Fatal(out.String(), diagnostics.String())
	}
	diagnostics.Reset()
	root.Version = "v2.0.0"
	notifyCached(root, path)
	if diagnostics.Len() != 0 {
		t.Fatal(diagnostics.String())
	}
}

func TestUpgradeCommand(t *testing.T) {
	old := nixBuild
	defer func() { nixBuild = old }()
	nixBuild = "true"
	root := &cobra.Command{Use: "jmdb", Version: "v1.0.0"}
	Register(root)
	if root.HasSubCommands() {
		t.Fatal("Nix exposes upgrade")
	}
	nixBuild = ""
	if Disabled() {
		t.Skip("test executable in Nix store")
	}
	Register(root)
	root.SetArgs([]string{"upgrade"})
	var out bytes.Buffer
	root.SetOut(&out)
	mock(t, func(url string) string {
		if url != latestURL {
			t.Fatal(url)
		}
		return `[{"tag_name":"v0.9.9"}]`
	})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "up to date") {
		t.Fatalf("%q: %v", out.String(), err)
	}
}
