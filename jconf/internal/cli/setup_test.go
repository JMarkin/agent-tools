package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// answer is one scripted line and whether the wizard must read it hidden.
type answer struct {
	text   string
	hidden bool
}

// wizard is a scripted stand-in for libconfig.RunSetup: it walks the fields the
// tool asked, applies defaults and validators the way the shared wizard does, and
// records every label, so no test needs a terminal.
type wizard struct {
	answers []answer
	fields  []libconfig.SetupField
	asked   []string
	calls   int
}

// scriptSetup replaces the shared wizard for one test and returns it for asserts.
func scriptSetup(t *testing.T, answers ...answer) *wizard {
	t.Helper()
	w := &wizard{answers: answers}
	prev := setupRunner
	setupRunner = w.run
	t.Cleanup(func() { setupRunner = prev })
	return w
}

func (w *wizard) run(out io.Writer, path string, fields []libconfig.SetupField, build libconfig.SetupBuild) error {
	w.calls++
	w.fields = fields
	answers := make(map[string]string, len(fields))
	for _, field := range fields {
		value, err := w.answer(field)
		if err != nil {
			return err
		}
		answers[field.Key] = value
	}
	body, notices, err := build(answers)
	if err != nil {
		return err
	}
	if err := libconfig.WriteNew(path, body); err != nil {
		return err
	}
	for _, notice := range notices {
		fmt.Fprintln(out, notice.Message)
	}
	return nil
}

// answer reads one field, retrying once with the retry label when Validate rejects it.
func (w *wizard) answer(field libconfig.SetupField) (string, error) {
	label := field.Label
	for range 2 {
		if len(w.answers) == 0 {
			return "", libconfig.ErrCancelled
		}
		next := w.answers[0]
		w.answers = w.answers[1:]
		w.asked = append(w.asked, label)
		if next.hidden != field.Secret {
			return "", fmt.Errorf("field %q: hidden = %v, want %v", field.Key, next.hidden, field.Secret)
		}
		value := strings.TrimSpace(next.text)
		switch {
		case value == "" && field.Default != "":
			return field.Default, nil
		case value == "":
			return "", libconfig.ErrCancelled
		case field.Validate == nil || field.Validate(value):
			return value, nil
		}
		label = field.RetryLabel
	}
	return "", libconfig.ErrCancelled
}

// emptyHome points the run at a fresh XDG home and returns the file config init
// creates there by default.
func emptyHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	home := filepath.Join(dir, "xdg")
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv(config.EnvPath, "")
	return filepath.Join(home, config.Tool.Dir, config.ProjectFile)
}

// noRepo answers the ignore probe for a plain directory: nothing to publish, so
// the token stays. An unknown git state refuses a secret instead.
func noRepo(t *testing.T) {
	t.Helper()
	prev := libconfig.IgnoreState
	libconfig.IgnoreState = func(_, _ string) libconfig.GitState { return libconfig.GitState{} }
	t.Cleanup(func() { libconfig.IgnoreState = prev })
}

// TestConfigInitWritesTheAnsweredTarget covers the wizard end to end: the historical
// labels, the token hidden, and the file the command that follows reads.
func TestConfigInitWritesTheAnsweredTarget(t *testing.T) {
	path := emptyHome(t)
	noRepo(t)
	url := fakeWiki(t)
	w := scriptSetup(t,
		answer{text: url},
		answer{text: "s3cr3t", hidden: true},
		answer{text: ""},
	)

	code, stdout, stderr := run(t, "config", "init")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want no payload", stdout)
	}
	wantContains(t, "stderr", stderr, "wrote "+path)
	if strings.Contains(stderr, "s3cr3t") {
		t.Fatalf("stderr = %q, want no token", stderr)
	}
	wantContains(t, "prompts", strings.Join(w.asked, ""),
		"Confluence URL: ", "Access token (input hidden): ", "Target name [default]: ")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load written config: %v", err)
	}
	if cfg.Default != "default" {
		t.Fatalf("default = %q, want the empty answer's default", cfg.Default)
	}
	if got := cfg.Targets["default"]; got == nil || got.URL != url || got.Token != "s3cr3t" {
		t.Fatalf("target = %+v, want the answered url and token", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("mode = %o, want 600", mode)
	}
}

