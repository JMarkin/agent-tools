package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// testClient builds a client that may reach the loopback fixtures.
func testClient(t *testing.T) *client.Client {
	t.Helper()
	guard, err := client.NewGuard(true, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(client.Options{Guard: guard, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// formPage renders a login form that posts to action.
func formPage(action string) string {
	return `<!doctype html><html><body><form method="post" action="` + action + `">
<input type="hidden" name="csrf" value="token-123">
<input type="text" name="login" id="user_login" placeholder="Username">
<input type="password" name="password" id="user_password">
<input type="text" name="otp_code">
<button type="submit">Sign in</button></form></body></html>`
}

// loginFixture serves a login page and records what the form posted.
func loginFixture(t *testing.T, page, landing string) (*httptest.Server, *url.Values, *string) {
	t.Helper()
	posted := &url.Values{}
	path := new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/home" {
			_, _ = w.Write([]byte(landing))
			return
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(page))
			return
		}
		*path = r.URL.Path
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		*posted = r.PostForm
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "s3cr3t", Path: "/", HttpOnly: true})
		_, _ = w.Write([]byte(landing))
	}))
	t.Cleanup(srv.Close)
	return srv, posted, path
}

func TestLoginSubmitsCredentials(t *testing.T) {
	srv, posted, path := loginFixture(t, formPage("/session"), "<h1>Welcome</h1>")
	cookies, err := Login(context.Background(), testClient(t), srv.URL+"/", Credentials{
		User: "ada@example.com", Password: "hunter2", OTP: "123456",
	})
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if *path != "/session" {
		t.Fatalf("posted to %q", *path)
	}
	want := map[string]string{"login": "ada@example.com", "password": "hunter2", "otp_code": "123456", "csrf": "token-123"}
	for field, value := range want {
		if got := posted.Get(field); got != value {
			t.Fatalf("%s = %q, want %q", field, got, value)
		}
	}
	if len(cookies) != 1 || cookies[0].Name != "sid" || cookies[0].Value != "s3cr3t" {
		t.Fatalf("cookies = %+v", cookies)
	}
}

func TestLoginResolvesRelativeAction(t *testing.T) {
	srv, _, path := loginFixture(t, formPage("check.php"), "<h1>Welcome</h1>")
	if _, err := Login(context.Background(), testClient(t), srv.URL+"/login", Credentials{User: "u", Password: "p"}); err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if *path != "/check.php" {
		t.Fatalf("posted to %q, want /check.php", *path)
	}
}

func TestLoginRedirectAwayIsSuccess(t *testing.T) {
	page := formPage("/session")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/home":
			_, _ = w.Write([]byte("<h1>Home</h1>"))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(page))
		default:
			http.Redirect(w, r, "/home", http.StatusSeeOther)
		}
	}))
	defer srv.Close()
	if _, err := Login(context.Background(), testClient(t), srv.URL+"/", Credentials{User: "u", Password: "p"}); err != nil {
		t.Fatalf("a redirect away from the form is a success: %v", err)
	}
}

