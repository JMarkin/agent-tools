package configcmd

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

func TestInitIsRegisteredOnlyWithASetup(t *testing.T) {
	a := newAdapter(t, nil)
	if _, _, err := runTool(t, a, "config", "init"); err == nil {
		t.Fatal("a tool without required fields got a config init")
	}

	a.Setup = func(*cobra.Command, config.Location) error { return nil }
	if _, _, err := runTool(t, a, "config", "init"); err != nil {
		t.Fatalf("config init: %v, want it registered", err)
	}
}

func TestInitRefusesAnExistingFileAndNamesIt(t *testing.T) {
	a := newAdapter(t, nil)
	path := userPath(t, a)
	writeFile(t, path, "default = \"work\"\n")
	called := 0
	a.Setup = func(*cobra.Command, config.Location) error {
		called++
		return nil
	}

	_, _, err := runTool(t, a, "config", "init")
	if err == nil {
		t.Fatal("config init replaced an existing file")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("err = %q, want the kept path named", err)
	}
	if called != 0 {
		t.Errorf("the wizard ran %d times, want it refused before the terminal", called)
	}
}

func TestInitDelegatesToTheToolSetup(t *testing.T) {
	a := newAdapter(t, nil)
	var got config.Location
	a.Setup = func(_ *cobra.Command, loc config.Location) error {
		got = loc
		return nil
	}

	if _, _, err := runTool(t, a, "config", "init"); err != nil {
		t.Fatal(err)
	}
	if got.Path != userPath(t, a) || !got.Missing {
		t.Errorf("setup got %+v, want the missing user-level destination", got)
	}
	if _, err := os.Stat(userPath(t, a)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat: %v, want the wizard alone to decide what to write", err)
	}
}
