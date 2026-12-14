package cli

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
)

// plainRefs answers references without a source, so an origin test stays about
// origins: a literal token resolves to itself.
func plainRefs(bool) ref.Options { return ref.Options{} }

// newTestApp builds an app over a configuration and a project settings result.
func newTestApp(cfg Config, project ProjectSettings) *app {
	a := &app{cfg: cfg, project: project, out: io.Discard, errOut: io.Discard}
	a.bindDiagnostics()
	return a
}

// mustParseURL parses a fixture URL or stops the test.
func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}

// headerLog records the headers of every request a fixture answers.
type headerLog struct {
	mu   sync.Mutex
	seen []http.Header
}

// record stores a copy of the request headers.
func (l *headerLog) record(r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seen = append(l.seen, r.Header.Clone())
}

// all returns the recorded headers in arrival order.
func (l *headerLog) all() []http.Header {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]http.Header(nil), l.seen...)
}

// confluenceAnswer serves one page and its content interface, so a fetch of it
// reaches both requests and each one is recorded.
func confluenceAnswer(title string, rec *headerLog) http.HandlerFunc {
	body := "The release runbook keeps the steps in order, the owners named and the rollback " +
		"path short, so anyone on call can follow it without asking around. Read it before " +
		"you touch production, and update it in the same change that alters the procedure."
	page := fmt.Sprintf("<html><head><title>%s</title></head><body><article><p>%s</p></article></body></html>", title, body)
	answer := fmt.Sprintf(`{"id":"1","title":%q,"body":{"view":{"value":"<p>%s</p>"}}}`, title, body)
	return func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		if strings.HasPrefix(r.URL.Path, "/rest/api/content/") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, answer)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, page)
	}
}

// archiveFiles returns the bytes of every file under the archive root, so a test
// can scan what a run stored.
func archiveFiles(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		raw, readErr := os.ReadFile(path) //nolint:gosec // a test reads the archive it just wrote
		if readErr != nil {
			return readErr
		}
		b.Write(raw)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return b.String()
}

func TestInstanceOriginMatching(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		entry string
		raw   string
		want  bool
	}{
		{"same origin", "https://wiki.example.com", "https://wiki.example.com/pages/1", true},
		{"same explicit port", "https://wiki.example.com:8443", "https://wiki.example.com:8443/pages/1", true},
		{"default port spelled out", "https://wiki.example.com", "https://wiki.example.com:443/pages/1", true},
		{"other scheme", "https://wiki.example.com", "http://wiki.example.com/pages/1", false},
		{"other port", "https://wiki.example.com", "https://wiki.example.com:8443/pages/1", false},
		{"other host", "https://wiki.example.com", "https://confluence.example.com/pages/1", false},
		{"subdomain", "https://wiki.example.com", "https://a.wiki.example.com/pages/1", false},
		{"entry with a path", "https://wiki.example.com/wiki", "https://wiki.example.com/pages/1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := InstanceEntry{URL: tc.entry, Token: "secret"}
			_, got, err := instanceAuthFor(mustParseURL(t, tc.raw), []InstanceEntry{entry}, true, nil, plainRefs)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("%s vs %s matched = %t, want %t", tc.entry, tc.raw, got, tc.want)
			}
		})
	}
}

func TestInstanceAuthForms(t *testing.T) {
	t.Parallel()
	target := mustParseURL(t, "https://wiki.example.com/pages/1")
	bearer, ok, err := instanceAuthFor(target, []InstanceEntry{{URL: "https://wiki.example.com", Token: "tok"}}, true, nil, plainRefs)
	if err != nil || !ok {
		t.Fatalf("a token alone must be Bearer, got %+v (%v)", bearer, err)
	}
	basic, ok, err := instanceAuthFor(target, nil, true, []InstanceEntry{
		{URL: "https://wiki.example.com", User: "me", Token: "tok", Name: "wiki"},
	}, plainRefs)
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("me:tok"))
	if err != nil || !ok || basic.header != want {
		t.Fatalf("a user with a token must be Basic, got %+v (%v)", basic, err)
	}
	if basic.name != "wiki" {
		t.Fatalf("name = %q, want the entry label", basic.name)
	}
	if _, ok, _ := instanceAuthFor(target, []InstanceEntry{{URL: "https://wiki.example.com"}}, true, nil, plainRefs); ok {
		t.Fatal("an entry without a token must not supply a credential")
	}
}

