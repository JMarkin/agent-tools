package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

func TestCredentialInventoryRejectsMalformedRawURL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[connections.work]\nurl = '{{nope:private-value}}'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	creds, err := aliasCredentials(config.Location{Path: path, Trusted: true})
	if errs.CodeOf(err) != errs.Config || !strings.Contains(err.Error(), "connections.work.url") || strings.Contains(err.Error(), "private-value") || len(creds) != 0 {
		t.Fatalf("credentials = %+v, err = %v", creds, err)
	}
}
