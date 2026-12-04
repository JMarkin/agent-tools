package configcmd

import (
	"errors"
	"os"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// editor stands in for the exec seam: it records the argv and runs a hook, so no
// test spawns a real editor.
type editor struct {
	argv []string
	run  func([]string) error
}

// fakeEditor swaps the exec seam for one that records instead of spawning.
func fakeEditor(t *testing.T) *editor {
	t.Helper()
	fake := &editor{}
	previous := runEditor
	runEditor = func(argv []string) error {
		fake.argv = argv
		if fake.run == nil {
			return nil
		}
		return fake.run(argv)
	}
	t.Cleanup(func() { runEditor = previous })
	return fake
}

// terminal reports the given availability, since a test has no controlling one.
func terminal(t *testing.T, available bool) {
	t.Helper()
	previous := config.Promptable
	config.Promptable = func() bool { return available }
	t.Cleanup(func() { config.Promptable = previous })
}

func TestEditRunsVisualBeforeEditorAndSplitsOnWhitespace(t *testing.T) {
	t.Setenv("VISUAL", "  nano --wait  ")
	t.Setenv("EDITOR", "vi")
	terminal(t, true)
	fake := fakeEditor(t)
	a := newAdapter(t, nil)
	path := userPath(t, a)
	writeFile(t, path, "# keep me\ndefault = \"work\"\n")

	if _, _, err := runTool(t, a, "config", "edit"); err != nil {
		t.Fatal(err)
	}
	want := []string{"nano", "--wait", path}
	if len(fake.argv) != len(want) {
		t.Fatalf("argv = %v, want %v", fake.argv, want)
	}
	for i, arg := range want {
		if fake.argv[i] != arg {
			t.Fatalf("argv = %v, want %v", fake.argv, want)
		}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(body); got != "# keep me\ndefault = \"work\"\n" {
		t.Errorf("file = %q, want it untouched", got)
	}
}

func TestEditFallsBackToEditor(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "ed -s")
	terminal(t, true)
	fake := fakeEditor(t)
	a := newAdapter(t, nil)

	if _, _, err := runTool(t, a, "config", "edit"); err != nil {
		t.Fatal(err)
	}
	if len(fake.argv) != 3 || fake.argv[0] != "ed" || fake.argv[1] != "-s" || fake.argv[2] != userPath(t, a) {
		t.Errorf("argv = %v, want [ed -s %s]", fake.argv, userPath(t, a))
	}
}

func TestEditWithoutAnEditorIsAUsageError(t *testing.T) {
	t.Setenv("VISUAL", " ")
	t.Setenv("EDITOR", "")
	terminal(t, true)
	fake := fakeEditor(t)
	a := newAdapter(t, nil)

	_, _, err := runTool(t, a, "config", "edit")
	if got := errs.CodeOf(err); got != errs.Usage {
		t.Fatalf("code = %d (%v), want %d", got, err, errs.Usage)
	}
	if fake.argv != nil {
		t.Errorf("editor ran with %v, want nothing touched", fake.argv)
	}
	if _, statErr := os.Stat(userPath(t, a)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("stat: %v, want no file created", statErr)
	}
}

func TestEditRefusesWithoutATerminal(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "vim")
	terminal(t, false)
	fake := fakeEditor(t)
	a := newAdapter(t, nil)

	_, _, err := runTool(t, a, "config", "edit")
	if got := errs.CodeOf(err); got != errs.Usage {
		t.Fatalf("code = %d (%v), want %d", got, err, errs.Usage)
	}
	if fake.argv != nil {
		t.Errorf("editor ran with %v, want nothing touched", fake.argv)
	}
}

func TestEditKeepsABadEditOnDisk(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "vim")
	terminal(t, true)
	fake := fakeEditor(t)
	broken := "default = = \"work\"\n"
	fake.run = func(argv []string) error {
		writeFile(t, argv[len(argv)-1], broken)
		return nil
	}
	a := newAdapter(t, nil)

	_, stderr, err := runTool(t, a, "config", "edit")
	if got := errs.CodeOf(err); got != errs.Config {
		t.Fatalf("code = %d (%v), want %d", got, err, errs.Config)
	}
	if !strings.Contains(err.Error(), userPath(t, a)) {
		t.Errorf("err = %q, want the diagnostic to name the file", err)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want the diagnostic rendered by the tool", stderr)
	}
	body, readErr := os.ReadFile(userPath(t, a))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if got := string(body); got != broken {
		t.Errorf("file = %q, want the edit kept for repair", got)
	}
}
