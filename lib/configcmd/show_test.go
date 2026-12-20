package configcmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

const (
	toolName      = "tool"
	toolConfigEnv = "TOOL_CONFIG"
	configFile    = "config.toml"
)

// runTool executes one command line against a freshly built tree: cobra keeps
// flag values between executions of the same command object.
func runTool(t *testing.T, a Adapter, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := &cobra.Command{Use: "tool", SilenceErrors: true, SilenceUsage: true}
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.PersistentFlags().String("config", "", "config file")
	Add(root, a)
	root.SetArgs(args)
	err = root.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

// newAdapter is a tool whose config lives in a temporary XDG home and whose
// project directory is a temporary placeholder, so no test writes to the repo.
func newAdapter(t *testing.T, effective func(config.Location) ([]Entry, error)) Adapter {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(toolConfigEnv, "")
	return Adapter{
		Tool: config.Tool{
			Project: filepath.Join(t.TempDir(), "."+toolName),
			Dir:     toolName,
			File:    configFile,
			Env:     toolConfigEnv,
		},
		ExplicitPath: func(cmd *cobra.Command) string {
			path, _ := cmd.Flags().GetString("config")
			return path
		},
		Effective: effective,
	}
}

// userPath is the user-level destination of the adapter under test.
func userPath(t *testing.T, a Adapter) string {
	t.Helper()
	return filepath.Join(os.Getenv("XDG_CONFIG_HOME"), a.Tool.Dir, a.Tool.File)
}

// projectPath is the project-level destination of the adapter under test.
func projectPath(a Adapter) string {
	return filepath.Join(a.Tool.Project, a.Tool.File)
}

// writeFile creates the file and its parent directory.
func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readDoc reads the file as a document, for round-trip assertions.
func readDoc(t *testing.T, path string) map[string]any {
	t.Helper()
	doc, err := config.ReadDocument(path)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestShowPrintsPathThenSettingsSortedWithOrigins(t *testing.T) {
	a := newAdapter(t, func(config.Location) ([]Entry, error) {
		return []Entry{
			{Key: "zeta", Value: int64(3), Origin: "flag"},
			{Key: "targets", Origin: "file", Value: map[string]any{
				"work": map[string]any{"timeout": "30s", "max_download": int64(5)},
			}},
			{Key: "code_hosts", Value: []any{map[string]any{"host": "gitlab"}, "gitea"}, Origin: "env"},
			{Key: "alpha", Value: "work", Origin: "default"},
			{Key: "empty_array", Value: []any{}, Origin: "default"},
			{Key: "empty_table", Value: map[string]any{}, Origin: "default"},
			{Key: "opaque", Value: struct{ A int }{A: 1}, Origin: "default"},
		}, nil
	})
	want := strings.Join([]string{
		"path = " + userPath(t, a),
		`alpha = "work" # default`,
		`code_hosts[0].host = "gitlab" # env`,
		`code_hosts[1] = "gitea" # env`,
		`empty_array = [] # default`,
		`empty_table = {} # default`,
		`opaque = {1} # default`,
		`targets.work.max_download = 5 # file`,
		`targets.work.timeout = "30s" # file`,
		`zeta = 3 # flag`,
		"",
	}, "\n")

	for _, args := range [][]string{{"config"}, {"config", "show"}} {
		stdout, stderr, err := runTool(t, a, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if stdout != want {
			t.Errorf("%v stdout =\n%s\nwant\n%s", args, stdout, want)
		}
		if stderr != "" {
			t.Errorf("%v stderr = %q, want nothing", args, stderr)
		}
	}
}

func TestShowMasksEveryCredentialShape(t *testing.T) {
	a := newAdapter(t, func(config.Location) ([]Entry, error) {
		return []Entry{
			{Key: "targets.work.token", Value: "adapterPredicateValue", Origin: "file"},
			{Key: "db.password", Value: "patternMatchValue", Origin: "file"},
			{Key: "endpoint", Value: "https://bob:hunter2@example.com/x", Origin: "default"},
			{Key: "public", Value: "https://example.com/x", Origin: "env"},
			{Key: "api_key", Value: "credentialLikeValue", Origin: "flag"},
			{Key: "sql", Value: "postgres://db/app?ssl%70assword=canary", Origin: "file"},
		}, nil
	})
	a.SecretKey = func(key string) (string, bool) {
		return "TOOL_WORK_TOKEN", key == "targets.work.token"
	}

	stdout, _, err := runTool(t, a, "config")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"path = " + userPath(t, a),
		`api_key = <masked> # flag`,
		`db.password = <masked> # file`,
		`endpoint = <masked> # default`,
		`public = "https://example.com/x" # env`,
		`sql = <masked> # file`,
		`targets.work.token = <masked> # file`,
		"",
	}, "\n")
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}
	for _, fragment := range []string{"adapterPredicateValue", "patternMatchValue", "credentialLikeValue", "hunter2", "bob:"} {
		if strings.Contains(stdout, fragment) {
			t.Errorf("%q survived masking in\n%s", fragment, stdout)
		}
	}
}

func TestShowMasksADatabasePasswordWithoutAnAdapterPredicate(t *testing.T) {
	a := newAdapter(t, func(config.Location) ([]Entry, error) {
		return []Entry{{Key: "db.password", Value: "hunter2", Origin: "file"}}, nil
	})

	stdout, _, err := runTool(t, a, "config")
	if err != nil {
		t.Fatal(err)
	}
	if want := "db.password = <masked> # file\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout =\n%s\nwant the line %q", stdout, want)
	}
	if strings.Contains(stdout, "hunter2") {
		t.Errorf("the value survived masking in\n%s", stdout)
	}
}

