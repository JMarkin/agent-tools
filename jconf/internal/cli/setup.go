package cli

import (
	"regexp"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// validName keeps a target name usable as a TOML key and an env-var stem.
var validName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// setupRunner is the shared wizard; tests replace it, so no test needs a terminal.
var setupRunner = libconfig.RunSetup

// setupConfig asks for the required fields and writes one new config. A token the
// destination cannot keep stays out of the file, and the error names where it goes.
func setupConfig(cmd *cobra.Command, loc libconfig.Location) error {
	flagged := optionsOf(cmd).target
	dropped := ""
	build := setupBuild(loc.Path, flagged, &dropped)
	if err := setupRunner(cmd.ErrOrStderr(), loc.Path, setupFields(flagged), build); err != nil {
		return err
	}
	if dropped == "" {
		return nil
	}
	return errs.New(errs.Config, "config written without a token").
		WithHint("set %s and name the config with --config or %s", config.TokenEnv(dropped), config.EnvPath)
}

// setupFields asks the three questions in the order jconf always has, and skips
// the name when --target already gave one.
func setupFields(flagged string) []libconfig.SetupField {
	fields := []libconfig.SetupField{
		{
			Key:        "url",
			Label:      "Confluence URL: ",
			RetryLabel: "URL must be http(s) with a host: ",
			Validate:   config.CheckURL,
		},
		{Key: "token", Label: "Access token (input hidden): ", Secret: true},
	}
	if flagged == "" {
		fields = append(fields, libconfig.SetupField{
			Key:        "name",
			Label:      "Target name [default]: ",
			RetryLabel: "Name must match [A-Za-z0-9_.-]: ",
			Default:    "default",
			Validate:   validName.MatchString,
		})
	}
	return fields
}

// setupBuild turns the answers into the document and the notices jconf printed
// before the file existed as a shared wizard.
func setupBuild(path, flagged string, dropped *string) libconfig.SetupBuild {
	return func(answers map[string]string) ([]byte, []libconfig.SetupNotice, error) {
		name := flagged
		if name == "" {
			name = answers["name"]
		}
		body, keepToken, err := config.NewDocument(path, targetConfig(name, answers))
		if err != nil {
			return nil, nil, err
		}
		if !keepToken {
			*dropped = name
			return body, []libconfig.SetupNotice{
				{Message: "token not written: " + path + " is not git-ignored"},
			}, nil
		}
		return body, []libconfig.SetupNotice{{Message: "wrote " + path}}, nil
	}
}

// targetConfig is the one-target document the wizard asks for.
func targetConfig(name string, answers map[string]string) *config.Config {
	return &config.Config{
		Default: name,
		Targets: map[string]*config.Target{name: {
			Name:  name,
			URL:   answers["url"],
			Token: answers["token"],
		}},
	}
}
