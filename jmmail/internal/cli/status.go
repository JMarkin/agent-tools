package cli

import (
	"context"
	"os"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
)

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the active account, endpoint and cache without touching the network",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := openApp(cmd, false)
			if err != nil {
				return err
			}
			defer a.close()
			return a.status(cmd.Context())
		},
	}
}

func (a *app) status(ctx context.Context) error {
	lastLine, err := a.syncLine(ctx)
	if err != nil {
		return err
	}
	lines := []string{
		"account: " + a.account.Name,
		"protocol: " + a.account.Protocol,
		"endpoint: " + endpoint(a.account),
		"cache: " + cache.DefaultPath(a.account.Name),
		"password: " + passwordSource(a.account, a.trusted),
		lastLine,
	}
	for _, line := range lines {
		a.print(line + "\n")
	}
	return nil
}

// passwordSource names the store to look in, never the value it holds.
func passwordSource(acc *config.Account, trusted bool) string {
	if trusted && os.Getenv(acc.EnvPasswordName()) != "" {
		return acc.EnvPasswordName()
	}
	if acc.Password != "" {
		return "config password"
	}
	if !trusted {
		return "none: add password or pass --config"
	}
	return acc.EnvPasswordName() + " or keychain:" + acc.KeychainService
}

// syncLine reports when each cached folder last advanced its marker.
func (a *app) syncLine(ctx context.Context) (string, error) {
	if a.store == nil {
		return "last sync: never", nil // status stays readable before the first sync
	}
	states, err := a.store.Folders(ctx)
	if err != nil {
		return "", err
	}
	if len(states) == 0 {
		return "last sync: never", nil
	}
	line := "last sync:"
	for _, state := range states {
		line += " " + state.Name
		if !state.Marker.LastSync.IsZero() {
			line += " " + state.Marker.LastSync.UTC().Format(cache.DateLayout)
		}
	}
	return line, nil
}