// TestConfigInitKeepsTheFlaggedTarget covers --target: the wizard asks two questions.
func TestConfigInitKeepsTheFlaggedTarget(t *testing.T) {
	path := emptyHome(t)
	noRepo(t)
	w := scriptSetup(t, answer{text: fakeWiki(t)}, answer{text: "s3cr3t", hidden: true})

	if code, _, stderr := run(t, "config", "init", "--target", "beta"); code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if len(w.fields) != 2 {
		t.Fatalf("fields = %d, want the name question skipped", len(w.fields))
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load written config: %v", err)
	}
	if cfg.Targets["beta"] == nil || cfg.Default != "beta" {
		t.Fatalf("config = %+v, want the flagged target active", cfg)
	}
}

// TestConfigInitRetriesWithTheHistoricalLabels covers the retry prompts.
func TestConfigInitRetriesWithTheHistoricalLabels(t *testing.T) {
	emptyHome(t)
	noRepo(t)
	w := scriptSetup(t,
		answer{text: "ftp://nope"},
		answer{text: fakeWiki(t)},
		answer{text: "s3cr3t", hidden: true},
		answer{text: "bad name"},
		answer{text: "prod"},
	)

	if code, _, stderr := run(t, "config", "init"); code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "prompts", strings.Join(w.asked, ""),
		"URL must be http(s) with a host: ", "Name must match [A-Za-z0-9_.-]: ")
}

// TestConfigInitDropsATokenGitWouldPublish covers the unsafe destination: the file
// stays, the token does not, and the error says where the token goes instead.
func TestConfigInitDropsATokenGitWouldPublish(t *testing.T) {
	path := emptyHome(t)
	prev := libconfig.IgnoreState
	libconfig.IgnoreState = func(_, _ string) libconfig.GitState { return libconfig.GitState{InRepo: true} }
	t.Cleanup(func() { libconfig.IgnoreState = prev })
	scriptSetup(t, answer{text: fakeWiki(t)}, answer{text: "s3cr3t", hidden: true}, answer{text: "work"})

	code, _, stderr := run(t, "config", "init")
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Config, stderr)
	}
	wantContains(t, "stderr", stderr,
		"token not written: "+path+" is not git-ignored", "config written without a token",
		config.TokenEnv("work"), config.EnvPath)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}
	if strings.Contains(string(body), "s3cr3t") {
		t.Fatalf("config = %q, want the token dropped", body)
	}
}

// TestConfigInitCancelledWritesNothing covers an abandoned prompt, with or without
// a terminal: nothing prompts outside the wizard, so nothing is created.
func TestConfigInitCancelledWritesNothing(t *testing.T) {
	path := emptyHome(t)
	scriptSetup(t, answer{text: ""})

	code, _, stderr := run(t, "config", "init")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantContains(t, "stderr", stderr, "setup canceled")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("config init wrote %s after a cancellation: %v", path, err)
	}
}

// TestSetupFieldsKeepTheHistoricalQuestions pins the labels and validators the tool
// owned before the wizard moved into the adapter.
func TestSetupFieldsKeepTheHistoricalQuestions(t *testing.T) {
	fields := setupFields("")
	if len(fields) != 3 {
		t.Fatalf("fields = %d, want url, token and name", len(fields))
	}
	want := []struct{ key, label, retry, def string }{
		{"url", "Confluence URL: ", "URL must be http(s) with a host: ", ""},
		{"token", "Access token (input hidden): ", "", ""},
		{"name", "Target name [default]: ", "Name must match [A-Za-z0-9_.-]: ", "default"},
	}
	for i, field := range fields {
		got := want[i]
		if field.Key != got.key || field.Label != got.label || field.RetryLabel != got.retry || field.Default != got.def {
			t.Fatalf("field %d = %+v, want %+v", i, field, got)
		}
	}
	if !fields[1].Secret || fields[0].Secret || fields[2].Secret {
		t.Fatal("only the token is read hidden")
	}
	for _, tc := range []struct {
		value string
		ok    bool
	}{{"https://wiki.example.com", true}, {"http://w", true}, {"ftp://w", false}, {"", false}} {
		if got := fields[0].Validate(tc.value); got != tc.ok {
			t.Fatalf("url validate(%q) = %v, want %v", tc.value, got, tc.ok)
		}
	}
	for _, tc := range []struct {
		value string
		ok    bool
	}{{"prod-eu", true}, {"a.b_c", true}, {"bad name", false}} {
		if got := fields[2].Validate(tc.value); got != tc.ok {
			t.Fatalf("name validate(%q) = %v, want %v", tc.value, got, tc.ok)
		}
	}
	if got := setupFields("beta"); len(got) != 2 {
		t.Fatalf("fields = %d with --target, want the name question skipped", len(got))
	}
}