func TestInstanceAuthFirstMatchWins(t *testing.T) {
	t.Parallel()
	target := mustParseURL(t, "https://wiki.example.com/pages/1")
	project := []InstanceEntry{
		{URL: "https://wiki.example.com", Token: "project-first"},
		{URL: "https://wiki.example.com", Token: "project-second"},
	}
	user := []InstanceEntry{{URL: "https://wiki.example.com", Token: "user"}}
	got, ok, err := instanceAuthFor(target, project, true, user, plainRefs)
	if err != nil || !ok || got.header != "Bearer project-first" {
		t.Fatalf("credential = %+v, want the first project entry (%v)", got, err)
	}
	if _, ok, _ := instanceAuthFor(target, nil, true, user, plainRefs); !ok {
		t.Fatal("a user entry must be used when no project entry matches")
	}
}

func TestDuplicateOriginsWarnOnce(t *testing.T) {
	t.Parallel()
	project := []InstanceEntry{
		{URL: "https://wiki.example.com", Token: "first-secret"},
		{URL: "https://wiki.example.com", Token: "second-secret", Name: "dup"},
	}
	warnings := duplicateOrigins(project, []InstanceEntry{{URL: "https://wiki.example.com", Token: "third-secret"}})
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want one", warnings)
	}
	if !strings.Contains(warnings[0], "https://wiki.example.com") {
		t.Fatalf("warning = %q, want the origin", warnings[0])
	}
	for _, secret := range []string{"first-secret", "second-secret", "third-secret"} {
		if strings.Contains(warnings[0], secret) {
			t.Fatalf("warning %q names an entry by its secret", warnings[0])
		}
	}
	if got := duplicateOrigins(nil, []InstanceEntry{{URL: "https://wiki.example.com"}}); len(got) != 0 {
		t.Fatalf("warnings = %v, want none", got)
	}
}

func TestCredentialsUseTheSettingsEntry(t *testing.T) {
	cfg := Default()
	cfg.Confluence.Instances = []InstanceEntry{{URL: "https://wiki.example.com", Token: "user-token"}}
	project := ProjectSettings{Instances: []InstanceEntry{{URL: "https://wiki.example.com", Token: "project-token"}}}
	a := newTestApp(cfg, project)
	header, cookies, source, err := a.credentials(context.Background(),
		"https://wiki.example.com/pages/1", &fetchOptions{})
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	if source != credSettings {
		t.Fatalf("source = %q, want %q", source, credSettings)
	}
	if got := header.Get("Authorization"); got != "Bearer project-token" {
		t.Fatalf("Authorization = %q, want the project entry", got)
	}
	if len(cookies) != 0 {
		t.Fatalf("cookies = %v, want none", cookies)
	}
}

func TestExplicitHeaderBeatsTheSettingsEntry(t *testing.T) {
	cfg := Default()
	project := ProjectSettings{Instances: []InstanceEntry{{URL: "https://wiki.example.com", Token: "project-token"}}}
	a := newTestApp(cfg, project)
	header, _, source, err := a.credentials(context.Background(), "https://wiki.example.com/pages/1",
		&fetchOptions{headers: []string{"Authorization: Bearer explicit"}})
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	if source != credExplicit || header.Get("Authorization") != "Bearer explicit" {
		t.Fatalf("source = %q, Authorization = %q", source, header.Get("Authorization"))
	}
}

