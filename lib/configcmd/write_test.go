package configcmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// denyGit makes every destination read as a repository that ignores nothing.
func denyGit(t *testing.T) {
	t.Helper()
	swapGit(t, config.GitState{InRepo: true})
}

// allowGit makes every destination read as an ignored file inside a repository.
func allowGit(t *testing.T) {
	t.Helper()
	swapGit(t, config.GitState{InRepo: true, Ignored: true})
}

func swapGit(t *testing.T, state config.GitState) {
	t.Helper()
	previous := config.IgnoreState
	config.IgnoreState = func(string, string) config.GitState { return state }
	t.Cleanup(func() { config.IgnoreState = previous })
}

// tokenAdapter classifies one key as a credential and leaves the rest unknown.
func tokenAdapter(t *testing.T) Adapter {
	t.Helper()
	a := newAdapter(t, nil)
	a.SecretKey = func(key string) (string, bool) {
		return "TOOL_WORK_TOKEN", key == "targets.work.token"
	}
	return a
}

func TestSetCreatesThenReplacesTheUserFile(t *testing.T) {
	a := newAdapter(t, nil)
	path := userPath(t, a)

	stdout, stderr, err := runTool(t, a, "config", "set", "default=work")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "" || stderr != "" {
		t.Errorf("set printed %q / %q, want nothing on success", stdout, stderr)
	}
	if got := readDoc(t, path)["default"]; got != "work" {
		t.Errorf("default = %v, want work", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("file mode = %o, want 600", got)
	}

	if _, _, err := runTool(t, a, "config", "set", "default=other"); err != nil {
		t.Fatal(err)
	}
	if got := readDoc(t, path)["default"]; got != "other" {
		t.Errorf("default = %v, want the replacement", got)
	}
}

func TestWriteUsesEffectiveArrayIndex(t *testing.T) {
	a := newAdapter(t, nil)
	path := userPath(t, a)
	writeFile(t, path, "import=['base.toml']\n[[hosts]]\nname='local'")
	writeFile(t, filepath.Join(filepath.Dir(path), "base.toml"), "[[hosts]]\nname='imported'")
	for _, args := range [][]string{{"set", "hosts[0].name=wrong"}, {"unset", "hosts[0].name"}} {
		if _, _, err := runTool(t, a, append([]string{"config"}, args...)...); err == nil {
			t.Fatal("modified imported index")
		}
	}
	if _, _, err := runTool(t, a, "config", "set", "hosts[1].name=new"); err != nil {
		t.Fatal(err)
	}
	local := func() map[string]any { return readDoc(t, path)["hosts"].([]any)[0].(map[string]any) }
	if local()["name"] != "new" {
		t.Fatal("wrong local index")
	}
	if _, _, err := runTool(t, a, "config", "unset", "hosts[1].name"); err != nil {
		t.Fatal(err)
	}
	if _, ok := local()["name"]; ok {
		t.Fatal("local value survived unset")
	}
}

func TestSetRejectsImportConflictBeforeWriting(t *testing.T) {
	a := newAdapter(t, nil)
	path := userPath(t, a)
	writeFile(t, path, "import=['base.toml']")
	writeFile(t, filepath.Join(filepath.Dir(path), "base.toml"), "timeout=42")
	if _, _, err := runTool(t, a, "config", "set", "timeout=slow"); err == nil {
		t.Fatal("accepted conflicting override")
	}
	if _, ok := readDoc(t, path)["timeout"]; ok {
		t.Fatal("invalid override persisted")
	}
}

func TestSetAndUnsetKeepKeysTheToolDoesNotKnow(t *testing.T) {
	a := newAdapter(t, nil)
	path := userPath(t, a)
	writeFile(t, path, "default = \"work\"\nhandwritten = 42\n")

	if _, _, err := runTool(t, a, "config", "set", "default=other"); err != nil {
		t.Fatal(err)
	}
	doc := readDoc(t, path)
	if doc["default"] != "other" {
		t.Errorf("default = %v, want other", doc["default"])
	}
	if doc["handwritten"] != int64(42) {
		t.Errorf("handwritten = %v, want the unknown key kept", doc["handwritten"])
	}

	stdout, stderr, err := runTool(t, a, "config", "unset", "default")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "" || stderr != "" {
		t.Errorf("unset printed %q / %q, want nothing on success", stdout, stderr)
	}
	doc = readDoc(t, path)
	if _, found := doc["default"]; found {
		t.Error("default survived unset")
	}
	if doc["handwritten"] != int64(42) {
		t.Errorf("handwritten = %v, want it kept", doc["handwritten"])
	}
}

func TestUnsetKeepsTheParentTable(t *testing.T) {
	a := newAdapter(t, nil)
	path := userPath(t, a)
	writeFile(t, path, "targets.work.token = \"abc\"\ntargets.work.url = \"u\"\n")

	if _, _, err := runTool(t, a, "config", "unset", "targets.work.token"); err != nil {
		t.Fatal(err)
	}
	targets, ok := readDoc(t, path)["targets"].(map[string]any)
	if !ok {
		t.Fatal("the parent table went away with its last key")
	}
	work, ok := targets["work"].(map[string]any)
	if !ok {
		t.Fatal("the nested table went away with one key")
	}
	if work["url"] != "u" {
		t.Errorf("url = %v, want the sibling kept", work["url"])
	}
}

func TestSetRefusesTheWholeBatch(t *testing.T) {
	cases := []struct {
		name string
		doc  string
		args []string
	}{
		{name: "missing value", args: []string{"good=1", "bad"}},
		{name: "empty key", args: []string{"good=1", "=x"}},
		{name: "empty argument", args: []string{"good=1", ""}},
		{name: "traversal through a scalar", doc: "scalar = 1\n", args: []string{"good=1", "scalar.x=1"}},
		{name: "array index out of range", doc: "items = [1]\n", args: []string{"good=1", "items[3]=1"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			a := newAdapter(t, nil)
			path := userPath(t, a)
			if test.doc != "" {
				writeFile(t, path, test.doc)
			}

			args := append([]string{"config", "set"}, test.args...)
			_, _, err := runTool(t, a, args...)
			if err == nil {
				t.Fatal("a refused assignment must report an error")
			}
			if code := errs.CodeOf(err); code != errs.Usage {
				t.Errorf("code = %v, want Usage: %v", code, err)
			}
			body, readErr := os.ReadFile(path)
			switch {
			case test.doc == "" && !errors.Is(readErr, os.ErrNotExist):
				t.Fatalf("a refused batch created %s", path)
			case test.doc != "" && string(body) != test.doc:
				t.Errorf("content = %q, want the previous document %q", body, test.doc)
			}
		})
	}
}

func TestSetRefusesACredentialInAPublishableFile(t *testing.T) {
	denyGit(t)
	a := tokenAdapter(t)
	path := userPath(t, a)

	_, _, err := runTool(t, a, "config", "set", "default=work", "targets.work.token=abc")
	if err == nil {
		t.Fatal("a credential in a published file must be refused")
	}
	if code := errs.CodeOf(err); code != errs.Config {
		t.Errorf("code = %v, want Config: %v", code, err)
	}
	for _, want := range []string{"targets.work.token", "$TOOL_WORK_TOKEN"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q must mention %s", err, want)
		}
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Error("the refused batch wrote the file anyway")
	}

	// A key the adapter does not classify is still caught by the name pattern.
	_, _, err = runTool(t, a, "config", "set", "db.password=hunter2")
	if err == nil {
		t.Fatal("an unclassified password key must be refused too")
	}
	if !strings.Contains(err.Error(), "db.password") {
		t.Errorf("error %q must name db.password", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Error("the refused write created the file anyway")
	}
}

func TestSetWritesACredentialWhenGitIgnoresIt(t *testing.T) {
	allowGit(t)
	a := tokenAdapter(t)
	path := userPath(t, a)

	if _, _, err := runTool(t, a, "config", "set", "targets.work.token=abc"); err != nil {
		t.Fatalf("an ignored destination must accept the write: %v", err)
	}
	targets, ok := readDoc(t, path)["targets"].(map[string]any)
	if !ok {
		t.Fatal("targets table missing")
	}
	work, ok := targets["work"].(map[string]any)
	if !ok {
		t.Fatal("targets.work table missing")
	}
	if work["token"] != "abc" {
		t.Errorf("token = %v, want the written value", work["token"])
	}
}

func TestUnsetOfAnAbsentKeyIsANoticeOnly(t *testing.T) {
	t.Run("existing file", func(t *testing.T) {
		a := newAdapter(t, nil)
		path := userPath(t, a)
		body := "default = \"work\"\n"
		writeFile(t, path, body)

		stdout, stderr, err := runTool(t, a, "config", "unset", "missing")
		if err != nil {
			t.Fatalf("an absent key must exit zero: %v", err)
		}
		if stdout != "" {
			t.Errorf("stdout = %q, want nothing", stdout)
		}
		if !strings.Contains(stderr, "missing") || !strings.Contains(stderr, path) {
			t.Errorf("stderr = %q, want a notice naming the key and the file", stderr)
		}
		got, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(got) != body {
			t.Errorf("content = %q, want the file untouched", got)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		a := newAdapter(t, nil)

		_, stderr, err := runTool(t, a, "config", "unset", "default")
		if err != nil {
			t.Fatalf("a missing file must exit zero: %v", err)
		}
		if stderr == "" {
			t.Error("an absent key must leave a notice on stderr")
		}
		if _, statErr := os.Stat(userPath(t, a)); !errors.Is(statErr, os.ErrNotExist) {
			t.Error("unset of an absent key created the file")
		}
	})
}

func TestUnparsableFileIsRefusedUntouched(t *testing.T) {
	for _, args := range [][]string{
		{"config", "set", "k=v"},
		{"config", "unset", "k"},
	} {
		a := newAdapter(t, nil)
		path := userPath(t, a)
		body := "broken = [\n"
		writeFile(t, path, body)

		_, _, err := runTool(t, a, args...)
		if code := errs.CodeOf(err); code != errs.Config {
			t.Errorf("%v: code = %v, want Config: %v", args, code, err)
		}
		got, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(got) != body {
			t.Errorf("%v: content = %q, want the unparsable file untouched", args, got)
		}
	}
}

func TestSetReportsAManagedDestination(t *testing.T) {
	a := newAdapter(t, nil)
	path := userPath(t, a)
	target := filepath.Join(t.TempDir(), "managed.toml")
	body := "managed = \"yes\"\n"
	writeFile(t, target, body)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	_, _, err := runTool(t, a, "config", "set", "k=v")
	if err == nil {
		t.Fatal("a symlink destination must be refused")
	}
	if code := errs.CodeOf(err); code != errs.Config {
		t.Errorf("code = %v, want Config: %v", code, err)
	}
	for _, want := range []string{path, "--config", "--local"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q must mention %s", err, want)
		}
	}
	got, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != body {
		t.Errorf("managed file = %q, want it untouched", got)
	}
}

func TestManagedDestinationMapsReadOnlyFailures(t *testing.T) {
	readOnly := []error{
		&os.PathError{Op: "open", Path: "/ro/config.toml", Err: syscall.EROFS},
		&os.PathError{Op: "open", Path: "/ro/config.toml", Err: syscall.EPERM},
	}
	for _, failure := range readOnly {
		got := managedDestination("/ro/config.toml", failure)
		if code := errs.CodeOf(got); code != errs.Config {
			t.Errorf("%v: code = %v, want Config", failure, code)
		}
		var typed *errs.Error
		if !errors.As(got, &typed) {
			t.Fatalf("%v: error = %T, want a typed error", failure, got)
		}
		for _, want := range []string{"--config", "--local"} {
			if !strings.Contains(typed.Hint, want) {
				t.Errorf("%v: hint %q must mention %s", failure, typed.Hint, want)
			}
		}
	}

	other := errors.New("disk on fire")
	if got := managedDestination("/ro/config.toml", other); !errors.Is(got, other) {
		t.Errorf("an unrelated failure must pass through, got %v", got)
	}
}

func TestScopeChoosesTheWriteDestination(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want func(t *testing.T, a Adapter) string
	}{
		{name: "default", want: userPath},
		{name: "global", args: []string{"--global"}, want: userPath},
		{name: "local", args: []string{"--local"}, want: func(_ *testing.T, a Adapter) string { return projectPath(a) }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			a := newAdapter(t, nil)
			args := append([]string{"config", "set"}, test.args...)
			args = append(args, "default=work")

			if _, _, err := runTool(t, a, args...); err != nil {
				t.Fatal(err)
			}
			if got := readDoc(t, test.want(t, a))["default"]; got != "work" {
				t.Errorf("default = %v, want the value at the requested destination", got)
			}
			if test.name == "local" {
				if _, err := os.Stat(userPath(t, a)); !errors.Is(err, os.ErrNotExist) {
					t.Error("a local write must leave the user file alone")
				}
			}
		})
	}
}

