//go:build !windows

package ref

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

func TestVaultCAUnsafeFiles(t *testing.T) {
	_, bundle := caFixture(t, "localhost")
	for _, mode := range []os.FileMode{0o644, 0o620, 0o601} {
		name := writeCA(t, bundle)
		if err := os.Chmod(name, mode); err != nil {
			t.Fatal(err)
		}
		assertCAConfigError(t, name)
	}
	name := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(writeCA(t, bundle), name); err != nil {
		t.Fatal(err)
	}
	assertCAConfigError(t, name)
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	assertCAConfigError(t, fifo)
}

func TestVaultCAMetadata(t *testing.T) {
	uid := uint32(os.Getuid())
	for _, tc := range []struct {
		name string
		stat unix.Stat_t
		want bool
	}{
		{"current owner", unix.Stat_t{Uid: uid, Mode: unix.S_IFREG | 0o600}, true},
		{"owner read only", unix.Stat_t{Uid: uid, Mode: unix.S_IFREG | 0o400}, true},
		{"foreign owner", unix.Stat_t{Uid: uid ^ 1, Mode: unix.S_IFREG | 0o600}, false},
		{"group read", unix.Stat_t{Uid: uid, Mode: unix.S_IFREG | 0o640}, false},
		{"group write", unix.Stat_t{Uid: uid, Mode: unix.S_IFREG | 0o620}, false},
		{"other execute", unix.Stat_t{Uid: uid, Mode: unix.S_IFREG | 0o601}, false},
		{"directory", unix.Stat_t{Uid: uid, Mode: unix.S_IFDIR | 0o700}, false},
		{"fifo", unix.Stat_t{Uid: uid, Mode: unix.S_IFIFO | 0o600}, false},
		{"symlink", unix.Stat_t{Uid: uid, Mode: unix.S_IFLNK | 0o600}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validCAMetadata(&tc.stat); got != tc.want {
				t.Fatalf("validCAMetadata = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestVaultCAGuardsDoNotOpenFIFO(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	o := vaultOptions("https://vault.invalid", time.Second)
	o.Vaults[DefaultBackend] = Backend{Address: "https://vault.invalid", CAFile: fifo}
	o.Token = func() (string, error) { t.Fatal("guard read a token"); return "", nil }
	if _, err := Expand("token", "literal", o); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Check("{{vault:kv/item#token}}"); err != nil {
		t.Fatal(err)
	}
	o.Trusted = false
	if _, err := Expand("token", "{{vault:kv/item#token}}", o); errs.CodeOf(err) != errs.Config {
		t.Fatalf("untrusted = %v", err)
	}
	o.Trusted = true
	if _, err := Expand("token", "{{vault.unknown:kv/item#token}}", o); errs.CodeOf(err) != errs.Config {
		t.Fatalf("unknown = %v", err)
	}
	o.Token = func() (string, error) { return "", nil }
	if _, err := Expand("token", "{{vault:kv/item#token}}", o); errs.CodeOf(err) != errs.Config {
		t.Fatalf("no token = %v", err)
	}
}
