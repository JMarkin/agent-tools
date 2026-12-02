package cli

import (
	"bytes"
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
)

// clearTokenEnv keeps every variable a code-host fixture could pick up out of
// the run, so a row asserts only what it sets.
func clearTokenEnv(t *testing.T) {
	t.Helper()
	clearGitHubEnv(t)
	for _, key := range []string{"JGET_GITLAB_TOKEN", "GITLAB_TOKEN", "JGET_FORGEJO_TOKEN",
		"FORGEJO_TOKEN", "JGET_GITEA_TOKEN", "GITEA_TOKEN", "JGET_WORK_TOKEN"} {
		withEnv(t, key, "")
	}
}

// tokenID names a token without printing it, so a failure message never carries
// the value.
func tokenID(value string) string {
	if value == "" {
		return "none"
	}
	return strings.Join(valueHash(value), "-")
}

// entryAt returns the resolved entry declared for base.
func entryAt(t *testing.T, entries []fetch.Entry, base string) fetch.Entry {
	t.Helper()
	for _, entry := range entries {
		if entry.Base == base {
			return entry
		}
	}
	bases := make([]string, 0, len(entries))
	for _, entry := range entries {
		bases = append(bases, entry.Base)
	}
	t.Fatalf("no entry for %s, got %v", base, bases)
	return fetch.Entry{}
}

// warnApp builds an app whose warnings the test can read.
func warnApp(cfg Config) (*app, *bytes.Buffer) {
	var errOut bytes.Buffer
	a := &app{cfg: cfg, out: io.Discard, errOut: &errOut}
	a.bindDiagnostics()
	return a, &errOut
}