func TestPathPrintsOnlyThePath(t *testing.T) {
	a := newAdapter(t, nil)

	stdout, stderr, err := runTool(t, a, "config", "path")
	if err != nil {
		t.Fatal(err)
	}
	if want := userPath(t, a) + "\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want nothing", stderr)
	}
	if _, err := os.Stat(userPath(t, a)); !errors.Is(err, os.ErrNotExist) {
		t.Error("config path must not create the file")
	}
}

func TestShowReturnsTheAdapterErrorUnchanged(t *testing.T) {
	sentinel := errors.New("loader failed")
	a := newAdapter(t, func(config.Location) ([]Entry, error) { return nil, sentinel })

	stdout, _, err := runTool(t, a, "config")
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want the adapter error unchanged", err)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing before the failure", stdout)
	}
}

// Credential keys stay masked even when their values name a source.
func TestShowMasksAReferenceForCredentialKeys(t *testing.T) {
	a := newAdapter(t, func(config.Location) ([]Entry, error) {
		return []Entry{{
			Key: "targets.work.token", Origin: "file",
			Value: "", Ref: "{{vault:kv/work#token}}",
		}}, nil
	})
	a.SecretKey = func(string) (string, bool) { return "TOOL_WORK_TOKEN", true }

	stdout, _, err := runTool(t, a, "config")
	if err != nil {
		t.Fatal(err)
	}
	want := "targets.work.token = <masked> # file\n"
	if !strings.HasPrefix(stdout, "path = ") {
		t.Fatalf("stdout =\n%s", stdout)
	}
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout =\n%s\nwant the line\n%s", stdout, want)
	}
	if strings.Contains(stdout, "{{vault:") {
		t.Errorf("a credential reference survived masking:\n%s", stdout)
	}
}

// TestShowKeepsMaskingAResolvedCredential guards the privacy contract: only the
// reference prints, never what it read.
func TestShowKeepsMaskingAResolvedCredential(t *testing.T) {
	a := newAdapter(t, func(config.Location) ([]Entry, error) {
		return []Entry{{Key: "db.password", Value: "hunter2", Origin: "file"}}, nil
	})
	stdout, _, err := runTool(t, a, "config")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, "db.password = <masked> # file") {
		t.Errorf("stdout =\n%s", stdout)
	}
	if strings.Contains(stdout, "hunter2") {
		t.Errorf("the credential survived:\n%s", stdout)
	}
}

// TestShowReportsAReferenceWithoutAnAdapterField covers T014: a reference is
// recognized from the value itself, so no tool repeats the grammar.
func TestShowReportsAReferenceWithoutAnAdapterField(t *testing.T) {
	a := newAdapter(t, func(config.Location) ([]Entry, error) {
		return []Entry{
			{Key: "connections.prod.url", Value: "{{env:JMBD_PASSWORD}}", Origin: "file"},
			{Key: "connections.dev.url", Value: "sqlite:///tmp/app.db", Origin: "file"},
		}, nil
	})
	a.SecretKey = func(string) (string, bool) { return "", false }

	stdout, _, err := runTool(t, a, "config")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`connections.dev.url = "sqlite:///tmp/app.db" # file`,
		`connections.prod.url = "{{env:JMBD_PASSWORD}}" # file`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout =\n%s\nmissing %s", stdout, want)
		}
	}
}

func TestShowMasksMalformedAndEscapedReferences(t *testing.T) {
	values := []string{
		"secret{{tail", "secret{{env:NAME}}", "{{env:NAME}}secret", "{{env:NAME",
		"{{nope:secret}}", "{{secret}}", "{{env: }}", "{{keyring:service}}",
		"{{keyring.dev:service/account}}", "{{vault.:kv/team#token}}", "{{vault:kv/team}}",
		"{{env:A}}{{env:B}}", "{{env:{{env:B}}}}", "{{{env:NAME}}",
	}
	for _, value := range values {
		t.Run(value, func(t *testing.T) {
			a := newAdapter(t, func(config.Location) ([]Entry, error) {
				return []Entry{
					{Key: "db.password", Value: value, Origin: "file"},
					{Key: "api_token", Value: value, Ref: value, Origin: "file"},
					{Key: "endpoint", Value: "https://bob:synthetic@example.test", Ref: value, Origin: "file"},
				}, nil
			})
			stdout, stderr, err := runTool(t, a, "config", "show")
			if err != nil {
				t.Fatal(err)
			}
			want := "path = " + userPath(t, a) + "\n" +
				"api_token = <masked> # file\n" +
				"db.password = <masked> # file\n" +
				"endpoint = <masked> # file\n"
			if stdout != want || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q; want %q, empty stderr", stdout, stderr, want)
			}
		})
	}
}

func TestShowRetainsValidReferenceText(t *testing.T) {
	for _, value := range []string{
		"{{env:NAME}}", "{{ env: NAME }}", "{{keyring:service/account/nested}}",
		"{{vault:kv/team#token}}", "{{vault.dev:kv/team#token}}",
	} {
		t.Run(value, func(t *testing.T) {
			a := newAdapter(t, func(config.Location) ([]Entry, error) {
				return []Entry{
					{Key: "db.password", Value: value, Origin: "file"},
					{Key: "public", Value: "synthetic-resolved-secret", Ref: value, Origin: "file"},
					{Key: "location", Value: value, Origin: "file"},
				}, nil
			})
			stdout, stderr, err := runTool(t, a, "config", "show")
			if err != nil {
				t.Fatal(err)
			}
			want := "path = " + userPath(t, a) + "\n" +
				"db.password = <masked> # file\n" +
				"location = \"" + value + "\" # file\n" +
				"public = \"" + value + "\" # file\n"
			if stdout != want || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q; want %q, empty stderr", stdout, stderr, want)
			}
		})
	}
}
