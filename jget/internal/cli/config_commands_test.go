package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// jgetSecrets are the values the fixture holds, none of which may be printed.
var jgetSecrets = []string{"ghp-secret-token", "glpat-secret", "confluence-secret", "s3cret"}

const jgetFixture = `
format = "json"
max_tokens = 4000
proxy = "http://reader:s3cret@proxy.example.com:3128"
x_handwritten = "keep"

[github]
token = "ghp-secret-token"

[[code_hosts]]
kind = "gitlab"
url = "https://gitlab.example.com"
token = "glpat-secret"

[[confluence.instances]]
url = "https://wiki.example.com"
name = "wiki"
user = "me"
token = "confluence-secret"
`

// configHome points every jget directory at a fresh temp tree and returns it.
func configHome(t *testing.T) string {
	t.Helper()
	home := inTempHome(t)
	t.Setenv(Tool.Env, "")
	workDir(t)
	return home
}

// settingsPath is where the default scope resolves the config file.
func settingsPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(os.Getenv("XDG_CONFIG_HOME"), Tool.Dir, Tool.File)
}

// stubGit answers the secret-permission check without a repository: allowed means
// no work tree, which git cannot publish.
func stubGit(t *testing.T, allowed bool) {
	t.Helper()
	previous := libconfig.IgnoreState
	state := libconfig.GitState{}
	if !allowed {
		state = libconfig.GitState{InRepo: true}
	}
	libconfig.IgnoreState = func(string, string) libconfig.GitState { return state }
	t.Cleanup(func() { libconfig.IgnoreState = previous })
}

