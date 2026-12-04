package configcmd

import (
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// runEditor is a seam: tests inject a fake editor instead of spawning a program.
var runEditor = func(argv []string) error {
	cmd := exec.Command(argv[0], argv[1:]...) //nolint:gosec // argv is the user's own $VISUAL/$EDITOR, run without a shell
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func editCommand(a Adapter) *cobra.Command {
	return &cobra.Command{
		Use:   "edit",
		Short: "Open the config in $VISUAL or $EDITOR, then validate it",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return edit(cmd, a) },
	}
}

// edit hands the file to the user's editor and re-parses it afterwards: the file
// is the only place comments survive, so a rejected edit stays on disk to repair.
func edit(cmd *cobra.Command, a Adapter) error {
	argv, err := editorArgv()
	if err != nil {
		return err
	}
	// An editor needs a terminal to draw in, and the command must not guess.
	if !config.Promptable() {
		return errs.New(errs.Usage, "no terminal: config edit is interactive")
	}
	loc, err := destination(cmd, a)
	if err != nil {
		return err
	}
	if err := runEditor(append(argv, loc.Path)); err != nil {
		return errs.Wrap(errs.Config, err, "run %s", argv[0])
	}
	_, err = config.ReadDocument(loc.Path)
	return err
}

// editorArgv resolves $VISUAL before $EDITOR, split on whitespace and run without
// a shell.
func editorArgv() ([]string, error) {
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if argv := strings.Fields(os.Getenv(name)); len(argv) > 0 {
			return argv, nil
		}
	}
	return nil, errs.New(errs.Usage, "no editor: set $VISUAL or $EDITOR")
}
