package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// setupRunner is the shared wizard; tests replace it, so no test needs a terminal.
var setupRunner = libconfig.RunSetup

// setupConfig asks for the two fields jmdb cannot default and writes one store
// holding that connection as the active one.
func setupConfig(cmd *cobra.Command, loc libconfig.Location) error {
	return setupRunner(cmd.ErrOrStderr(), loc.Path, setupFields(), setupBuild(loc.Path))
}

// setupFields asks the questions in the order jmdb always has.
func setupFields() []libconfig.SetupField {
	return []libconfig.SetupField{
		{
			Key:        "url",
			Label:      "Connection URL: ",
			RetryLabel: "URL must be sqlite, a path, postgres or clickhouse: ",
			Validate:   func(raw string) bool { return driver.Detect(raw) != "" },
		},
		{
			Key:      "alias",
			Label:    "Connection alias: ",
			Validate: func(raw string) bool { return strings.TrimSpace(raw) != "" },
		},
	}
}

// setupBuild turns the answers into the store body and the notices jmdb printed
// before the file existed as a shared wizard.
func setupBuild(path string) libconfig.SetupBuild {
	return func(answers map[string]string) ([]byte, []libconfig.SetupNotice, error) {
		rawURL, alias := strings.TrimSpace(answers["url"]), strings.TrimSpace(answers["alias"])
		body, keepPassword, err := store.NewDocument(path, alias, rawURL, driver.Detect(rawURL))
		if err != nil {
			return nil, nil, dberr.Config("write %s: %v", path, err)
		}
		if !keepPassword {
			return body, []libconfig.SetupNotice{
				{Message: fmt.Sprintf("password not written: %s is not git-ignored", path)},
				{Message: fmt.Sprintf("hint: set %s or add the password to the keychain (service %q, account %q)",
					store.PasswordEnv(alias), store.KeychainService, alias)},
			}, nil
		}
		return body, []libconfig.SetupNotice{{Message: "wrote " + path}}, nil
	}
}
