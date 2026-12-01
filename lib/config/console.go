package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// ErrCancelled ends setup without writing anything.
var ErrCancelled = errs.New(errs.Usage, "setup canceled; nothing written")

// Console reads answers from the controlling terminal, never from stdin: the
// command may be reading its own body there.
type Console struct {
	in   *os.File
	out  io.Writer
	rd   *bufio.Reader
	Line func() (string, error)
	Hide func() (string, error)
}

// Promptable reports whether a controlling terminal is available. Swappable so
// tests never need a real one.
var Promptable = func() bool {
	tty, err := openTTY()
	if err != nil {
		return false
	}
	_ = tty.Close()
	return true
}

// OpenConsole opens the controlling terminal and refuses a non-terminal fd, so a
// redirected or detached process asks nothing.
var OpenConsole = func(out io.Writer) (*Console, error) {
	tty, err := openTTY()
	if err != nil {
		return nil, err
	}
	return newConsole(tty, out), nil
}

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

// newConsole wires a terminal handle: visible lines through a buffered reader,
// the secret straight from the fd, because echo-off reads are its own business.
func newConsole(tty *os.File, out io.Writer) *Console {
	c := &Console{in: tty, out: out, rd: bufio.NewReader(tty)}
	c.Line = func() (string, error) {
		raw, err := c.rd.ReadString('\n')
		if raw == "" && err != nil {
			return "", err
		}
		return strings.TrimRight(raw, "\r\n"), nil
	}
	c.Hide = func() (string, error) {
		raw, err := term.ReadPassword(int(tty.Fd()))
		return string(raw), err
	}
	return c
}

// Close releases the terminal handle.
func (c *Console) Close() error { return c.in.Close() }

// AskLine writes the label and reads one visible line.
func (c *Console) AskLine(label string) (string, error) {
	fmt.Fprint(c.out, label)
	return c.Line()
}

// AskSecret writes the label and reads one line with echo off.
func (c *Console) AskSecret(label string) (string, error) {
	fmt.Fprint(c.out, label)
	raw, err := c.Hide()
	fmt.Fprintln(c.out)
	return raw, err
}
