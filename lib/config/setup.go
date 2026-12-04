package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// SetupField is one question of the interactive setup. Labels, validators and
// defaults stay the tool's own, so every CLI asks the same way about its fields.
type SetupField struct {
	Key        string // stable identifier the builder reads
	Label      string // first prompt, identical to the tool's historical one
	RetryLabel string // second prompt after Validate rejected an answer
	Default    string // pre-filled answer; empty means none
	Secret     bool   // read with echo off
	Validate   func(string) bool
}

// SetupNotice is a line the wizard prints after it publishes the file.
type SetupNotice struct {
	Message string
	Err     error
}

// SetupBuild turns the collected answers into a document, plus the notices that
// explain what it did and did not write.
type SetupBuild func(answers map[string]string) ([]byte, []SetupNotice, error)

// RunSetup asks every field, then publishes one new file. Nothing touches the
// filesystem before every answer is in, so a cancellation leaves no file and no
// directory behind.
func RunSetup(out io.Writer, path string, fields []SetupField, build SetupBuild) error {
	if err := refuseExisting(path); err != nil {
		return err
	}
	console, err := OpenConsole(out)
	if err != nil {
		return errs.Wrap(errs.Config, err, "no config at %s", path)
	}
	defer func() { _ = console.Close() }()
	fmt.Fprintf(out, "\nNo config found, creating %s\n\n", path)
	answers := make(map[string]string, len(fields))
	for _, field := range fields {
		answer, err := ask(console, field)
		if err != nil {
			return err
		}
		answers[field.Key] = answer
	}
	body, notices, err := build(answers)
	if err != nil {
		return err
	}
	if err := WriteNew(path, body); err != nil {
		return err
	}
	for _, notice := range notices {
		fmt.Fprintln(out, notice.text())
	}
	return nil
}

// refuseExisting keeps a file the user already has, naming it, before the wizard
// asks anything.
func refuseExisting(path string) error {
	switch _, err := os.Stat(path); {
	case err == nil:
		return errs.New(errs.Config, "config %s already exists; it was left unchanged", path)
	case !errors.Is(err, os.ErrNotExist):
		return errs.Wrap(errs.Config, err, "stat %s", path)
	}
	return nil
}

// ask reads one answer, asking again once with the retry label when Validate
// rejects it. An empty answer takes the default, and a field without one cancels.
func ask(console *Console, field SetupField) (string, error) {
	label := field.Label
	for range 2 {
		answer, err := read(console, field.Secret, label)
		if err != nil {
			return "", ErrCancelled
		}
		if answer = strings.TrimSpace(answer); answer == "" {
			if field.Default != "" {
				return field.Default, nil
			}
			return "", ErrCancelled
		}
		if field.Validate == nil || field.Validate(answer) {
			return answer, nil
		}
		label = field.RetryLabel
	}
	return "", ErrCancelled
}

// read takes one line, hidden when the field holds a credential.
func read(console *Console, hidden bool, label string) (string, error) {
	if hidden {
		return console.AskSecret(label)
	}
	return console.AskLine(label)
}

// text renders a notice: a message with its cause, or the cause alone.
func (n SetupNotice) text() string {
	switch {
	case n.Err == nil:
		return n.Message
	case n.Message == "":
		return n.Err.Error()
	}
	return n.Message + ": " + n.Err.Error()
}
