package cli

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// validName keeps a target name usable as a TOML key and an env-var stem.
var validName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// console pairs the shared terminal handle with jconf's own prompt stream, so
// the labels land on stderr with the rest of the diagnostics.
type console struct {
	*libconfig.Console
	out io.Writer
}

// askLine writes the label and reads one visible line.
func (c *console) askLine(label string) (string, error) {
	fmt.Fprint(c.out, label)
	return c.Line()
}

// askSecret writes the label and reads one line with echo off.
func (c *console) askSecret(label string) (string, error) {
	fmt.Fprint(c.out, label)
	raw, err := c.Hide()
	fmt.Fprintln(c.out)
	return raw, err
}

// bootstrap asks for the required fields and writes a project config.
func bootstrap(cmd *cobra.Command, path string) error {
	out := cmd.ErrOrStderr()
	term, err := libconfig.OpenConsole(out)
	if err != nil {
		return errs.Wrap(errs.Config, err, "open terminal")
	}
	defer func() { _ = term.Close() }()
	c := &console{Console: term, out: out}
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
			return "", libconfig.ErrCancelled
		}
		if raw = strings.TrimSpace(raw); raw == "" {
			return "", libconfig.ErrCancelled
		}
		if config.CheckURL(raw) {
			return raw, nil
		}
		label = "URL must be http(s) with a host: "
	}
	return "", libconfig.ErrCancelled
}

// askToken reads the hidden token; an empty answer cancels setup.
func askToken(c *console) (string, error) {
	raw, err := c.askSecret("Access token (input hidden): ")
	if err != nil {
		return "", libconfig.ErrCancelled
	}
	if raw = strings.TrimSpace(raw); raw == "" {
		return "", libconfig.ErrCancelled
	}
	return raw, nil
}

// askName takes the target name, defaulting to "default" on an empty answer.
func askName(c *console) (string, error) {
	label := "Target name [default]: "
	for range 2 {
		raw, err := c.askLine(label)
		if err != nil {
			return "", libconfig.ErrCancelled
		}
		if raw = strings.TrimSpace(raw); raw == "" {
			return "default", nil
		}
		if validName.MatchString(raw) {
			return raw, nil
		}
		label = "Name must match [A-Za-z0-9_.-]: "
	}
	return "", libconfig.ErrCancelled
}
