package cli

import (
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// TestReportScrubsARegisteredSecret covers FR-014: a resolved credential never
// reaches stderr, whatever the message says about it.
func TestReportScrubsARegisteredSecret(t *testing.T) {
	liberrs.ResetSecrets()
	t.Cleanup(liberrs.ResetSecrets)
	liberrs.Register("super-secret-value")

	var stderr strings.Builder
	report(&stderr, "lookup failed for super-secret-value")
	if strings.Contains(stderr.String(), "super-secret-value") {
		t.Fatalf("stderr = %q, the secret survived", stderr.String())
	}
}

// TestSharedConfigErrorKeepsTheUpstreamCode covers FR-015: a secret store that did
// not answer is a connection failure, not a missing config file.
func TestSharedConfigErrorKeepsTheUpstreamCode(t *testing.T) {
	mapped, ok := sharedConfigError(liberrs.New(liberrs.Upstream, "vault did not answer"))
	if !ok {
		t.Fatal("a shared error was not mapped")
	}
	if dberr.Code(mapped) != dberr.CodeConn {
		t.Fatalf("code = %d, want %d", dberr.Code(mapped), dberr.CodeConn)
	}
}
