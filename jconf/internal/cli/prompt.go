package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// errCancelled ends setup without writing anything.
var errCancelled = errs.New(errs.Usage, "setup canceled; nothing written")

// validName keeps a target name usable as a TOML key and an env-var stem.
var validName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// console reads answers from the controlling terminal, never from stdin: the
// command may be reading its body there.
type console struct {
	in   *os.File
	out  io.Writer
	rd   *bufio.Reader
	line func() (string, error)
	hide func() (string, error)
}

// promptable reports whether a controlling terminal is available.
var promptable = func() bool {
	tty, err := openTTY()
	if err != nil {
		return false
	}
	_ = tty.Close()
	return true
}

// openConsole is swappable so tests never need a real terminal.
var openConsole = func(out io.Writer) (*console, error) {
	tty, err := openTTY()
	if err != nil {
		return nil, err
	}
	return newConsole(tty, out), nil
}

// newConsole wires a terminal handle: visible lines through a buffered reader,
// the secret straight from the fd, because echo-off reads are its own business.
func newConsole(tty *os.File, out io.Writer) *console {
	c := &console{in: tty, out: out, rd: bufio.NewReader(tty)}
	c.line = func() (string, error) {
		raw, err := c.rd.ReadString('\n')
		if raw == "" && err != nil {
			return "", err
		}
		return strings.TrimRight(raw, "\r\n"), nil
	}
	c.hide = func() (string, error) {
		raw, err := term.ReadPassword(int(tty.Fd()))
		return string(raw), err
	}
	return c
}

// openTTY opens the controlling terminal and refuses a non-terminal fd.
func openTTY() (*os.File, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	if !term.IsTerminal(int(tty.Fd())) {
		_ = tty.Close()
		return nil, errors.New("/dev/tty is not a terminal")
	}
	return tty, nil
}

// askLine writes the label and reads one visible line.
func (c *console) askLine(label string) (string, error) {
	fmt.Fprint(c.out, label)
	return c.line()
}

// askSecret writes the label and reads one line with echo off.
func (c *console) askSecret(label string) (string, error) {
	fmt.Fprint(c.out, label)
	raw, err := c.hide()
	fmt.Fprintln(c.out)
	return raw, err
}

// bootstrap asks for the required fields and writes a project config.
func bootstrap(cmd *cobra.Command, path string) error {
	out := cmd.ErrOrStderr()
	c, err := openConsole(out)
	if err != nil {
		return errs.Wrap(errs.Config, err, "open terminal")
	}
	defer func() { _ = c.in.Close() }()
	fmt.Fprintf(out, "\nNo config found, creating %s\n\n", path)
	target, err := askTarget(c, optionsOf(cmd).target)
	if err != nil {
		return err
	}
	cfg := &config.Config{Default: target.Name, Targets: map[string]*config.Target{target.Name: target}}
	written, err := config.WriteNew(path, cfg)
	if err != nil {
		return err
	}
	if !written {
		report(out, fmt.Sprintf("token not written: %s is not git-ignored", path))
		return errs.New(errs.Config, "config written without a token").
			WithHint("set %s and name the config with --config or %s", config.TokenEnv(target.Name), config.EnvPath)
	}
	report(out, "wrote "+path)
	return nil
}

// askTarget collects the three answers, skipping the name when --target named it.
func askTarget(c *console, name string) (*config.Target, error) {
	url, err := askURL(c)
	if err != nil {
		return nil, err
	}
	token, err := askToken(c)
	if err != nil {
		return nil, err
	}
	if name == "" {
		if name, err = askName(c); err != nil {
			return nil, err
		}
	}
	return &config.Target{Name: name, URL: url, Token: token}, nil
}

// askURL re-asks once on a bad URL, then gives up.
func askURL(c *console) (string, error) {
	label := "Confluence URL: "
	for range 2 {
		raw, err := c.askLine(label)
		if err != nil {
			return "", errCancelled
		}
		if raw = strings.TrimSpace(raw); raw == "" {
			return "", errCancelled
		}
		if config.CheckURL(raw) {
			return raw, nil
		}
		label = "URL must be http(s) with a host: "
	}
	return "", errCancelled
}

// askToken reads the hidden token; an empty answer cancels setup.
func askToken(c *console) (string, error) {
	raw, err := c.askSecret("Access token (input hidden): ")
	if err != nil {
		return "", errCancelled
	}
	if raw = strings.TrimSpace(raw); raw == "" {
		return "", errCancelled
	}
	return raw, nil
}

// askName takes the target name, defaulting to "default" on an empty answer.
func askName(c *console) (string, error) {
	label := "Target name [default]: "
	for range 2 {
		raw, err := c.askLine(label)
		if err != nil {
			return "", errCancelled
		}
		if raw = strings.TrimSpace(raw); raw == "" {
			return "default", nil
		}
		if validName.MatchString(raw) {
			return raw, nil
		}
		label = "Name must match [A-Za-z0-9_.-]: "
	}
	return "", errCancelled
}
