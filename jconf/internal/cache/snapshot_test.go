package cache

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
)

const testOrigin = "https://wiki.example.com/wiki"

func snapshotOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func openSnapshots(t *testing.T, base string) *Snapshots {
	t.Helper()
	s, err := OpenSnapshots(base, "work", testOrigin, false)
	snapshotOK(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

func testPage(id string, v int) confluence.Page {
	return confluence.Page{ID: id, Version: v, Space: "DEV", Title: "Runbook", Body: "<p>Text</p>", Markdown: "Text\n"}
}

func TestSnapshotRoots(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	for file, want := range map[string]string{
		".jconf/config.toml":       ".jconf",
		"/project/.jconf/alt.toml": "/project/.jconf",
		"/outside/custom.toml":     filepath.Join(home, "jconf"),
	} {
		got, err := SnapshotBase(file)
		snapshotOK(t, err)
		abs, err := filepath.Abs(want)
		snapshotOK(t, err)
		if got != abs {
			t.Errorf("base %q want %q", got, abs)
		}
	}
	for _, name := range []string{"", "..", ".", "a/b", "a\\b", "bad\nname"} {
		if _, err := OpenSnapshots(home, name, testOrigin, false); err == nil {
			t.Errorf("accepted target %q", name)
		}
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	base := t.TempDir()
	s := openSnapshots(t, base)
	p := testPage("123", 7)
	snapshotOK(t, s.Save(p, []string{"macro"}))
	path := filepath.Join(base, "cache", "work", "123.md")
	if s.Path("123") != path {
		t.Fatal(s.Path("123"))
	}
	for file, mode := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700, filepath.Join(filepath.Dir(path), "123.meta.json"): 0o600} {
		info, err := os.Stat(file)
		snapshotOK(t, err)
		if info.Mode().Perm() != mode {
			t.Errorf("%s: %o", file, info.Mode().Perm())
		}
	}
	raw, err := os.ReadFile(path)
	snapshotOK(t, err)
	if string(raw) != p.Markdown {
		t.Fatal("Markdown changed")
	}
	snapshotOK(t, s.Save(testPage("123", 6), nil))
	snap, err := s.Lookup("", "DEV", "Runbook")
	snapshotOK(t, err)
	if snap.Page.Version != 7 || snap.Page.Body != p.Body || len(snap.Dropped) != 1 || snap.Dropped[0] != "macro" {
		t.Fatal("snapshot regressed")
	}
	snapshotOK(t, s.Save(testPage("124", 7), nil))
	if _, err := s.Lookup("", "DEV", "Runbook"); !errors.Is(err, ErrAmbiguous) {
		t.Fatal("ambiguous title accepted")
	}
	snapshotOK(t, s.Remove("124"))
	snapshotOK(t, os.WriteFile(path, []byte("interrupted"), 0o600))
	if _, err := s.Lookup("123", "", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("mixed pair: %v", err)
	}
	if err := s.Save(testPage("../1", 8), nil); err == nil {
		t.Fatal("unsafe id accepted")
	}
	s.Close()
	if other, err := OpenSnapshots(base, "work", "https://wiki.example.com/other", false); err == nil {
		other.Close()
		t.Fatal("server binding ignored")
	}
}

func TestSnapshotRejectsLinks(t *testing.T) {
	for _, name := range []string{".lock", "123.md", "123.meta.json"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			s := openSnapshots(t, base)
			s.Close()
			dest := filepath.Join(base, "outside")
			snapshotOK(t, os.WriteFile(dest, []byte("safe"), 0o600))
			link := filepath.Join(base, "cache", "work", name)
			if name == ".lock" {
				snapshotOK(t, os.Remove(link))
			}
			snapshotOK(t, os.Symlink(dest, link))
			other, err := OpenSnapshots(base, "work", testOrigin, false)
			if err == nil {
				defer other.Close()
				err = other.Save(testPage("123", 1), nil)
			}
			if err == nil {
				t.Fatal("accepted symlink")
			}
			got, err := os.ReadFile(dest)
			snapshotOK(t, err)
			if string(got) != "safe" {
				t.Fatal("link target modified")
			}
		})
	}
}