func TestConfigFlagChoosesTheWriteDestination(t *testing.T) {
	a := newAdapter(t, nil)
	named := filepath.Join(t.TempDir(), "named.toml")

	if _, _, err := runTool(t, a, "config", "set", "--config", named, "default=work"); err != nil {
		t.Fatal(err)
	}
	if got := readDoc(t, named)["default"]; got != "work" {
		t.Errorf("default = %v, want the value at --config", got)
	}
	if _, err := os.Stat(userPath(t, a)); !errors.Is(err, os.ErrNotExist) {
		t.Error("--config must not write the user file")
	}
}

func TestScopeConflictsTouchNothing(t *testing.T) {
	cases := []struct {
		name  string
		flags []string
		named bool // the conflict comes from --config, else from the tool variable
	}{
		{name: "both flags", flags: []string{"--global", "--local"}},
		{name: "global with the config flag", flags: []string{"--global"}, named: true},
		{name: "local with the config flag", flags: []string{"--local"}, named: true},
		{name: "global with the config variable", flags: []string{"--global"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			a := newAdapter(t, nil)
			named := filepath.Join(t.TempDir(), "named.toml")
			args := append([]string{"config", "set"}, test.flags...)
			if test.named {
				args = append(args, "--config", named)
			} else {
				t.Setenv(a.Tool.Env, named)
			}
			args = append(args, "k=v")

			_, _, err := runTool(t, a, args...)
			if code := errs.CodeOf(err); code != errs.Usage {
				t.Fatalf("code = %v, want Usage: %v", code, err)
			}
			for _, path := range []string{userPath(t, a), projectPath(a), named} {
				if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("a refused scope created %s", path)
				}
			}
		})
	}
}

