package cli

import (
	"strings"
	"testing"
)

func TestGitRouteCLI(t *testing.T) {
	clearTokenEnv(t)
	for raw, want := range map[string]string{
		"https://github.com/acme/widgets":          "git",
		"https://gist.github.com/user/abc123":      "git",
		"https://github.com/acme/widgets/issues/1": "local",
		"https://example.org/doc":                  "web",
	} {
		code, out, diag := runCLI(t, "fetch", "--route-only", "--", raw)
		if code != 0 || strings.TrimSpace(out) != want {
			t.Errorf("%s: exit %d: %s %s", raw, code, out, diag)
		}
	}
	for _, args := range [][]string{{"--git-only", "--", "https://example.org/doc"}, {"--git-only", "--", "./file"}, {"--path", "README.md", "https://github.com/acme/widgets"}} {
		code, out, diag := runCLI(t, append([]string{"fetch"}, args...)...)
		if code == 0 {
			t.Errorf("%v: %s %s", args, out, diag)
		}
	}
}