func TestSnapshotGit(t *testing.T) {
	for _, preset := range []bool{false, true} {
		dir := t.TempDir()
		git := func(args ...string) string {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %s", args, out)
			}
			return string(out)
		}
		git("init", "-q")
		base := filepath.Join(dir, ".jconf")
		if preset {
			snapshotOK(t, os.Mkdir(base, 0o700))
			snapshotOK(t, os.WriteFile(filepath.Join(base, ".gitignore"), []byte("config.toml*\n"), 0o600))
		}
		s := openSnapshots(t, base)
		snapshotOK(t, s.Save(testPage("123", 7), nil))
		s.Close()
		tmp := filepath.Join(base, "cache", "work", "temporary")
		snapshotOK(t, os.WriteFile(tmp, nil, 0o600))
		git("add", ".")
		if got := git("ls-files", ".jconf/cache"); got != "" {
			t.Fatal(got)
		}
		git("add", "-f", ".jconf/cache/work/123.md")
		other, err := OpenSnapshots(base, "work", testOrigin, false)
		if err == nil {
			err = other.Save(testPage("123", 8), nil)
			other.Close()
		}
		if err == nil {
			t.Fatal("overwriting tracked snapshot")
		}
	}
}

func TestSnapshotConflictingIgnore(t *testing.T) {
	dir := t.TempDir()
	snapshotOK(t, os.Mkdir(filepath.Join(dir, "cache"), 0o700))
	snapshotOK(t, os.WriteFile(filepath.Join(dir, "cache", ".gitignore"), []byte("other\n"), 0o600))
	if s, err := OpenSnapshots(dir, "work", testOrigin, false); err == nil {
		s.Close()
		t.Fatal("conflicting ignore accepted")
	}
}

func TestSnapshotProcesses(t *testing.T) {
	if dir := os.Getenv("JCONF_SNAPSHOT_CHILD"); dir != "" {
		f, err := os.Open(filepath.Join(dir, "cache", "work", ".lock"))
		snapshotOK(t, err)
		defer func() { _ = f.Close() }()
		if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); !errors.Is(err, unix.EWOULDBLOCK) {
			t.Fatalf("expected held lock: %v", err)
		}
		return
	}
	base := t.TempDir()
	s := openSnapshots(t, base)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSnapshotProcesses$")
	cmd.Env = append(os.Environ(), "JCONF_SNAPSHOT_CHILD="+base)
	cmd.Stderr = os.Stderr
	snapshotOK(t, cmd.Run())
	snapshotOK(t, s.Save(testPage("123", 7), nil))
	s.Close()
	other := openSnapshots(t, base)
	snapshotOK(t, other.Save(testPage("123", 6), nil))
	got, err := other.Lookup("123", "", "")
	snapshotOK(t, err)
	if got.Page.Version != 7 {
		t.Fatal("older writer won")
	}
}

func TestSnapshotBindingAndDamage(t *testing.T) {
	base := t.TempDir()
	s := openSnapshots(t, base)
	snapshotOK(t, s.Save(testPage("123", 7), nil))
	s.Close()
	other, err := OpenSnapshots(base, "work", "https://WIKI.example.com:443/wiki/", false)
	snapshotOK(t, err)
	dir := filepath.Join(base, "cache", "work")
	snapshotOK(t, os.WriteFile(filepath.Join(dir, "123.meta.json"), []byte("{"), 0o600))
	if _, err := other.Lookup("123", "", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("broken sidecar: %v", err)
	}
	other.Close()
	lock := filepath.Join(dir, ".lock")
	snapshotOK(t, os.Remove(lock))
	outside := filepath.Join(base, "target")
	snapshotOK(t, os.WriteFile(outside, []byte("untouched"), 0o600))
	snapshotOK(t, os.Link(outside, lock))
	if bad, err := OpenSnapshots(base, "work", testOrigin, false); err == nil {
		bad.Close()
		t.Fatal("hardline lock permitted")
	}
	raw, err := os.ReadFile(outside)
	snapshotOK(t, err)
	if string(raw) != "untouched" {
		t.Error("changed hardlink target")
	}
}

