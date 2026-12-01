package cli

import (
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

// complete runs cobra's hidden __complete command and returns the offered
// values with the trailing directive line.
func (h *harness) complete(args ...string) (values []string, directive string) {
	h.t.Helper()
	h.stdout.Reset()
	h.stderr.Reset()
	if code := ExecuteArgs(append([]string{"__complete"}, args...), &h.stdout, &h.stderr); code != errs.CodeOK {
		h.t.Fatalf("complete %v: code = %d, stderr = %s", args, code, h.stderrText())
	}
	lines := strings.Split(strings.TrimSpace(h.stdoutText()), "\n")
	return lines[:len(lines)-1], lines[len(lines)-1]
}

func TestCompletionScriptCommandIsEnabled(t *testing.T) {
	h := newHarness(t)
	if code := h.run("completion", "bash"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "__start_jmmail")
}

func TestAccountCompletionListsConfiguredAccounts(t *testing.T) {
	h := newHarness(t)
	values, directive := h.complete("list", "--account", "")
	if got := strings.Join(values, ","); got != "personal,work" {
		t.Fatalf("accounts = %q, want personal,work", got)
	}
	if directive != ":4" {
		t.Fatalf("directive = %q, want :4", directive)
	}
}

func TestFolderCompletionUsesTheCache(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")
	h.seedFolder("Sent")

	values, directive := h.complete("list", "--folder", "")
	if got := strings.Join(values, ","); got != "Inbox,Sent" {
		t.Fatalf("list folders = %q, want Inbox,Sent", got)
	}
	if directive != ":4" {
		t.Fatalf("directive = %q, want :4", directive)
	}

	values, _ = h.complete("search", "--folder", "")
	if got := strings.Join(values, ","); got != "Inbox,Sent" {
		t.Fatalf("search folders = %q, want Inbox,Sent", got)
	}
}

func TestFolderCompletionIsSilentWithoutCache(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")

	// personal has no cache file: the completion must stay empty and quiet.
	values, directive := h.complete("list", "--account", "personal", "--folder", "")
	if len(values) != 0 || directive != ":4" {
		t.Fatalf("values = %q, directive = %q", values, directive)
	}
	requireAbsent(t, h.stdoutText(), "Inbox")
}

func TestFixedFlagCompletions(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"sync", []string{"list", "--sync", ""}, "auto,never,force"},
		{"field", []string{"search", "--field", ""}, "any,subject,sender,body"},
		{"format", []string{"list", "--format", ""}, "text,json,jsonl"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values, directive := h.complete(tc.args...)
			if got := strings.Join(values, ","); got != tc.want {
				t.Fatalf("values = %q, want %q", got, tc.want)
			}
			if directive != ":4" {
				t.Fatalf("directive = %q, want :4", directive)
			}
		})
	}
}
