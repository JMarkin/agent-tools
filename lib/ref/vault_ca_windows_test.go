//go:build windows

package ref

import (
	"bytes"
	"io"
	"path/filepath"
	"testing"
)

func TestVaultCAReadsExplicitFileOnWindows(t *testing.T) {
	_, bundle := caFixture(t, "localhost")
	name := writeCA(t, bundle)
	file, err := openCAFile(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	got, err := io.ReadAll(file)
	if err != nil || !bytes.Equal(got, bundle) {
		t.Fatalf("CA bytes differ: %v", err)
	}
	if _, err := vaultRoots(name); err != nil {
		t.Fatalf("vaultRoots = %v", err)
	}
}

func TestVaultCARejectsInvalidFilesOnWindows(t *testing.T) {
	for _, name := range []string{filepath.Join(t.TempDir(), "sensitive-path-canary"), t.TempDir(), "NUL"} {
		assertCAConfigError(t, name)
	}
}
