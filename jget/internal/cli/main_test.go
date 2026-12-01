package cli

import (
	"context"
	"os"
	"testing"

	cookiespkg "git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cookies"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
)

// TestMain pins the host seams so a run never depends on installed browsers.
// Tests that need a source replace them per test and restore these.
func TestMain(m *testing.M) {
	browserFactory = func() fetch.Browser { return nil }
	cookieLoader = func(context.Context, cookiespkg.Options) (*cookiespkg.Source, error) {
		return &cookiespkg.Source{}, nil
	}
	os.Exit(m.Run())
}
