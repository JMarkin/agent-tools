package upgrade

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func checkInstallErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func installContent(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	checkInstallErr(t, err)
	if string(b) != want {
		t.Fatalf("%s: got %q, want %q", path, b, want)
	}
}

const (
	tarProgram = "jmdb/bin/jmdb"
	tarSkill   = "jmdb/share/jmdb/skills/jmdb/SKILL.md"
)

func installTar(t *testing.T, names ...string) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "*.tar.gz")
	checkInstallErr(t, err)
	gz := gzip.NewWriter(f)
	w := tar.NewWriter(gz)
	checkInstallErr(t, w.WriteHeader(&tar.Header{Name: "jmdb/", Typeflag: tar.TypeDir}))
	for _, name := range names {
		if name == "link" {
			checkInstallErr(t, w.WriteHeader(&tar.Header{Name: tarProgram, Typeflag: tar.TypeSymlink, Linkname: "outside"}))
			continue
		}
		checkInstallErr(t, w.WriteHeader(&tar.Header{Name: name, Size: 3}))
		_, err = w.Write([]byte("new"))
		checkInstallErr(t, err)
	}
	checkInstallErr(t, w.Close())
	checkInstallErr(t, gz.Close())
	checkInstallErr(t, f.Close())
	return f.Name()
}

func TestInstallUnix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix install")
	}
	for _, test := range []string{"complete", "standalone", "rollback", "symlink", "duplicate", "traversal", "missing", "link", "truncated"} {
		t.Run(test, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			checkInstallErr(t, err)
			bin := filepath.Join(root, "bin")
			exe := filepath.Join(bin, "renamed")
			skill := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(tarSkill, "jmdb/")))
			checkInstallErr(t, os.Mkdir(bin, 0o755))
			if test == "rollback" {
				checkInstallErr(t, os.Mkdir(exe, 0o755))
			} else {
				checkInstallErr(t, os.WriteFile(exe, []byte("old"), 0o755))
			}
			if test != "standalone" {
				checkInstallErr(t, os.MkdirAll(filepath.Dir(skill), 0o755))
				if test == "symlink" {
					checkInstallErr(t, os.Symlink(exe, skill))
				} else {
					checkInstallErr(t, os.WriteFile(skill, []byte("old"), 0o644))
				}
			}
			names := []string{tarProgram, tarSkill}
			switch test {
			case "missing":
				names = names[:1]
			case "link":
				names[0] = "link"
			case "duplicate":
				names = append(names, tarProgram)
			case "traversal":
				names = append(names, "../renamed")
			}
			archive := installTar(t, names...)
			if test == "truncated" {
				info, err := os.Stat(archive)
				checkInstallErr(t, err)
				checkInstallErr(t, os.Truncate(archive, info.Size()-1))
			}
			pending, err := install(exe, "jmdb", archive)
			success := test == "complete" || test == "standalone"
			if pending || (err == nil) != success {
				t.Fatalf("pending=%v err=%v", pending, err)
			}
			want := "old"
			if success {
				want = "new"
				info, err := os.Stat(exe)
				checkInstallErr(t, err)
				if info.Mode()&0o100 == 0 {
					t.Fatal("not executable")
				}
			}
			if test != "rollback" {
				installContent(t, exe, want)
			}
			if test != "standalone" {
				installContent(t, skill, want)
			} else if _, err := os.Stat(skill); !os.IsNotExist(err) {
				t.Fatal("unexpected skill")
			}
			list, err := os.ReadDir(bin)
			checkInstallErr(t, err)
			for _, item := range list {
				if item.Name() != "renamed" && item.Name() != ".upgrade.lock" {
					t.Fatalf("stage leaked: %v", list)
				}
			}
		})
	}
}

func TestInstallZip(t *testing.T) {
	for _, test := range []string{"complete", "link", "duplicate", "traversal"} {
		t.Run(test, func(t *testing.T) {
			f, err := os.CreateTemp(t.TempDir(), "*.zip")
			checkInstallErr(t, err)
			w := zip.NewWriter(f)
			names := []string{"jget/bin/jget.exe", "jget/share/jget/skills/jget/SKILL.md", "jget/bin/yara_x_capi.dll"}
			switch test {
			case "duplicate":
				names = append(names, names[0])
			case "traversal":
				names = append(names, "../outside")
			}
			for i, name := range names {
				h := &zip.FileHeader{Name: name}
				if test == "link" && i == 0 {
					h.SetMode(os.ModeSymlink)
				}
				out, err := w.CreateHeader(h)
				checkInstallErr(t, err)
				_, err = out.Write([]byte("new"))
				checkInstallErr(t, err)
			}
			checkInstallErr(t, w.Close())
			checkInstallErr(t, f.Close())
			stage := t.TempDir()
			files := releaseFiles("jget", "windows")
			err = files.unzip(f.Name(), stage)
			if test != "complete" {
				if err == nil {
					t.Fatal("accepted unsafe zip")
				}
				return
			}
			checkInstallErr(t, err)
			if len(files) != 0 {
				t.Fatalf("missing files: %v", files)
			}
			for _, name := range []string{"program", "SKILL.md", dllName} {
				installContent(t, filepath.Join(stage, name), "new")
			}
		})
	}
}

func TestInstallEntryLimit(t *testing.T) {
	files := releaseFiles("jmdb", "linux")
	if err := files.extract(t.TempDir(), tarSkill, 1<<20+1, strings.NewReader("x")); err == nil || !strings.Contains(err.Error(), "size") {
		t.Fatalf("oversize: %v", err)
	}
}