// jget runs one jget invocation and returns its code and streams.
func jget(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Main(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestConfigPrintsDefaultsWithoutAFile(t *testing.T) {
	configHome(t)

	code, out, errOut := jget(t, "config")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if !strings.HasPrefix(out, "path = "+settingsPath(t)+"\n") {
		t.Fatalf("first line of a show is not the path:\n%s", out)
	}
	for _, want := range []string{
		`format = "md" # default`,
		`timeout = "30s" # default`,
		`guard_action = "redact" # default`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Dir(settingsPath(t))); !os.IsNotExist(err) {
		t.Errorf("an inspection created %s", filepath.Dir(settingsPath(t)))
	}
}

func TestConfigMasksEveryCredential(t *testing.T) {
	configHome(t)
	if err := os.MkdirAll(filepath.Dir(settingsPath(t)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(t), []byte(jgetFixture), 0o600); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := jget(t, "config")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	for _, want := range []string{
		`format = "json" # file`,
		`github.token = <masked> # file`,
		`code_hosts[0].kind = "gitlab" # file`,
		`code_hosts[0].token = <masked> # file`,
		`confluence.instances[0].token = <masked> # file`,
		`confluence.instances[0].url = "https://wiki.example.com" # file`,
		`proxy = <masked> # file`,
		`x_handwritten = "keep" # file`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, secret := range append(jgetSecrets, "reader:") {
		if strings.Contains(out, secret) || strings.Contains(errOut, secret) {
			t.Errorf("a credential reached the output: %q", secret)
		}
	}
}

func TestConfigLabelsEnvAndFlagOrigins(t *testing.T) {
	home := configHome(t)
	if err := os.MkdirAll(filepath.Dir(settingsPath(t)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(t), []byte("format = \"json\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JGET_ARCHIVE_DIR", filepath.Join(home, "archive"))

	code, out, errOut := jget(t, "--color=never", "config")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	for _, want := range []string{
		`format = "json" # file`,
		`archive_dir = "` + filepath.Join(home, "archive") + `" # env`,
		`color = "never" # flag`,
		`timeout = "30s" # default`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestConfigSetWritesATokenAndMasksIt(t *testing.T) {
	configHome(t)
	stubGit(t, true)

	const token = "ghp-set-through-config"
	if code, _, errOut := jget(t, "config", "set", "github.token="+token); code != int(errs.OK) {
		t.Fatalf("set code = %d, stderr = %s", code, errOut)
	}
	body, err := os.ReadFile(settingsPath(t))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(body), token) {
		t.Fatalf("the token did not reach the file:\n%s", body)
	}

	code, out, errOut := jget(t, "config")
	if code != int(errs.OK) {
		t.Fatalf("show code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "github.token = <masked> # file") {
		t.Fatalf("the token is not masked:\n%s", out)
	}
	if strings.Contains(out, token) || strings.Contains(errOut, token) {
		t.Error("a credential reached the output")
	}
}

func TestConfigRefusesToWriteATokenToAPublishedFile(t *testing.T) {
	configHome(t)
	stubGit(t, false)

	code, out, errOut := jget(t, "config", "set", "github.token=ghp-published")
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (stderr %s)", code, errs.Config, errOut)
	}
	if !strings.Contains(errOut, "github.token") || !strings.Contains(errOut, "GITHUB_TOKEN") {
		t.Fatalf("the refusal must name the key and the variable:\n%s", errOut)
	}
	if strings.Contains(out+errOut, "ghp-published") {
		t.Error("a refused credential reached the output")
	}
}

func TestConfigSetAndUnsetKeepAnUnknownKey(t *testing.T) {
	configHome(t)
	if err := os.MkdirAll(filepath.Dir(settingsPath(t)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(t), []byte(jgetFixture), 0o600); err != nil {
		t.Fatal(err)
	}

	if code, _, errOut := jget(t, "config", "set", "format=md"); code != int(errs.OK) {
		t.Fatalf("set code = %d, stderr = %s", code, errOut)
	}
	if code, _, errOut := jget(t, "config", "unset", "guard_bypass"); code != int(errs.OK) {
		t.Fatalf("unset code = %d, stderr = %s", code, errOut)
	}
	body, err := os.ReadFile(settingsPath(t))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(body), `x_handwritten = 'keep'`) {
		t.Errorf("the unknown key did not survive:\n%s", body)
	}

	code, out, errOut := jget(t, "config")
	if code != int(errs.OK) {
		t.Fatalf("show code = %d, stderr = %s", code, errOut)
	}
	for _, want := range []string{`format = "md" # file`, `x_handwritten = "keep" # file`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestConfigScopes(t *testing.T) {
	home := configHome(t)
	local := filepath.Join(".", Tool.Project, Tool.File)
	global := filepath.Join(home, "config", Tool.Dir, Tool.File)

	if code, _, errOut := jget(t, "config", "set", "--local", "focus=local"); code != int(errs.OK) {
		t.Fatalf("local set code = %d, stderr = %s", code, errOut)
	}
	body, err := os.ReadFile(local)
	if err != nil {
		t.Fatalf("read local config: %v", err)
	}
	if !strings.Contains(string(body), "focus = 'local'") {
		t.Errorf("the local file does not hold the value:\n%s", body)
	}

	code, out, errOut := jget(t, "config", "path", "--local")
	if code != int(errs.OK) {
		t.Fatalf("path code = %d, stderr = %s", code, errOut)
	}
	if strings.TrimSpace(out) != local {
		t.Errorf("path --local = %q, want %q", out, local)
	}

	if code, _, errOut := jget(t, "config", "set", "--global", "focus=global"); code != int(errs.OK) {
		t.Fatalf("global set code = %d, stderr = %s", code, errOut)
	}
	globalBody, err := os.ReadFile(global)
	if err != nil {
		t.Fatalf("read global config: %v", err)
	}
	if !strings.Contains(string(globalBody), "focus = 'global'") {
		t.Errorf("the global file does not hold the value:\n%s", globalBody)
	}
	kept, err := os.ReadFile(local)
	if err != nil {
		t.Fatalf("read local config: %v", err)
	}
	if !strings.Contains(string(kept), "focus = 'local'") {
		t.Errorf("the global write touched the local file:\n%s", kept)
	}

	code, out, errOut = jget(t, "config", "--local")
	if code != int(errs.OK) {
		t.Fatalf("local show code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, `focus = "local" # file`) {
		t.Errorf("the local show misses the local value:\n%s", out)
	}

	code, _, errOut = jget(t, "config", "set", "--local", "--global", "focus=none")
	if code != int(liberrs.Usage) {
		t.Fatalf("conflict code = %d, want %d (stderr %s)", code, liberrs.Usage, errOut)
	}
	if !strings.Contains(errOut, "--global and --local cannot be combined") {
		t.Errorf("the conflict is not named:\n%s", errOut)
	}
}

// subcommand reports the named child of cmd, nil when it is absent.
func subcommand(cmd *cobra.Command, name string) *cobra.Command {
	for _, child := range cmd.Commands() {
		if child.Name() == name {
			return child
		}
	}
	return nil
}

// jget has no required field, so the wizard would ask nothing.
func TestConfigRegistersEveryActionButInit(t *testing.T) {
	configHome(t)
	root := NewRoot(&bytes.Buffer{}, &bytes.Buffer{})

	configCmd := subcommand(root, "config")
	if configCmd == nil {
		t.Fatal("config is not registered")
	}
	for _, name := range []string{"show", "path", "set", "unset", "edit"} {
		if subcommand(configCmd, name) == nil {
			t.Errorf("config %s is missing", name)
		}
	}
	if subcommand(configCmd, "init") != nil {
		t.Fatal("jget has no required fields, so config init must stay absent")
	}
	if setup := newApp(&bytes.Buffer{}, &bytes.Buffer{}, nil).configAdapter(root).Setup; setup != nil {
		t.Fatal("a Setup makes the shared command register config init")
	}
}

const credentialFixture = `
[github]
token = "ghp-secret-token"

[[code_hosts]]
kind = "gitlab"
url = "https://gitlab.example.com"
token = "glpat-secret"

[[code_hosts]]
kind = "github"
url = "https://github.com"
`

func TestCredentialsListEverySourceAsOptional(t *testing.T) {
	home := configHome(t)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GITLAB_TOKEN", "")
	if err := os.MkdirAll(filepath.Dir(settingsPath(t)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(t), []byte(credentialFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	seedSession(t, home, "work", "example.com")
	loc, err := locate("")
	if err != nil {
		t.Fatal(err)
	}
	creds, err := newApp(&bytes.Buffer{}, &bytes.Buffer{}, nil).credentialInventory(loc)
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	want := []struct{ name, env, account string }{
		{"github.token", "GITHUB_TOKEN", "github"},
		{"code_hosts[0].token", "JGET_GITLAB_TOKEN", "gitlab.example.com"},
		{"code_hosts[1].token", "GITHUB_TOKEN", "github.com"},
		{"session work user", "JGET_LOGIN_WORK_USER", "work"},
		{"session work password", "JGET_LOGIN_WORK_PASSWORD", "work"},
		{"session work cookies", "", "work"},
	}
	if len(creds) != len(want) {
		t.Fatalf("creds = %+v, want %d entries", creds, len(want))
	}
	for i, expected := range want {
		got := creds[i]
		if got.Name != expected.name || got.EnvName != expected.env || got.Account != expected.account {
			t.Errorf("cred %d = %+v, want %s/%s/%s", i, got, expected.name, expected.env, expected.account)
		}
		if got.Required {
			t.Errorf("%s is required, but an anonymous run works", got.Name)
		}
		if !got.Trusted {
			t.Errorf("%s is untrusted, but the environment answers whatever file jget found", got.Name)
		}
		if got.Service != keyringService {
			t.Errorf("%s service = %q, want %q", got.Name, got.Service, keyringService)
		}
	}
	if creds[0].ConfigValue != "ghp-secret-token" || creds[1].ConfigValue != "glpat-secret" {
		t.Error("the file source cannot answer for the token the file holds")
	}
	if creds[5].ConfigValue != "stored" {
		t.Errorf("the cookie jar credential = %+v, want the stored jar reported", creds[5])
	}
}

func TestCredentialsOfAnEmptyHomeAreEmpty(t *testing.T) {
	configHome(t)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GITLAB_TOKEN", "")

	loc, err := locate("")
	if err != nil {
		t.Fatal(err)
	}
	creds, err := newApp(&bytes.Buffer{}, &bytes.Buffer{}, nil).credentialInventory(loc)
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	if len(creds) != 0 {
		t.Fatalf("creds = %+v, want none when nothing is configured", creds)
	}
}

// keyringStubs puts rbw and security stubs first on PATH: a locked stub answers the
// way a sealed agent does, otherwise both miss. No test reaches a vault.
func keyringStubs(t *testing.T, locked bool) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nexit 1\n"
	if locked {
		script = "#!/bin/sh\necho 'rbw unlocked: agent is locked' >&2\nexit 1\n"
	}
	for _, name := range []string{"rbw", "security"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatalf("write %s stub: %v", name, err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// authFixture holds one token per source and no duplicate host, so a status run
// prints no warning beside its payload.
const authFixture = `
[github]
token = "ghp-secret-token"

[[code_hosts]]
kind = "gitlab"
url = "https://gitlab.example.com"
token = "glpat-secret"
`

// writeSettings stores body at the default destination.
func writeSettings(t *testing.T, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(settingsPath(t)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(t), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestAuthStatusNamesASelectedSourceWithoutItsValue covers FR-018: the file source
// answers and no token value reaches either stream.
func TestAuthStatusNamesASelectedSourceWithoutItsValue(t *testing.T) {
	configHome(t)
	keyringStubs(t, false)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GITLAB_TOKEN", "")
	writeSettings(t, authFixture)

	code, stdout, stderr := jget(t, "auth", "status")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	for _, want := range []string{
		"credential: github.token (optional)\n",
		"  file: github.token - selected\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want the payload on stdout only", stderr)
	}
	for _, leak := range jgetSecrets {
		if strings.Contains(stdout+stderr, leak) {
			t.Errorf("output printed the value %q", leak)
		}
	}
}

// Literal code-host selection must not probe or report an automatic keyring.
func TestAuthStatusLiteralDoesNotProbeLockedKeyring(t *testing.T) {
	configHome(t)
	keyringStubs(t, true)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GITLAB_TOKEN", "")
	writeSettings(t, authFixture)

	code, stdout, stderr := jget(t, "auth", "status")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	for _, want := range []string{
		"  file: github.token - selected\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
	if strings.Contains(stdout, "  rbw:") || strings.Contains(stdout, "  security:") {
		t.Error("literal code-host selection reported an automatic keyring")
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want no diagnostic when a source answers", stderr)
	}
	for _, leak := range jgetSecrets {
		if strings.Contains(stdout+stderr, leak) {
			t.Errorf("output printed the value %q", leak)
		}
	}
}

// TestAuthStatusExitsZeroForOptionalCredentials covers the exit rule: every jget
// credential is optional, so one without a source still exits zero.
func TestAuthStatusExitsZeroForOptionalCredentials(t *testing.T) {
	configHome(t)
	keyringStubs(t, false)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GITLAB_TOKEN", "")
	writeSettings(t, "[[code_hosts]]\nkind = \"gitlab\"\nurl = \"https://gitlab.example.com\"\n")

	code, stdout, stderr := jget(t, "auth", "status")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	for _, want := range []string{
		"credential: code_hosts[0].token (optional)\n",
		"  file: code_hosts[0].token - unavailable\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want an optional miss to stay silent", stderr)
	}
}

func TestCredentialInventoryUsesSelectedDocumentTrust(t *testing.T) {
	configHome(t)
	clearGitHubEnv(t)
	global := settingsPath(t)
	if err := os.MkdirAll(filepath.Dir(global), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(global, []byte("[github]\ntoken = \"{{env:GLOBAL_FIXTURE_TOKEN}}\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	local := settingsFixture(t, ".", "[[code_hosts]]\nkind = \"gitlab\"\nurl = \"https://local.example.com\"\ntoken = \"{{keyring:fixture/local}}\"\n", 0o600)
	a := newApp(&bytes.Buffer{}, &bytes.Buffer{}, nil)
	for _, tc := range []struct {
		path, reference string
		trusted         bool
	}{
		{global, "{{env:GLOBAL_FIXTURE_TOKEN}}", true},
		{local, "{{keyring:fixture/local}}", false},
	} {
		creds, err := a.credentialInventory(libconfig.Location{Path: tc.path, Trusted: tc.trusted})
		if err != nil {
			t.Fatal(err)
		}
		if len(creds) != 1 || creds[0].Ref != tc.reference || creds[0].Trusted != tc.trusted {
			t.Fatalf("selected inventory mismatch for %s", tc.path)
		}
	}
	keyringStubs(t, false)
	code, out, diagnostic := jget(t, "auth", "status")
	if code != 0 || !strings.Contains(out, "not applicable (untrusted config)") || strings.Contains(out, "GLOBAL_FIXTURE_TOKEN") {
		t.Fatalf("code = %d, stdout = %s, stderr = %s", code, out, diagnostic)
	}
}

func TestAuthRejectsMalformedReferenceWithoutKeyringFallback(t *testing.T) {
	configHome(t)
	clearGitHubEnv(t)
	marker := filepath.Join(t.TempDir(), "lookups")
	bin := t.TempDir()
	t.Setenv("JGET_TEST_LOOKUP_MARKER", marker)
	for _, name := range []string{"rbw", "security"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho called >> \"$JGET_TEST_LOOKUP_MARKER\"\nprintf synthetic-keyring-answer\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, section := range []string{"github", "code_hosts"} {
		path := filepath.Join(t.TempDir(), "settings.toml")
		if err := os.WriteFile(path, []byte(trustConfig(section, "", "{{nope:synthetic-malformed-secret}}")), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, diagnostic := jget(t, "auth", "status", "--config", path)
		if code != int(errs.Config) || !strings.Contains(diagnostic, ".token: invalid") || strings.Contains(out+diagnostic, "synthetic-malformed-secret") {
			t.Fatalf("%s: code = %d, stdout = %s, stderr = %s", section, code, out, diagnostic)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("keyring fallback occurred: %v", err)
	}
}
