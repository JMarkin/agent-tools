package safeoutput

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestParent(t *testing.T) {
	base := t.TempDir()
	cache := filepath.Join(base, "cache")
	if _, err := Parent(cache, cache); !errors.Is(err, ErrUnsafe) {
		t.Fatal("accepted missing cache root", err)
	}
	if err := os.Mkdir(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "link")
	if err := os.Symlink(cache, alias); err != nil {
		t.Skip(err)
	}
	for _, path := range []string{"", base + "/", alias + "/../file", alias + "/file", cache + "/file"} {
		if _, err := Parent(path, cache); !errors.Is(err, ErrUnsafe) {
			t.Fatal(path, err)
		}
	}
	if _, err := Parent(base+"/absent/file", cache); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	dir, err := Parent(base+"/file", cache)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := dir.WriteFile("file", []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
}