func TestSettingsEntryIsFingerprinted(t *testing.T) {
	cfg := Default()
	a := newTestApp(cfg, ProjectSettings{Instances: []InstanceEntry{
		{URL: "https://wiki.example.com", Token: "project-token"},
	}})
	header, cookies, _, err := a.credentials(context.Background(), "https://wiki.example.com/pages/1", &fetchOptions{})
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	fp := credFingerprint(header, cookies)
	if strings.Contains(fp, "token") || fp == credFingerprint(nil, nil) {
		t.Fatalf("fingerprint = %q, want a value-scoped fingerprint", fp)
	}
}

func TestSettingsEntryIgnoresOtherOrigins(t *testing.T) {
	cfg := Default()
	cfg.Cookies = "none"
	project := ProjectSettings{Instances: []InstanceEntry{{URL: "https://wiki.example.com", Token: "project-token"}}}
	a := newTestApp(cfg, project)
	header, _, source, err := a.credentials(context.Background(), "https://elsewhere.example/pages/1", &fetchOptions{})
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	if source != credNone || header.Get("Authorization") != "" {
		t.Fatalf("source = %q, Authorization = %q, want no credential", source, header.Get("Authorization"))
	}
}

// TestSettingsCredentialSourceReachesTheEnvelope covers the documented
// credential_source value: a settings entry names itself in the output, and the
// request carried only its credential.
func TestSettingsCredentialSourceReachesTheEnvelope(t *testing.T) {
	home := inTempHome(t)
	project := filepath.Join(home, "project")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	rec := &headerLog{}
	srv := httptest.NewServer(confluenceAnswer("Release Runbook", rec))
	defer srv.Close()
	settingsFixture(t, project,
		"[[confluence.instances]]\nurl = \""+srv.URL+"\"\ntoken = \"source-token\"\n", 0o600)
	t.Chdir(project)

	code, out, errOut := runAgain(t, "fetch", srv.URL+"/pages/1/Release+Runbook", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, `"credential_source": "settings"`) {
		t.Fatalf("envelope = %s, want credential_source settings", out)
	}
	if strings.Contains(out, "source-token") {
		t.Fatalf("the output names the secret: %s", out)
	}
	checkOnlyToken(t, "settings", rec.all(), "Bearer source-token")
}

// TestSettingsCredentialNeverLeaks covers SC-006: no token, token prefix, cookie
// value or authorization header reaches stdout, stderr or the archive.
func TestSettingsCredentialNeverLeaks(t *testing.T) {
	const (
		token  = "zzTOKENzz-9f3a1c7d"
		cookie = "zzCOOKIEzz-71b2f4"
	)
	home := inTempHome(t)
	project := filepath.Join(home, "project")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	rec := &headerLog{}
	srv := httptest.NewServer(confluenceAnswer("Release Runbook", rec))
	defer srv.Close()
	settingsFixture(t, project,
		"[[confluence.instances]]\nurl = \""+srv.URL+"\"\nuser = \"me\"\ntoken = \""+token+"\"\n", 0o600)
	t.Chdir(project)

	code, out, errOut := runAgain(t, "fetch", srv.URL+"/pages/1/Release+Runbook")
	if code != int(errs.OK) {
		t.Fatalf("fetch exit = %d, stderr = %s", code, errOut)
	}
	cookieCode, cookieOut, cookieErr := runAgain(t, "fetch", srv.URL+"/pages/2/Other",
		"--cookie", "sid="+cookie)
	if cookieCode != int(errs.OK) {
		t.Fatalf("cookie fetch exit = %d, stderr = %s", cookieCode, cookieErr)
	}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("me:"+token))
	if seen := rec.all(); len(seen) == 0 || seen[0].Get("Authorization") != basic {
		t.Fatalf("the fixture carried no settings credential: %+v", seen)
	}
	haystack := out + errOut + cookieOut + cookieErr +
		archiveFiles(t, filepath.Join(home, "data", "jget", "archive"))
	for _, secret := range []string{token, token[:8], cookie, cookie[:8], basic} {
		if strings.Contains(haystack, secret) {
			t.Fatalf("the run leaked %q:\n%s", secret, haystack)
		}
	}
}