func TestPathFollowsTheScope(t *testing.T) {
	a := newAdapter(t, nil)
	cases := []struct {
		args []string
		want string
	}{
		// The flags are persistent, so both positions must work.
		{args: []string{"config", "path", "--global"}, want: userPath(t, a)},
		{args: []string{"config", "--local", "path"}, want: projectPath(a)},
	}
	for _, test := range cases {
		stdout, _, err := runTool(t, a, test.args...)
		if err != nil {
			t.Fatalf("%v: %v", test.args, err)
		}
		if want := test.want + "\n"; stdout != want {
			t.Errorf("%v stdout = %q, want %q", test.args, stdout, want)
		}
	}
}

// TestSetLocalCreatesTheIgnoreFile covers FR-009: the project write readies its own
// directory and ignore file, so a credential may land there on the first attempt.
func TestSetLocalCreatesTheIgnoreFile(t *testing.T) {
	t.Chdir(t.TempDir())
	swapGit(t, config.GitState{InRepo: true})
	a := tokenAdapter(t)

	if _, _, err := runTool(t, a, "config", "set", "--local", "default=work"); err != nil {
		t.Fatalf("set --local: %v", err)
	}
	path := filepath.Join(a.Tool.Project, ".gitignore")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if want := a.Tool.File + "*\n"; string(body) != want {
		t.Errorf("ignore body = %q, want %q", body, want)
	}
}

