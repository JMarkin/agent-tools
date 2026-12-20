package upgrade

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsReplacement(t *testing.T) {
	// The helper waits for its caller, so launch it from a short-lived test process.
	if os.Getenv("GO_TEST_UPGRADE_CHILD") == "1" {
		root, err := os.Getwd()
		checkInstallErr(t, err)
		pending, err := replaceFiles(filepath.Join(root, "stage"), filepath.Join(root, "jget.exe"), filepath.Join(root, "SKILL.md"))
		checkInstallErr(t, err)
		if !pending {
			t.Fatal("expected deferred install")
		}
		return
	}
	for _, test := range []string{"complete", "rollback", "busy"} {
		root := t.TempDir()
		stage := filepath.Join(root, "stage")
		checkInstallErr(t, os.Mkdir(stage, 0o700))
		for _, name := range []string{"program", dllName, "SKILL.md"} {
			checkInstallErr(t, os.WriteFile(filepath.Join(stage, name), []byte("new"), 0o600))
			if name == "program" {
				name = "jget.exe"
			}
			target := filepath.Join(root, name)
			if test == "rollback" && name == "jget.exe" {
				checkInstallErr(t, os.Mkdir(target, 0o700))
				continue
			}
			checkInstallErr(t, os.WriteFile(target, []byte("old"), 0o600))
		}
		if test == "busy" {
			lock, err := os.Create(filepath.Join(root, ".upgrade.lock"))
			checkInstallErr(t, err)
			t.Cleanup(func() { checkInstallErr(t, lock.Close()) })
		}
		exe, err := os.Executable()
		checkInstallErr(t, err)
		cmd := exec.Command(exe, "-test.run=^TestWindowsReplacement$")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GO_TEST_UPGRADE_CHILD=1")
		checkInstallErr(t, cmd.Run())
		deadline := time.Now().Add(20 * time.Second)
		for {
			if _, err := os.Stat(stage); os.IsNotExist(err) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("Windows helper timed out")
			}
			time.Sleep(50 * time.Millisecond)
		}
		want := "new"
		if test != "complete" {
			want = "old"
		}
		if test != "rollback" {
			installContent(t, filepath.Join(root, "jget.exe"), want)
		}
		installContent(t, filepath.Join(root, dllName), want)
		installContent(t, filepath.Join(root, "SKILL.md"), want)
	}
}