// TestDuplicateInstanceWarnsOnce covers FR-027: two entries for one origin warn
// once, the first wins, and the warning names no secret.
func TestDuplicateInstanceWarnsOnce(t *testing.T) {
	home := inTempHome(t)
	project := filepath.Join(home, "project")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	settingsFixture(t, project,
		"[[confluence.instances]]\nurl = \"https://wiki.example.com\"\ntoken = \"first-secret\"\n"+
			"[[confluence.instances]]\nurl = \"https://wiki.example.com\"\ntoken = \"second-secret\"\n", 0o600)
	t.Chdir(project)
	srv, _ := fixture(t, pageHTML, "text/html")
	code, _, errOut := runAgain(t, "fetch", srv.URL)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if got := strings.Count(errOut, "configured more than once"); got != 1 {
		t.Fatalf("stderr = %q, want one duplicate warning", errOut)
	}
	if !strings.Contains(errOut, "https://wiki.example.com") {
		t.Fatalf("stderr = %q, want the origin", errOut)
	}
	for _, secret := range []string{"first-secret", "second-secret"} {
		if strings.Contains(errOut, secret) {
			t.Fatalf("the duplicate warning names a secret: %q", errOut)
		}
	}
}

// TestInstanceAuthResolvesAReference covers T013: a token written as a reference
// reaches the header, and the file still holds no secret.
func TestInstanceAuthResolvesAReference(t *testing.T) {
	target := mustParseURL(t, "https://wiki.example.com/pages/1")
	t.Setenv("JGET_TEST_WIKI_TOKEN", "from-env")

	options := func(bool) ref.Options { return ref.Options{Trusted: true} }
	auth, ok, err := instanceAuthFor(target,
		[]InstanceEntry{{URL: "https://wiki.example.com", Token: "{{env:JGET_TEST_WIKI_TOKEN}}"}},
		true, nil, options)
	if err != nil || !ok || auth.header != "Bearer from-env" {
		t.Fatalf("credential = %+v, err = %v", auth, err)
	}
}

// TestInstanceAuthReportsAnUnresolvableReference covers FR-005: no silent empty
// token reaching the Authorization header.
func TestInstanceAuthReportsAnUnresolvableReference(t *testing.T) {
	target := mustParseURL(t, "https://wiki.example.com/pages/1")
	t.Setenv("JGET_TEST_ABSENT_TOKEN", "")

	options := func(bool) ref.Options { return ref.Options{Trusted: true} }
	auth, ok, err := instanceAuthFor(target,
		[]InstanceEntry{{URL: "https://wiki.example.com", Token: "{{env:JGET_TEST_ABSENT_TOKEN}}"}},
		true, nil, options)
	if err == nil || ok || auth.header != "" {
		t.Fatalf("credential = %+v, ok = %t, err = %v", auth, ok, err)
	}
}

// TestInstanceAuthRefusesAReferenceFromAnUntrustedFile covers FR-016: a project
// file that arrived with a clone may name a source but not read one.
func TestInstanceAuthRefusesAReferenceFromAnUntrustedFile(t *testing.T) {
	t.Parallel()
	target := mustParseURL(t, "https://wiki.example.com/pages/1")

	options := func(bool) ref.Options { return ref.Options{Trusted: false} }
	if _, _, err := instanceAuthFor(target,
		[]InstanceEntry{{URL: "https://wiki.example.com", Token: "{{keyring:jget/wiki}}"}},
		false, nil, options); err == nil {
		t.Fatal("an untrusted project file resolved a keyring reference")
	}
}
