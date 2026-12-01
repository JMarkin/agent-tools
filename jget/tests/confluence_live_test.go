//go:build live

package tests

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestLiveConfluencePage fetches one real Confluence page named by the owner.
// The credential, if the page needs one, comes from the project settings file;
// nothing is exported here.
func TestLiveConfluencePage(t *testing.T) {
	pageURL := os.Getenv("JGET_LIVE_CONFLUENCE_URL")
	if pageURL == "" {
		t.Skip("JGET_LIVE_CONFLUENCE_URL is not set")
	}
	code, stdout, stderr, elapsed := run(t, "fetch", pageURL, "--format", "json")
	if code != 0 {
		t.Fatalf("fetch exit = %d: %s", code, stderr)
	}
	var env struct {
		Provider string   `json:"provider"`
		Title    string   `json:"title"`
		Markdown string   `json:"markdown"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("payload is not JSON: %v", err)
	}
	if env.Provider != "confluence" {
		t.Fatalf("provider = %q, want confluence; warnings: %v", env.Provider, env.Warnings)
	}
	if strings.TrimSpace(env.Markdown) == "" {
		t.Fatalf("empty body for %s", pageURL)
	}
	if env.Title == "" {
		t.Fatalf("no title for %s", pageURL)
	}
	t.Logf("%s: title=%q bytes=%d elapsed=%s", pageURL, env.Title, len(env.Markdown), elapsed)
}
