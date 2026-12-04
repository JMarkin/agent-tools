package cli

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/auth"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/session"
)

// otpSecret is the RFC 6238 seed, base32 encoded.
const otpSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

// loginServer serves a login form and sets a session cookie on submit.
func loginServer(t *testing.T) (*httptest.Server, *url.Values) {
	t.Helper()
	posted := &url.Values{}
	page := `<html><body><form method="post" action="/session">
<input type="text" name="login"><input type="password" name="password">
<input type="text" name="otp"></form></body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(page))
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		*posted = r.PostForm
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "s3cr3t-session", Path: "/", HttpOnly: true})
		_, _ = w.Write([]byte("<h1>Welcome</h1>"))
	}))
	t.Cleanup(srv.Close)
	return srv, posted
}

func TestOTPPrintsOneCode(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_OTP_WORK_SECRET", otpSecret)
	code, out, errOut := runAgain(t, "otp", "work")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if errOut != "" {
		t.Fatalf("stderr = %q", errOut)
	}
	if !strings.HasSuffix(out, "\n") || strings.Count(out, "\n") != 1 {
		t.Fatalf("output is not one line: %q", out)
	}
	printed := strings.TrimSuffix(out, "\n")
	if len(printed) != 6 {
		t.Fatalf("code = %q, want six digits", printed)
	}
	// The window may roll over while the command runs, so accept its neighbors.
	for _, at := range []time.Time{time.Now(), time.Now().Add(-30 * time.Second), time.Now().Add(30 * time.Second)} {
		if want, err := auth.TOTP(otpSecret, at); err == nil && want == printed {
			return
		}
	}
	t.Fatalf("code %q is not the code of the current window", printed)
}

func TestOTPMissingSecretIsUsageError(t *testing.T) {
	inTempHome(t)
	code, out, errOut := runAgain(t, "otp", "absent")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if out != "" {
		t.Fatalf("stdout = %q", out)
	}
	if !strings.Contains(errOut, "JGET_OTP_ABSENT_SECRET") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestLoginStoresCookiesInSession(t *testing.T) {
	home := inTempHome(t)
	t.Setenv("JGET_LOGIN_WORK_USER", "ada@example.com")
	t.Setenv("JGET_LOGIN_WORK_PASSWORD", "hunter2")
	srv, posted := loginServer(t)

	code, out, errOut := runAgain(t, "login", srv.URL, "--session", "work")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if got := strings.TrimSpace(out); got != "stored 1 cookies in session work" {
		t.Fatalf("stdout = %q", got)
	}
	if posted.Get("login") != "ada@example.com" || posted.Get("password") != "hunter2" {
		t.Fatalf("form values were not filled")
	}
	for _, secret := range []string{"hunter2", "s3cr3t-session"} {
		if strings.Contains(out, secret) || strings.Contains(errOut, secret) {
			t.Fatalf("output leaked %q", secret)
		}
	}
	assertSessionJar(t, home, "work")
}

// assertSessionJar checks the jar exists on disk and holds the session cookie.
func assertSessionJar(t *testing.T, home, name string) {
	t.Helper()
	store := session.New(filepath.Join(home, "state", "jget"))
	jar := filepath.Join(home, "state", "jget", "sessions", name+".jar")
	if _, err := os.Stat(jar); err != nil {
		t.Fatalf("no jar at %s: %v", jar, err)
	}
	stored, err := store.Load(name)
	if err != nil {
		t.Fatalf("cannot load the jar: %v", err)
	}
	if len(stored) != 1 || stored[0].Name != "sid" || stored[0].Value != "s3cr3t-session" {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestLoginSendsTOTPCode(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_LOGIN_WORK_USER", "ada@example.com")
	t.Setenv("JGET_LOGIN_WORK_PASSWORD", "hunter2")
	t.Setenv("WORK_TOTP", otpSecret)
	srv, posted := loginServer(t)

	code, out, errOut := runAgain(t, "login", srv.URL, "--session", "work", "--otp-secret-env", "WORK_TOTP")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	otp := posted.Get("otp")
	if len(otp) != 6 {
		t.Fatalf("otp field = %q, want six digits", otp)
	}
	if strings.Contains(out, otp) {
		t.Fatalf("stdout echoed the code: %q", out)
	}
}

func TestLoginWithoutSessionIsUsageError(t *testing.T) {
	inTempHome(t)
	srv, _ := loginServer(t)
	code, _, errOut := runAgain(t, "login", srv.URL)
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "--session") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestLoginWithoutCredentialsIsUsageError(t *testing.T) {
	inTempHome(t)
	srv, _ := loginServer(t)
	code, out, errOut := runAgain(t, "login", srv.URL, "--session", "work")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if out != "" {
		t.Fatalf("stdout = %q", out)
	}
	if !strings.Contains(errOut, "JGET_LOGIN_WORK_USER") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// login and otp keep their root-level commands, flags and prompts: the shared
// `auth` parent carries status only.
func TestLoginAndOtpStayAtTheRoot(t *testing.T) {
	configHome(t)
	var out, errOut strings.Builder
	root := NewRoot(&out, &errOut)

	login, otp := subcommand(root, "login"), subcommand(root, "otp")
	if login == nil || otp == nil {
		t.Fatalf("login = %v, otp = %v, want both top-level", login, otp)
	}
	if login.Flags().Lookup("otp-secret-env") == nil {
		t.Fatal("login lost --otp-secret-env")
	}
	if root.PersistentFlags().Lookup("session") == nil {
		t.Fatal("login lost --session")
	}
	if authCmd := subcommand(root, "auth"); authCmd != nil {
		if subcommand(authCmd, "login") != nil || subcommand(authCmd, "otp") != nil {
			t.Fatal("login and otp must not move under auth")
		}
	}
}