// TestCodeHostCredentialPrecedence is the matrix of FR-006: named variable, then
// the kind's variable, then the vendor's own variable, then the project entry,
// then the user entry, with the source label asserted on every row.
func TestCodeHostCredentialPrecedence(t *testing.T) {
	cases := []struct {
		name       string
		env        map[string]string
		cfg        Config
		project    ProjectSettings
		base       string
		wantToken  string
		wantSource string
	}{
		{
			name:       "named variable wins over the kind and the vendor",
			env:        map[string]string{"JGET_WORK_TOKEN": "named", "JGET_GITLAB_TOKEN": "kind", "GITLAB_TOKEN": "vendor"},
			cfg:        Config{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gitlab.com", Name: "work"}}},
			base:       "https://gitlab.com",
			wantToken:  "named",
			wantSource: "env:JGET_WORK_TOKEN",
		},
		{
			name:       "kind variable beats the vendor variable",
			env:        map[string]string{"JGET_GITLAB_TOKEN": "kind", "GITLAB_TOKEN": "vendor"},
			cfg:        Config{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gitlab.com"}}},
			base:       "https://gitlab.com",
			wantToken:  "kind",
			wantSource: "env:JGET_GITLAB_TOKEN",
		},
		{
			name:       "vendor variable answers on the vendor origin",
			env:        map[string]string{"GITLAB_TOKEN": "vendor"},
			cfg:        Config{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gitlab.com"}}},
			base:       "https://gitlab.com",
			wantToken:  "vendor",
			wantSource: "env:GITLAB_TOKEN",
		},
		{
			name:       "vendor variable never answers on a self-hosted origin",
			env:        map[string]string{"GITHUB_TOKEN": "vendor"},
			cfg:        Config{CodeHosts: []CodeHostEntry{{Kind: "github", URL: "https://ghe.example.com"}}},
			base:       "https://ghe.example.com",
			wantSource: "",
		},
		{
			name:       "vendor variable never crosses kinds",
			env:        map[string]string{"GITHUB_TOKEN": "vendor"},
			cfg:        Config{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gitlab.com"}}},
			base:       "https://gitlab.com",
			wantSource: "",
		},
		{
			name:       "project entry is the fallback",
			project:    ProjectSettings{CodeHosts: []CodeHostEntry{{Kind: "forgejo", URL: "https://git.example.com", Name: "work", Token: "project"}}},
			base:       "https://git.example.com",
			wantToken:  "project",
			wantSource: "project",
		},
		{
			name:       "user entry is the last resort",
			cfg:        Config{CodeHosts: []CodeHostEntry{{Kind: "gitea", URL: "https://gitea.example.com", Token: "user"}}},
			base:       "https://gitea.example.com",
			wantToken:  "user",
			wantSource: "user",
		},
		{
			name:       "project entry beats the user entry of one origin",
			cfg:        Config{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gl.example.com", Token: "user"}}},
			project:    ProjectSettings{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gl.example.com", Token: "project"}}},
			base:       "https://gl.example.com",
			wantToken:  "project",
			wantSource: "project",
		},
		{
			name:       "a tokenless project entry takes the user token of its origin",
			cfg:        Config{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gl.example.com", Token: "user"}}},
			project:    ProjectSettings{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gl.example.com", Name: "work"}}},
			base:       "https://gl.example.com",
			wantToken:  "user",
			wantSource: "user",
		},
		{
			name:       "a token of another origin is never inherited",
			cfg:        Config{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://b.example.com", Token: "user"}}},
			project:    ProjectSettings{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://a.example.com"}}},
			base:       "https://a.example.com",
			wantSource: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearTokenEnv(t)
			for key, value := range tc.env {
				withEnv(t, key, value)
			}
			a := newTestApp(tc.cfg, tc.project)
			entries, err := a.codeHosts()
			if err != nil {
				t.Fatalf("codeHosts: %v", err)
			}
			got := entryAt(t, entries, tc.base)
			if got.Token != tc.wantToken || got.Source != tc.wantSource {
				t.Fatalf("entry %s: token %s from %q, want token %s from %q",
					tc.base, tokenID(got.Token), got.Source, tokenID(tc.wantToken), tc.wantSource)
			}
		})
	}
}

// TestEmptyConfigDeclaresNothing covers F6 and F14: a silent configuration
// resolves no entry and exempts nothing, and the fetcher keeps its anonymous
// github.com default (codeHostEntries synthesizes it when the list is empty).
func TestEmptyConfigDeclaresNothing(t *testing.T) {
	clearTokenEnv(t)
	a := newTestApp(Config{}, ProjectSettings{})
	entries, err := a.codeHosts()
	if err != nil {
		t.Fatalf("codeHosts: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("entries = %d, want none: the fetcher supplies the anonymous github.com default", len(entries))
	}
	got, err := a.codeHostEntryFor("https://github.com/acme/widgets")
	if err != nil {
		t.Fatalf("codeHostEntryFor: %v", err)
	}
	if got != nil {
		t.Fatalf("an empty config claims the credential %q for github.com", got.Source)
	}
}

// TestEmptyConfigExemptsNoPrivateAddress covers F14: the guard trusts only the
// origins the run actually resolved, and an empty config resolves none.
func TestEmptyConfigExemptsNoPrivateAddress(t *testing.T) {
	clearTokenEnv(t)
	a := newTestApp(Config{}, ProjectSettings{})
	guard, err := a.guard()
	if err != nil {
		t.Fatalf("guard: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	if err := guard.CheckURL(context.Background(), mustParseURL(t, srv.URL)); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("empty config exempted %s: err = %v, want blocked", srv.URL, err)
	}
	if err := guard.Check(net.ParseIP("10.1.2.3")); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("empty config exempted a private address: err = %v, want blocked", err)
	}
}

// TestDeclaredGitHubOriginIsNoDuplicate covers F6: a github.com entry written in
// code_hosts is not shadowed by a silent [github] section.
func TestDeclaredGitHubOriginIsNoDuplicate(t *testing.T) {
	clearTokenEnv(t)
	a, errOut := warnApp(Config{CodeHosts: []CodeHostEntry{
		{Kind: "github", URL: "https://github.com", Token: "declared"},
	}})
	entries, err := a.codeHosts()
	if err != nil {
		t.Fatalf("codeHosts: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want the one declared entry", len(entries))
	}
	got := entryAt(t, entries, "https://github.com")
	if got.Token != "declared" || got.Source != "user" {
		t.Fatalf("entry: token %s from %q, want the declared token", tokenID(got.Token), got.Source)
	}
	if warnings := errOut.String(); strings.Contains(warnings, "declared more than once") {
		t.Fatalf("a silent section shadowed the declaration:\n%s", warnings)
	}
}

// TestKindTokenRefusesToAnswerForTwoDeployments covers F9 and FR-007: one
// variable cannot carry the token of two deployments, so it answers for neither
// and the run says which kind it ignored.
func TestKindTokenRefusesToAnswerForTwoDeployments(t *testing.T) {
	clearTokenEnv(t)
	withEnv(t, "JGET_GITLAB_TOKEN", "kind-token")
	a, errOut := warnApp(Config{CodeHosts: []CodeHostEntry{
		{Kind: "gitlab", URL: "https://a.example.com"},
		{Kind: "gitlab", URL: "https://b.example.com"},
	}})
	entries, err := a.codeHosts()
	if err != nil {
		t.Fatalf("codeHosts: %v", err)
	}
	for _, base := range []string{"https://a.example.com", "https://b.example.com"} {
		if got := entryAt(t, entries, base); got.Token != "" || got.Source != "" {
			t.Fatalf("%s carries token %s from %q, want none", base, tokenID(got.Token), got.Source)
		}
	}
	warnings := errOut.String()
	if got := strings.Count(warnings, "JGET_GITLAB_TOKEN"); got != 1 {
		t.Fatalf("warnings naming the variable = %d, want one:\n%s", got, warnings)
	}
	if !strings.Contains(warnings, "gitlab") {
		t.Fatalf("warning does not name the kind:\n%s", warnings)
	}
	if strings.Contains(warnings, "kind-token") {
		t.Fatalf("the warning leaked the token:\n%s", warnings)
	}
}

// TestNamedTokensAnswerForTwoDeployments covers F9: a name is what lets two
// deployments of one kind carry their own secrets.
func TestNamedTokensAnswerForTwoDeployments(t *testing.T) {
	clearTokenEnv(t)
	withEnv(t, "JGET_A_TOKEN", "token-a")
	withEnv(t, "JGET_B_TOKEN", "token-b")
	a, errOut := warnApp(Config{CodeHosts: []CodeHostEntry{
		{Kind: "gitlab", URL: "https://a.example.com", Name: "a"},
		{Kind: "gitlab", URL: "https://b.example.com", Name: "b"},
	}})
	entries, err := a.codeHosts()
	if err != nil {
		t.Fatalf("codeHosts: %v", err)
	}
	for base, want := range map[string]struct{ token, source string }{
		"https://a.example.com": {token: "token-a", source: "env:JGET_A_TOKEN"},
		"https://b.example.com": {token: "token-b", source: "env:JGET_B_TOKEN"},
	} {
		got := entryAt(t, entries, base)
		if got.Token != want.token || got.Source != want.source {
			t.Fatalf("%s: token %s from %q, want token %s from %q",
				base, tokenID(got.Token), got.Source, tokenID(want.token), want.source)
		}
	}
	if warnings := errOut.String(); warnings != "" {
		t.Fatalf("named entries warned:\n%s", warnings)
	}
}

// TestGitHubSectionBecomesOneEntry covers FR-013: the previous release's section
// is one github entry labeled [github], and it outranks the project list.
func TestGitHubSectionBecomesOneEntry(t *testing.T) {
	clearTokenEnv(t)
	a := newTestApp(Config{GitHub: GitHubConfig{Token: "user"}}, ProjectSettings{
		CodeHosts: []CodeHostEntry{{Kind: "github", URL: "https://github.com", Token: "project"}},
	})
	entries, err := a.codeHosts()
	if err != nil {
		t.Fatalf("codeHosts: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want one for github.com", len(entries))
	}
	got := entries[0]
	if got.Kind != fetch.KindGitHub || got.Base != "https://github.com" {
		t.Fatalf("entry = %s/%s, want github/https://github.com", got.Kind, got.Base)
	}
	if got.Token != "user" || got.Source != "[github]" {
		t.Fatalf("entry: token %s from %q, want the [github] section", tokenID(got.Token), got.Source)
	}

	hosted := newTestApp(Config{GitHub: GitHubConfig{Token: "user", Host: "ghe.example.com"}}, ProjectSettings{})
	entries, err = hosted.codeHosts()
	if err != nil {
		t.Fatalf("codeHosts: %v", err)
	}
	if got := entryAt(t, entries, "https://ghe.example.com"); got.Token != "user" || got.Source != "[github]" {
		t.Fatalf("entry: token %s from %q, want the declared host", tokenID(got.Token), got.Source)
	}
}

// TestGitHubEnvironmentCompatibility is T038: the variables of the previous
// release keep answering for the github entry, and JGET_GITHUB_HOST still picks
// the deployment the environment token answers for.
func TestGitHubEnvironmentCompatibility(t *testing.T) {
	cases := []struct {
		name       string
		env        map[string]string
		url        string
		base       string
		wantToken  string
		wantSource string
	}{
		{
			name:       "JGET_GITHUB_TOKEN answers on github.com",
			env:        map[string]string{"JGET_GITHUB_TOKEN": "tool"},
			url:        "https://github.com/acme/widgets",
			base:       "https://github.com",
			wantToken:  "tool",
			wantSource: "env:JGET_GITHUB_TOKEN",
		},
		{
			name:       "GITHUB_TOKEN answers on github.com",
			env:        map[string]string{"GITHUB_TOKEN": "generic"},
			url:        "https://github.com/acme/widgets",
			base:       "https://github.com",
			wantToken:  "generic",
			wantSource: "env:GITHUB_TOKEN",
		},
		{
			name:       "the tool variable beats the generic one",
			env:        map[string]string{"JGET_GITHUB_TOKEN": "tool", "GITHUB_TOKEN": "generic"},
			url:        "https://github.com/acme/widgets",
			base:       "https://github.com",
			wantToken:  "tool",
			wantSource: "env:JGET_GITHUB_TOKEN",
		},
		{
			name:       "JGET_GITHUB_HOST moves the pair to the deployment",
			env:        map[string]string{"JGET_GITHUB_TOKEN": "tool", "JGET_GITHUB_HOST": "ghe.example.com"},
			url:        "https://ghe.example.com/acme/widgets",
			base:       "https://ghe.example.com",
			wantToken:  "tool",
			wantSource: "env:JGET_GITHUB_TOKEN",
		},
		{
			name:       "the generic variable answers on a declared GHES deployment",
			env:        map[string]string{"GITHUB_TOKEN": "generic", "JGET_GITHUB_HOST": "ghe.example.com"},
			url:        "https://ghe.example.com/acme/widgets",
			base:       "https://ghe.example.com",
			wantToken:  "generic",
			wantSource: "env:GITHUB_TOKEN",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearTokenEnv(t)
			for key, value := range tc.env {
				withEnv(t, key, value)
			}
			a := newTestApp(Config{}, ProjectSettings{})
			entries, err := a.codeHosts()
			if err != nil {
				t.Fatalf("codeHosts: %v", err)
			}
			got := entryAt(t, entries, tc.base)
			if got.Token != tc.wantToken || got.Source != tc.wantSource {
				t.Fatalf("entry %s: token %s from %q, want token %s from %q",
					tc.base, tokenID(got.Token), got.Source, tokenID(tc.wantToken), tc.wantSource)
			}
			answering, err := a.codeHostEntryFor(tc.url)
			if err != nil {
				t.Fatalf("codeHostEntryFor: %v", err)
			}
			if answering == nil || answering.Base != tc.base || answering.Source != tc.wantSource {
				t.Fatalf("%s is not answered by the %s entry", tc.url, tc.base)
			}
		})
	}
}

// TestCodeHostDuplicateOriginWarnsOnce covers FR-005: the first entry wins, one
// warning names the origin and the losing entry, and it carries no token.
func TestCodeHostDuplicateOriginWarnsOnce(t *testing.T) {
	clearTokenEnv(t)
	a, errOut := warnApp(Config{CodeHosts: []CodeHostEntry{
		{Kind: "gitlab", URL: "https://gitlab.example.com", Token: "winner-sentinel"},
		{Kind: "gitlab", URL: "https://gitlab.example.com", Token: "loser-sentinel"},
	}})
	entries, err := a.codeHosts()
	if err != nil {
		t.Fatalf("codeHosts: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want the one gitlab entry", len(entries))
	}
	got := entryAt(t, entries, "https://gitlab.example.com")
	if got.Token != "winner-sentinel" {
		t.Fatalf("token %s, want the first entry", tokenID(got.Token))
	}
	if _, err := a.codeHosts(); err != nil {
		t.Fatalf("codeHosts again: %v", err)
	}
	warnings := errOut.String()
	if got := strings.Count(warnings, "declared more than once"); got != 1 {
		t.Fatalf("warnings = %d, want one:\n%s", got, warnings)
	}
	for _, want := range []string{"https://gitlab.example.com", "entry 1", "entry 2"} {
		if !strings.Contains(warnings, want) {
			t.Fatalf("warning %q misses %q", warnings, want)
		}
	}
	if strings.Contains(warnings, "sentinel") {
		t.Fatalf("the warning leaked a token: %s", warnings)
	}
}

// TestCodeHostEntryValidate covers FR-005: the four kind names and a bare https
// origin, with a usage error naming what is accepted.
func TestCodeHostEntryValidate(t *testing.T) {
	good := []CodeHostEntry{
		{Kind: "github", URL: "https://github.com"},
		{Kind: "gitlab", URL: "https://gitlab.example.com:8443"},
		{Kind: "forgejo", URL: "https://git.example.com"},
		{Kind: "gitea", URL: "https://gitea.example.com"},
	}
	for _, entry := range good {
		if err := entry.validate(); err != nil {
			t.Fatalf("%s/%s must pass: %v", entry.Kind, entry.URL, err)
		}
	}
	bad := []CodeHostEntry{
		{Kind: "merge_request", URL: "https://gitlab.example.com"},
		{Kind: "", URL: "https://gitlab.example.com"},
		{Kind: "gitlab", URL: "http://gitlab.example.com"},
		{Kind: "gitlab", URL: "gitlab.example.com"},
		{Kind: "gitlab", URL: "https://gitlab.example.com/api/v4"},
		{Kind: "gitlab", URL: "https://gitlab.example.com?ref=main"},
		{Kind: "gitlab", URL: ""},
	}
	for _, entry := range bad {
		err := entry.validate()
		if err == nil {
			t.Fatalf("%s/%s must be refused", entry.Kind, entry.URL)
		}
		if got := errs.CodeOf(err); got != errs.Usage {
			t.Fatalf("%s/%s: code = %d, want usage", entry.Kind, entry.URL, got)
		}
	}
	err := CodeHostEntry{Kind: "merge_request", URL: "https://gitlab.example.com"}.validate()
	for _, want := range []string{"github", "gitlab", "forgejo", "gitea"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("kind error %q misses %q", err, want)
		}
	}
	badConfig := Config{CodeHosts: bad[:1]}
	if err := badConfig.Validate(); errs.CodeOf(err) != errs.Usage {
		t.Fatalf("Validate = %v, want a usage error", err)
	}
}

// TestCodeHostsRejectBadProjectEntry reports a project file's broken entry
// instead of reading it silently.
func TestCodeHostsRejectBadProjectEntry(t *testing.T) {
	clearTokenEnv(t)
	a := newTestApp(Config{}, ProjectSettings{CodeHosts: []CodeHostEntry{
		{Kind: "svn", URL: "https://svn.example.com"},
	}})
	if _, err := a.codeHosts(); errs.CodeOf(err) != errs.Usage {
		t.Fatalf("codeHosts = %v, want a usage error", err)
	}
}

// TestCodeHostEntryFor covers FR-006: only the entry of the URL's own host
// answers. A github.com URL is answered by no entry once nothing declares it, so
// the read stays anonymous.
func TestCodeHostEntryFor(t *testing.T) {
	clearTokenEnv(t)
	withEnv(t, "JGET_WORK_TOKEN", "work-token")
	a := newTestApp(Config{CodeHosts: []CodeHostEntry{
		{Kind: "github", URL: "https://ghe.example.com", Name: "work"},
	}}, ProjectSettings{})
	for _, raw := range []string{
		"https://github.com/acme/widgets/blob/main/a.md",
		"https://github.com/acme/widgets",
		"https://github.com/acme/widgets/issues/1",
		"https://example.com/acme/widgets/blob/main/a.md",
	} {
		got, err := a.codeHostEntryFor(raw)
		if err != nil {
			t.Fatalf("codeHostEntryFor(%q): %v", raw, err)
		}
		if got != nil {
			t.Fatalf("%s is answered by %s, want no entry", raw, got.Base)
		}
	}
	got, err := a.codeHostEntryFor("https://ghe.example.com/acme/widgets/blob/main/a.md")
	if err != nil {
		t.Fatalf("codeHostEntryFor: %v", err)
	}
	if got.Source != "env:JGET_WORK_TOKEN" || got.Token != "work-token" {
		t.Fatalf("entry: token %s from %q", tokenID(got.Token), got.Source)
	}
}

// TestTokenInURLNeverReachesOutput covers T040: a token pasted into the userinfo
// or the query of a URL is scrubbed from every message.
func TestTokenInURLNeverReachesOutput(t *testing.T) {
	const sentinel = "sentinel-url-token"
	for _, entry := range []CodeHostEntry{
		{Kind: "github", URL: "https://user:" + sentinel + "@github.com"},
		{Kind: "github", URL: "https://github.com?access_token=" + sentinel},
	} {
		err := entry.validate()
		if err == nil {
			t.Fatalf("%q must be refused", entry.URL)
		}
		if strings.Contains(err.Error(), sentinel) {
			t.Fatalf("the message leaked the token: %v", err)
		}
	}
	if got := scrubURL("https://user:" + sentinel + "@github.com/acme/widgets?access_token=" + sentinel); got != "https://github.com/acme/widgets" {
		t.Fatalf("scrubURL = %q, want the bare URL", got)
	}
	clearTokenEnv(t)
	a := newTestApp(Config{}, ProjectSettings{})
	got, err := a.codeHostEntryFor("https://user:" + sentinel + "@github.com/acme/widgets")
	if err != nil {
		t.Fatalf("codeHostEntryFor: %v", err)
	}
	if got != nil {
		t.Fatal("a URL with userinfo is not repository content")
	}
	if strings.Contains(scrubURL("https://user:"+sentinel+"@github.com/acme/widgets"), sentinel) {
		t.Fatal("the scrubbed URL kept the token")
	}
	if fp := credFingerprintWith(http.Header{}, nil, &fetch.Entry{Token: sentinel}); strings.Contains(fp, sentinel) {
		t.Fatal("the fingerprint leaked the token")
	}
	if _, _, _, err := a.credentials(context.Background(), "https://user:"+sentinel+"@[::1", &fetchOptions{}); err != nil && strings.Contains(err.Error(), sentinel) {
		t.Fatalf("the message leaked the token: %v", err)
	}
}

// TestPrintConfigRedactsCodeHostTokens covers FR-008 for the generic list.
func TestPrintConfigRedactsCodeHostTokens(t *testing.T) {
	inTempHome(t)
	workDir(t)
	clearTokenEnv(t)
	const sentinel = "sentinel-code-host-token"
	path := filepath.Join(t.TempDir(), "settings.toml")
	body := "[[code_hosts]]\nkind = \"gitlab\"\nurl = \"https://gitlab.example.com\"\nname = \"work\"\ntoken = \"" + sentinel + "\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := Main([]string{"--config", path, "--print-config"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	rendered := out.String()
	if strings.Contains(rendered, sentinel) {
		t.Fatalf("--print-config leaked the token:\n%s", rendered)
	}
	for _, want := range []string{"code_hosts", "gitlab.example.com", "REDACTED"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("--print-config misses %q:\n%s", want, rendered)
		}
	}
}

// TestPrintConfigShowsProjectCodeHosts covers T015: the project overlay's list
// reaches the printed configuration, and its tokens are redacted.
func TestPrintConfigShowsProjectCodeHosts(t *testing.T) {
	inTempHome(t)
	root := workDir(t)
	clearTokenEnv(t)
	const sentinel = "sentinel-project-host-token"
	body := "[[code_hosts]]\nkind = \"forgejo\"\nurl = \"https://git.example.com\"\nname = \"work\"\ntoken = \"" + sentinel + "\"\n"
	settingsFixture(t, root, body, 0o600)
	var out, errOut bytes.Buffer
	if code := Main([]string{"--print-config"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	rendered := out.String()
	if strings.Contains(rendered, sentinel) {
		t.Fatalf("--print-config leaked the project token:\n%s", rendered)
	}
	for _, want := range []string{"forgejo", "git.example.com", "REDACTED"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("--print-config misses the project host %q:\n%s", want, rendered)
		}
	}
}

// TestDeclaredPrivateHostIsReachable covers FR-015: declaring an entry is what
// makes a private address reachable, while an undeclared one stays refused.
func TestDeclaredPrivateHostIsReachable(t *testing.T) {
	clearTokenEnv(t)
	var reached bool
	serve := func() *httptest.Server {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			reached = true
			fmt.Fprint(w, `{"version":"1.21.0"}`)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	declared, other := serve(), serve()
	pool := x509.NewCertPool()
	pool.AddCert(declared.Certificate())
	pool.AddCert(other.Certificate())

	resolved := func(a *app) *client.Guard {
		t.Helper()
		guard, err := a.guard()
		if err != nil {
			t.Fatalf("guard: %v", err)
		}
		return guard
	}
	get := func(guard *client.Guard, raw string) error {
		t.Helper()
		c, err := client.New(client.Options{Timeout: 5 * time.Second, Guard: guard, RootCAs: pool})
		if err != nil {
			t.Fatalf("client: %v", err)
		}
		_, err = c.Get(context.Background(), raw, nil)
		return err
	}

	declaring := newTestApp(Config{CodeHosts: []CodeHostEntry{{Kind: "forgejo", URL: declared.URL}}}, ProjectSettings{})
	if err := get(resolved(declaring), declared.URL+"/api/v1/version"); err != nil {
		t.Fatalf("declared origin refused: %v", err)
	}
	if !reached {
		t.Fatal("the declared request never reached the server")
	}

	// The declaration covers one origin: the same address undeclared, and every
	// other private host, stay refused.
	reached = false
	undeclared := newTestApp(Config{}, ProjectSettings{})
	if err := get(resolved(undeclared), declared.URL+"/api/v1/version"); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("undeclared loopback: err = %v, want blocked", err)
	}
	if err := get(resolved(declaring), other.URL+"/api/v1/version"); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("undeclared private host: err = %v, want blocked", err)
	}
	if reached {
		t.Fatal("a refused request reached a server")
	}
}