func TestSnapshotOffline(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	base, err := SnapshotBase("/other/config")
	snapshotOK(t, err)
	if _, err := OpenSnapshots(base, "work", testOrigin, true); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	s := openSnapshots(t, base)
	p := testPage("123", 7)
	p.URL = "https://wiki.example.com/wiki/path?secret=hidden"
	snapshotOK(t, s.Save(p, nil))
	s.Close()
	cached, err := OpenSnapshots(base, "work", testOrigin, true)
	snapshotOK(t, err)
	defer cached.Close()
	snap, err := cached.Lookup("123", "", "")
	snapshotOK(t, err)
	if snap.Page.URL != "https://wiki.example.com/wiki/path" {
		t.Error("query persisted")
	}
	if _, err := cached.Lookup("", "DEV", "absent"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := cached.Lookup("bad", "", ""); err == nil {
		t.Fatal("invalid id")
	}
	if err := cached.Remove("bad"); err == nil {
		t.Fatal("invalid delete")
	}
}

func TestSnapshotRefusesUnsafeState(t *testing.T) {
	for _, raw := range []string{"ftp://wiki.example.com", "https://u@wiki.example.com", "https://wiki.example.com?a=b", "https://%zz"} {
		if _, err := Server(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if got, err := Server("http://wiki.example.com:80/"); err != nil || got != "http://wiki.example.com" {
		t.Fatal(got, err)
	}
	base := t.TempDir()
	s := openSnapshots(t, base)
	snapshotOK(t, s.Save(testPage("123", 7), nil))
	path := s.Path("123")
	snapshotOK(t, os.Chmod(path, 0o644))
	if _, err := s.Lookup("123", "", ""); err == nil {
		t.Error("public snapshot")
	}
	if err := s.Save(testPage("123", 8), nil); err == nil {
		t.Error("public destination")
	}
	s.Close()
	snapshotOK(t, os.Chmod(filepath.Dir(path), 0o755))
	if _, err := OpenSnapshots(base, "work", testOrigin, false); err == nil {
		t.Error("public cache")
	}
}

func TestSnapshotRefusesDirectoryLinks(t *testing.T) {
	base := t.TempDir()
	linked := filepath.Join(t.TempDir(), "link")
	snapshotOK(t, os.Symlink(base, linked))
	if _, err := OpenSnapshots(linked, "work", testOrigin, false); err == nil {
		t.Fatal("linked base")
	}
	s := openSnapshots(t, base)
	snapshotOK(t, os.WriteFile(filepath.Join(base, "cache", "work", "broken.meta.json"), nil, 0o600))
	snapshotOK(t, s.Save(testPage("123", 7), nil))
	snapshotOK(t, os.WriteFile(s.Path("123"), []byte("altered"), 0o600))
	if _, err := s.Lookup("", "DEV", "Runbook"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	s.Close()
	snapshotOK(t, os.WriteFile(filepath.Join(base, "cache", "work", ".gitignore"), []byte("!*"), 0o600))
	if _, err := OpenSnapshots(base, "work", testOrigin, false); err == nil {
		t.Fatal("nested override")
	}
}

func TestSnapshotRefusesNonDirectory(t *testing.T) {
	base := t.TempDir()
	file := filepath.Join(base, "file")
	snapshotOK(t, os.WriteFile(file, nil, 0o600))
	if _, err := OpenSnapshots(file, "work", testOrigin, false); err == nil {
		t.Fatal("file as root")
	}
	snapshotOK(t, os.Symlink(base, filepath.Join(base, "cache")))
	if _, err := OpenSnapshots(base, "work", testOrigin, false); err == nil {
		t.Fatal("linked cache")
	}
}

func TestSaveLatestReturnsRetainedSnapshot(t *testing.T) {
	s := openSnapshots(t, t.TempDir())
	current := testPage("123", 8)
	snapshotOK(t, s.Save(current, []string{"macro"}))
	old := testPage("123", 7)
	old.Markdown = "obsolete"
	got, err := s.SaveLatest(&Snapshot{Page: old})
	snapshotOK(t, err)
	if got.Page.Version != current.Version || got.Page.Markdown != current.Markdown || len(got.Dropped) != 1 {
		t.Fatalf("retained snapshot: %+v", got)
	}
}
