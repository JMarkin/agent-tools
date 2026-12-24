package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// bodyCmd is a bare command with stdin, so bodySource can be exercised without a run.
func bodyCmd(stdin string) *cobra.Command {
	cmd := &cobra.Command{}
	cmd.SetIn(strings.NewReader(stdin))
	return cmd
}

// TestBodySource covers the three body sources and their conflicts.
func TestBodySource(t *testing.T) {
	file := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(file, []byte("# From file\n"), 0o600); err != nil {
		t.Fatalf("write body file: %v", err)
	}
	cases := []struct{ name, arg, path, stdin, want string }{
		{"inline", "<p>hi</p>", "", "", "<p>hi</p>"},
		{"file", "", file, "", "# From file\n"},
		{"stdin", "", "-", "from stdin", "from stdin"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := bodySource(bodyCmd(tc.stdin), tc.arg, tc.path)
			if err != nil {
				t.Fatalf("bodySource: %v", err)
			}
			if got != tc.want {
				t.Fatalf("body = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestBodySourceUsageErrors covers none, two, empty, oversized and unreadable sources.
func TestBodySourceUsageErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(file, []byte("# From file\n"), 0o600); err != nil {
		t.Fatalf("write body file: %v", err)
	}
	cases := []struct{ name, arg, path, stdin string }{
		{"none", "", "", ""},
		{"two", "<p>hi</p>", file, ""},
		{"empty", "  \n", "", ""},
		{"empty file", "", "-", " \n"},
		{"oversize inline", strings.Repeat("x", bodyCap+1), "", ""},
		{"oversize stdin", "", "-", strings.Repeat("x", bodyCap+1)},
		{"missing file", "", filepath.Join(t.TempDir(), "absent.md"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := bodySource(bodyCmd(tc.stdin), tc.arg, tc.path)
			if errs.CodeOf(err) != errs.Usage {
				t.Fatalf("err = %v, want a usage error", err)
			}
		})
	}
}

// TestWriteBodyWritesUncapped covers FR-008: the file keeps every byte and the write is reported.
func TestWriteBodyWritesUncapped(t *testing.T) {
	cmd := &cobra.Command{}
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	path := filepath.Join(t.TempDir(), "body.md")
	body := []byte(strings.Repeat("a", 5000))
	d := &pageDestination{path: path}
	defer d.close()
	if err := d.prepare(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := d.writeBody(cmd, body); err != nil {
		t.Fatalf("writeBody: %v", err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !bytes.Equal(saved, body) {
		t.Fatalf("file holds %d bytes, want %d", len(saved), len(body))
	}
	wantContains(t, "stderr", stderr.String(), "wrote 5000 bytes to "+path)
}

// TestWriteBodyReportsFailure covers the unclassified failure of an unwritable path.
func TestWriteBodyReportsFailure(t *testing.T) {
	d := &pageDestination{path: filepath.Join(t.TempDir(), "absent", "body.md")}
	if err := d.prepare(t.TempDir()); errs.CodeOf(err) != errs.Failure {
		t.Fatalf("err = %v, want a failure", err)
	}
}

func TestCacheParentTraversal(t *testing.T) {
	largePage(t)
	getPage(t, "123", "--path")
	root := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "jconf", "cache")
	alias := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(root, "unit"), alias); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run(t, "page", "get", "123", "--no-cache", "-o", alias+"/../.gitignore"); code != 2 {
		t.Fatalf("alias exit %d", code)
	}
}
