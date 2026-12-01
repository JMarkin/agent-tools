package cli

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/session"
)

// seedSession writes one jar into the state directory of a prepared home.
func seedSession(t *testing.T, home, name, domain string) {
	t.Helper()
	expires := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	store := session.New(filepath.Join(home, "state", "jget"))
	if err := store.Save(name, []session.StoredCookie{
		{Name: "session_id", Value: "supersecret", Domain: domain, Path: "/", Expires: &expires},
		{Name: "csrf", Value: "alsosecret", Domain: domain, Path: "/"},
	}); err != nil {
		t.Fatal(err)
	}
}

// hostOf returns the host of a fixture URL.
func hostOf(t *testing.T, rawURL string) string {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Hostname()
}

func TestSessionListShowRemove(t *testing.T) {
	dir := inTempHome(t)
	seedSession(t, dir, "work", "example.com")

	code, out, errOut := runAgain(t, "session", "list")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "work") {
		t.Fatalf("list = %q", out)
	}

	code, out, errOut = runAgain(t, "session", "show", "work")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	assertNamesOnly(t, out)

	code, _, errOut = runAgain(t, "session", "rm", "work")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	code, out, _ = runAgain(t, "session", "list")
	if code != int(errs.OK) || strings.Contains(out, "work") {
		t.Fatalf("session survived removal: %q", out)
	}
}

// assertNamesOnly checks a listing shows names and domains, never values.
func assertNamesOnly(t *testing.T, out string) {
	t.Helper()
	if !strings.Contains(out, "session_id") || !strings.Contains(out, "example.com") {
		t.Fatalf("listing = %q", out)
	}
	if strings.Contains(out, "supersecret") || strings.Contains(out, "alsosecret") {
		t.Fatalf("listing leaked a cookie value: %q", out)
	}
}

func TestSessionShowJSON(t *testing.T) {
	dir := inTempHome(t)
	seedSession(t, dir, "home", "example.com")
	code, out, _ := runAgain(t, "session", "show", "home", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, `"name": "csrf"`) || strings.Contains(out, "alsosecret") {
		t.Fatalf("json = %s", out)
	}
}

func TestSessionMissingIsAUsageError(t *testing.T) {
	inTempHome(t)
	code, _, errOut := runAgain(t, "session", "show", "absent")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "no session") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestSessionRejectsBadName(t *testing.T) {
	inTempHome(t)
	code, _, errOut := runAgain(t, "session", "show", "../escape")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "bad session name") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestFetchUsesSessionCookies(t *testing.T) {
	dir := inTempHome(t)
	srv, seen := fixture(t, "text/plain", "text/plain")
	seedSession(t, dir, "work", hostOf(t, srv.URL))
	code, _, errOut := runAgain(t, "fetch", srv.URL, "--session", "work", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	cookie := seen.Get("Cookie")
	if !strings.Contains(cookie, "session_id=") || !strings.Contains(cookie, "csrf=") {
		t.Fatalf("session cookies not sent: %q", cookie)
	}
}

func TestFetchReportsCredentialSource(t *testing.T) {
	inTempHome(t)
	srv, _ := fixture(t, "text/plain", "text/plain")
	code, out, errOut := runAgain(t, "fetch", srv.URL, "--header", "Authorization: Bearer t", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, `"credential_source": "explicit"`) {
		t.Fatalf("envelope = %s", out)
	}
}

func TestExplicitCookiesBeatTheSession(t *testing.T) {
	dir := inTempHome(t)
	srv, seen := fixture(t, "text/plain", "text/plain")
	seedSession(t, dir, "work", hostOf(t, srv.URL))
	code, _, errOut := runAgain(t, "fetch", srv.URL, "--session", "work", "--cookie", "manual=1")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	cookie := seen.Get("Cookie")
	if !strings.Contains(cookie, "manual=1") {
		t.Fatalf("explicit cookie lost: %q", cookie)
	}
	if strings.Contains(cookie, "session_id=") {
		t.Fatalf("the session was merged with an explicit cookie: %q", cookie)
	}
}

func TestSessionCookiesOfAnotherHostAreNeverSent(t *testing.T) {
	dir := inTempHome(t)
	srv, seen := fixture(t, "text/plain", "text/plain")
	seedSession(t, dir, "work", "bank.example")
	code, _, errOut := runAgain(t, "fetch", srv.URL, "--session", "work", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if cookie := seen.Get("Cookie"); cookie != "" {
		t.Fatalf("a foreign jar leaked %q", cookie)
	}
}