// TestSetLocalRollsBackTheIgnoreFileWithoutAWrite: a refused batch leaves no trace.
func TestImportedIndexRefusalLeavesNoIgnoreFile(t *testing.T) {
	t.Chdir(t.TempDir())
	swapGit(t, config.GitState{InRepo: true})
	a := tokenAdapter(t)
	writeFile(t, projectPath(a), "import=['base.toml']")
	writeFile(t, filepath.Join(a.Tool.Project, "base.toml"), "hosts=['imported']")
	for _, args := range [][]string{{"set", "--local", "hosts[0]=other"}, {"unset", "--local", "hosts[0]"}} {
		if _, _, err := runTool(t, a, append([]string{"config"}, args...)...); err == nil {
			t.Fatal("accepted imported index")
		}
		if _, err := os.Stat(filepath.Join(a.Tool.Project, ".gitignore")); !os.IsNotExist(err) {
			t.Fatal("left .gitignore behind")
		}
	}
}

func TestSetLocalRollsBackTheIgnoreFileWithoutAWrite(t *testing.T) {
	t.Chdir(t.TempDir())
	swapGit(t, config.GitState{InRepo: true})
	a := tokenAdapter(t)

	if _, _, err := runTool(t, a, "config", "set", "--local", "targets.work.token=secret"); err == nil {
		t.Fatal("a credential into a file git does not ignore must be refused")
	}
	if _, err := os.Stat(filepath.Join(a.Tool.Project, ".gitignore")); !os.IsNotExist(err) {
		t.Errorf("the refused batch left %s/.gitignore behind", a.Tool.Project)
	}
}