func TestLoginWithoutPasswordFieldFails(t *testing.T) {
	page := `<html><body><form method="post" action="/session"><input type="text" name="q"></form></body></html>`
	srv, _, _ := loginFixture(t, page, "<h1>Welcome</h1>")
	_, err := Login(context.Background(), testClient(t), srv.URL+"/", Credentials{User: "ada@example.com", Password: "hunter2"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if code := errs.CodeOf(err); code != errs.Failure {
		t.Fatalf("code = %d, want failure", code)
	}
	assertNoSecret(t, err.Error())
	if !strings.Contains(err.Error(), "no login form") {
		t.Fatalf("message = %q", err.Error())
	}
	var typed *errs.Error
	if ok := errors.As(err, &typed); !ok || typed.Hint == "" {
		t.Fatalf("a login failure needs a hint: %v", err)
	}
}

func TestLoginRejectedPageFails(t *testing.T) {
	page := formPage("/session")
	rejectedPage := page + `<div class="alert-danger">Invalid username or password</div>`
	srv, _, _ := loginFixture(t, rejectedPage, rejectedPage)
	cookies, err := Login(context.Background(), testClient(t), srv.URL+"/", Credentials{User: "ada@example.com", Password: "wrong"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if cookies != nil {
		t.Fatalf("cookies = %+v, want none", cookies)
	}
	if code := errs.CodeOf(err); code != errs.Failure {
		t.Fatalf("code = %d, want failure", code)
	}
	if !strings.Contains(err.Error(), "Invalid username or password") {
		t.Fatalf("message = %q", err.Error())
	}
	assertNoSecret(t, err.Error())
}

func TestLoginFillsFormsByName(t *testing.T) {
	cases := []struct {
		name string
		form string
		user string
		pass string
	}{
		{"email type", `<form method="post" action="/session"><input type="email" name="mailbox"><input type="password" name="pass"></form>`, "mailbox", "pass"},
		{"id only", `<form method="post" action="/session"><input type="text" name="handle" id="username"><input type="password" id="secret"></form>`, "handle", "secret"},
		{"placeholder", `<form method="post" action="/session"><input type="text" name="ident" placeholder="Email address"><input type="password" name="pw"></form>`, "ident", "pw"},
		{"autocomplete", `<form method="post" action="/session"><input type="text" name="who" autocomplete="username"><input type="password" name="credentials"></form>`, "who", "credentials"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, posted, _ := loginFixture(t, `<html><body>`+tc.form+`</body></html>`, "<h1>Home</h1>")
			if _, err := Login(context.Background(), testClient(t), srv.URL+"/", Credentials{User: "ada@example.com", Password: "hunter2"}); err != nil {
				t.Fatalf("login failed: %v", err)
			}
			if got := posted.Get(tc.user); got != "ada@example.com" {
				t.Fatalf("%s = %q", tc.user, got)
			}
			if got := posted.Get(tc.pass); got != "hunter2" {
				t.Fatalf("%s = %q", tc.pass, got)
			}
		})
	}
}

// assertNoSecret checks a message never echoes a credential.
func assertNoSecret(t *testing.T, msg string) {
	t.Helper()
	for _, secret := range []string{"hunter2", "wrong", "ada@example.com"} {
		if strings.Contains(msg, secret) {
			t.Fatalf("message leaked %q: %s", secret, msg)
		}
	}
}

func TestLoginKeepsCookieFromEveryRedirectHop(t *testing.T) {
	page := formPage("/session")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "s3cr3t", Path: "/"})
			http.Redirect(w, r, "/step", http.StatusFound)
		case r.URL.Path == "/step":
			http.SetCookie(w, &http.Cookie{Name: "hop", Value: "from-302", Path: "/"})
			http.Redirect(w, r, "/home", http.StatusFound)
		case r.URL.Path == "/home":
			_, _ = w.Write([]byte("<h1>Welcome</h1>"))
		default:
			_, _ = w.Write([]byte(page))
		}
	}))
	defer srv.Close()

	cookies, err := Login(context.Background(), testClient(t), srv.URL+"/", Credentials{User: "ada@example.com", Password: "hunter2"})
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	got := make(map[string]string, len(cookies))
	for _, c := range cookies {
		got[c.Name] = c.Value
	}
	if got["sid"] != "s3cr3t" || got["hop"] != "from-302" {
		t.Fatalf("cookies = %v, want the session cookie and the one from the 302 hop", got)
	}
}

func TestLoginSendsPageCookieFromEveryHop(t *testing.T) {
	page := formPage("/session")
	seen := new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			if c, err := r.Cookie("pre"); err == nil {
				*seen = c.Value
			}
			_, _ = w.Write([]byte("<h1>Welcome</h1>"))
		case r.URL.Path == "/login":
			_, _ = w.Write([]byte(page))
		default:
			// The first hop sets the cookie and bounces to the form page.
			http.SetCookie(w, &http.Cookie{Name: "pre", Value: "from-first-hop", Path: "/"})
			http.Redirect(w, r, "/login", http.StatusFound)
		}
	}))
	defer srv.Close()

	if _, err := Login(context.Background(), testClient(t), srv.URL+"/", Credentials{User: "ada@example.com", Password: "hunter2"}); err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if *seen != "from-first-hop" {
		t.Fatalf("submit carried %q, want the cookie the first hop set", *seen)
	}
}

func TestCookieFitsHost(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		domain string
		host   string
		want   bool
	}{
		{"exact host", "app.example", "app.example", true},
		{"parent domain", ".example", "app.example", true},
		{"sibling host", "idp.example", "app.example", false},
		{"host-only cookie", "", "app.example", true},
		{"ip literal", "127.0.0.1", "127.0.0.1", true},
		{"ip suffix is not a subdomain", "0.0.1", "127.0.0.1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := cookieFitsHost(&http.Cookie{Name: "c", Domain: tc.domain}, tc.host); got != tc.want {
				t.Fatalf("cookieFitsHost(%q, %q) = %t, want %t", tc.domain, tc.host, got, tc.want)
			}
		})
	}
}

func TestSubmitDropsCookiesOfOtherHosts(t *testing.T) {
	page := formPage("/session")
	seen := new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			if c, err := r.Cookie("idp"); err == nil {
				*seen = c.Value
			}
			_, _ = w.Write([]byte("<h1>Welcome</h1>"))
		case r.URL.Path == "/login":
			_, _ = w.Write([]byte(page))
		default:
			http.SetCookie(w, &http.Cookie{Name: "idp", Value: "sso-token", Domain: "idp.example", Path: "/"})
			http.Redirect(w, r, "/login", http.StatusFound)
		}
	}))
	defer srv.Close()

	if _, err := Login(context.Background(), testClient(t), srv.URL+"/", Credentials{User: "ada@example.com", Password: "hunter2"}); err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if *seen != "" {
		t.Fatalf("submit carried %q, want the foreign-host cookie dropped", *seen)
	}
}
