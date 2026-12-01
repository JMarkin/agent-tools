package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fingerprint"
)

func TestFingerprintCommandJSON(t *testing.T) {
	inTempHome(t)
	code, out, errOut := runAgain(t, "fingerprint", "--count", "2", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	var profiles []fingerprint.Profile
	if err := json.Unmarshal([]byte(out), &profiles); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if len(profiles) != 2 {
		t.Fatalf("profiles = %d", len(profiles))
	}
	for _, p := range profiles {
		if p.UserAgent == "" || len(p.Headers) == 0 {
			t.Fatalf("profile incomplete: %+v", p)
		}
	}
}

func TestFingerprintCommandMarkdown(t *testing.T) {
	inTempHome(t)
	code, out, _ := runAgain(t, "fingerprint", "--browser", "firefox")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, "## firefox") || !strings.Contains(out, "user-agent: ") {
		t.Fatalf("output = %q", out)
	}
	if strings.Contains(out, "sec-ch-ua:") {
		t.Fatalf("firefox printed client hints:\n%s", out)
	}
}

func TestFingerprintRejectsUnknownBrowser(t *testing.T) {
	inTempHome(t)
	code, _, errOut := runAgain(t, "fingerprint", "--browser", "netscape")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "netscape") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestBrowserCommandWithoutABrowserFails(t *testing.T) {
	inTempHome(t)
	code, _, errOut := runAgain(t, "browser", "https://example.com/", "--browser-path", "/nonexistent/chrome")
	if code != int(errs.Usage) && code != int(errs.Unreadable) {
		t.Fatalf("exit = %d, want a usage or unreadable error: %s", code, errOut)
	}
	if !strings.Contains(errOut, "browser") {
		t.Fatalf("stderr = %q", errOut)
	}
}
