package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func putConfig(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImportOrder(t *testing.T) {
	dir := t.TempDir()
	loc := Location{Path: filepath.Join(dir, "settings.toml")}
	putConfig(t, filepath.Join(dir, "a"), "[[hosts]]\nname='a'\n[opts]\nn=5\non=true\nname='a'\nlist=[1]")
	putConfig(t, filepath.Join(dir, "b"), "[[hosts]]\nname='b'\n[opts]\nname='b'\nlist=[2]")
	putConfig(t, loc.Path, "import=['a','b']\n[opts]\nn=0\non=false\nlist=[]")
	raw, err := ReadFile(loc)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := toml.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"hosts": []any{map[string]any{"name": "a"}, map[string]any{"name": "b"}}, "opts": map[string]any{"n": int64(0), "on": false, "name": "b", "list": []any{int64(1), int64(2)}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
}

func TestImportRefusals(t *testing.T) {
	dir := t.TempDir()
	loc := Location{Path: filepath.Join(dir, "settings.toml")}
	putConfig(t, filepath.Join(dir, "bad"), "token='canary")
	putConfig(t, filepath.Join(dir, "nested"), "import=[]")
	putConfig(t, filepath.Join(dir, "ok"), "x=1")
	for _, body := range []string{"import='ok'", "import=[1]", "import=['']", "import=['ok','missing']", "import=['bad']", "import=['nested']", "import=['.']", "import=['ok']\nx='canary'"} {
		putConfig(t, loc.Path, body)
		if doc, err := ReadMerged(loc); doc != nil || err == nil || errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "canary") {
			t.Errorf("%s: %v, %v", body, doc, err)
		}
	}
}

func TestImportTrust(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	outside := filepath.Join(home, "outside")
	putConfig(t, outside, "n=1")
	dir := filepath.Join(home, "project")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	loc := Location{Path: filepath.Join(dir, "settings.toml")}
	paths := []string{outside, "~/outside", "../outside"}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err == nil {
		paths = append(paths, "link")
	}
	for _, path := range paths {
		putConfig(t, loc.Path, fmt.Sprintf("import=[%q]", path))
		loc.Trusted = false
		if _, err := ReadMerged(loc); err == nil {
			t.Errorf("project accepted %s", path)
		}
		loc.Trusted = true
		if _, err := ReadMerged(loc); err != nil {
			t.Error(err)
		}
	}
}

func TestTrustedImportIntegrity(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permissions")
	}
	dir := t.TempDir()
	loc := Location{Path: filepath.Join(dir, "settings.toml"), Trusted: true}
	putConfig(t, loc.Path, "import=['data']")
	path := filepath.Join(dir, "data")
	putConfig(t, path, "[targets.work]\nurl='https://example.com'")
	if err := os.Chmod(path, 0o664); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadMerged(loc); err == nil {
		t.Fatal("trusted writable endpoint")
	}
}

func TestPublicAuthMethods(t *testing.T) {
	dir := t.TempDir()
	loc := Location{Path: filepath.Join(dir, "settings.toml"), Trusted: true}
	putConfig(t, loc.Path, "import=['mail.toml']")
	path := filepath.Join(dir, "mail.toml")
	putConfig(t, path, "[accounts.work.ews]\nauth=['ntlm','basic']")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadMerged(loc); err != nil {
		t.Fatal(err)
	}
}

func TestImportSecretPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permissions")
	}
	dir := t.TempDir()
	loc := Location{Path: filepath.Join(dir, "settings.toml")}
	putConfig(t, loc.Path, "import=['data']")
	path := filepath.Join(dir, "data")
	for _, body := range []string{"[[hosts]]\ntoken='canary'", "[account]\npassword='canary'", "url='postgres://u:canary@db'", "url='postgres://db/app?password=canary'", "url='postgres://db/app?ssl%70assword=canary'", "url='postgres://db/app?%70assword=canary#x;y'", "auth=['Bearer canary']"} {
		putConfig(t, path, body)
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadMerged(loc); err == nil || strings.Contains(err.Error(), "canary") {
			t.Errorf("unsafe import: %v", err)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadMerged(loc); err != nil {
			t.Fatal(err)
		}
	}
}
