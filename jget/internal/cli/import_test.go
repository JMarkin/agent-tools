package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSettingsImport(t *testing.T) {
	configHome(t)
	clearTokenEnv(t)
	keyringStubs(t, false)
	writeSettings(t, `import = ["hosts.toml"]
format = "md"
[[code_hosts]]
kind = "forgejo"
url = "https://other.example.com"
`)
	path := filepath.Join(filepath.Dir(settingsPath(t)), "hosts.toml")
	if err := os.WriteFile(path, []byte("format='json'\n"+statusHost+"token='canary'"), 0o400); err != nil {
		t.Fatal(err)
	}
	code, out, diag := jget(t, "fetch", "--print-config", "https://gitlab.example.com/group/repo")
	if code != 0 || !strings.Contains(out, "gitlab.example.com") || strings.Contains(out+diag, "canary") {
		t.Fatal("imported host missing or exposed token")
	}
	code, out, diag = jget(t, "auth", "status")
	if code != 0 || !strings.Contains(out, "file: code_hosts[0].token - selected") || strings.Contains(out+diag, "canary") {
		t.Fatal("auth status did not report the imported token safely")
	}
	if code, _, _ := jget(t, "config", "set", "verbose=true"); code != 0 {
		t.Fatal("config set failed")
	}
	raw, err := os.ReadFile(settingsPath(t))
	if err != nil || !strings.Contains(string(raw), "hosts.toml") || strings.Contains(string(raw), "canary") {
		t.Fatal("config set flattened the import")
	}
	settingsFixture(t, ".", "", 0o600)
	code, out, diag = jget(t, "config", "show", "--global")
	if code != 0 || strings.Contains(out+diag, "canary") {
		t.Fatal("cannot show merged global config safely")
	}
	for _, want := range []string{`format = "md" # file`, `code_hosts[0].token = <masked> # file`, `code_hosts[1].kind = "forgejo" # file`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if code, out, diag := jget(t, "config", "show", "--global"); code == 0 || strings.Contains(out+diag, "canary") {
			t.Fatal("accepted or exposed an insecure secret import")
		}
	}
}

func TestBrokenImportStopsFetch(t *testing.T) {
	configHome(t)
	const body = "import=['missing.toml']\noffline=true"
	writeSettings(t, body)
	for _, project := range []bool{false, true} {
		if project {
			settingsFixture(t, ".", body, 0o600)
		}
		code, _, diag := jget(t, "fetch", "--print-config", "https://example.com/")
		if code == 0 || !strings.Contains(diag, "missing.toml") {
			t.Fatalf("project=%t: code=%d, diag=%s", project, code, diag)
		}
	}
}

func TestProjectImportTrust(t *testing.T) {
	configHome(t)
	clearTokenEnv(t)
	keyringStubs(t, false)
	path := settingsFixture(t, ".", `import = ["hosts.toml"]`, 0o600)
	body := []byte(statusHost + "token='{{keyring:fixture/local}}'")
	if err := os.WriteFile(filepath.Join(Tool.Project, "hosts.toml"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Default()
	project := LoadSettings(&cfg, path)
	if project.Refusal != "" || len(project.CodeHosts) != 1 || len(cfg.CodeHosts) != 0 || project.Trusted {
		t.Fatal("project import lost its scope")
	}
	if code, out, _ := jget(t, "auth", "status"); code != 0 || !strings.Contains(out, "not applicable (untrusted config)") {
		t.Fatal("auth status trusted a project import")
	}
	settingsFixture(t, ".", `import = ["../hosts.toml"]`, 0o600)
	if err := os.WriteFile("hosts.toml", body, 0o600); err != nil {
		t.Fatal(err)
	}
	if LoadSettings(&cfg, path).Refusal == "" {
		t.Fatal("project imported outside its directory")
	}
	for _, args := range [][]string{{"config", "show"}, {"auth", "status"}} {
		if code, _, _ := jget(t, args...); code == 0 {
			t.Errorf("%v accepted an outside import", args)
		}
	}
}
