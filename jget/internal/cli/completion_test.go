package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestCompletionScript(t *testing.T) {
	code, stdout, stderr := runCLI(t, "completion", "bash")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	if !strings.Contains(stdout, "__complete") {
		t.Fatalf("script never calls __complete: %q", stdout)
	}
}

func TestFormatFlagCompletion(t *testing.T) {
	inTempHome(t)
	var out, errOut bytes.Buffer
	root := NewRoot(&out, &errOut)
	fn, ok := root.GetFlagCompletionFunc("format")
	if !ok {
		t.Fatal("--format has no completion function")
	}
	got, directive := fn(root, nil, "")
	if directive != cobra.ShellCompDirectiveNoFileComp {
		t.Fatalf("directive = %v, want NoFileComp", directive)
	}
	if joined := strings.Join(got, ","); joined != "md,json,jsonl" {
		t.Fatalf("completions = %q, want md,json,jsonl", joined)
	}
}

// A broken config must not silence Tab: the shell script hides the stderr.
func TestCompletionSurvivesBrokenConfig(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_MAX_STALE", "nonsense")
	code, stdout, stderr := runCLI(t, cobra.ShellCompRequestCmd, "--format", "")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	if joined := strings.Join(strings.Fields(stdout), " "); joined != "md json jsonl :4" {
		t.Fatalf("completion = %q, want the three formats and :4", joined)
	}
}
