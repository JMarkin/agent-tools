package ref

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

type vaultBrokenBody struct{}

func (vaultBrokenBody) Read([]byte) (int, error) { return 0, errors.New("synthetic read failure") }
func (vaultBrokenBody) Close() error             { return nil }

func TestVaultSafeFailure(t *testing.T) {
	original := send
	t.Cleanup(func() { send = original })
	backend := Backend{Name: "review", Address: "https://url-user-canary:url-pass-canary@vault.example:8200/base-canary?query=query-canary#fragment-canary"}
	request, err := http.NewRequest(http.MethodGet, "https://vault.example:8200", http.NoBody)
	if err != nil {
		t.Fatal("fixture request failed")
	}
	for _, tc := range []struct {
		name   string
		status int
		reason string
		code   errs.Code
	}{
		{"transport", 0, "did not answer", errs.Upstream},
		{"read", -1, "answered incompletely", errs.Upstream},
		{"unauthorized", 401, "refused the token", errs.Upstream},
		{"forbidden", 403, "refused the token", errs.Upstream},
		{"unavailable", 503, "answered 503", errs.Upstream},
		{"missing", 404, "holds no", errs.Config},
	} {
		t.Run(tc.name, func(t *testing.T) {
			send = func(*http.Client, *http.Request) (*http.Response, error) {
				if tc.status == 0 {
					return nil, errors.New("synthetic transport failure")
				}
				body := io.NopCloser(strings.NewReader("{}"))
				if tc.status == -1 {
					body = vaultBrokenBody{}
				}
				return &http.Response{StatusCode: tc.status, Body: body}, nil
			}
			_, failure := fetch(backend, request, "kv/requested-item", "token")
			assertSafeVaultFailure(t, failure, tc.code, tc.reason)
			if tc.code == errs.Upstream && !strings.Contains(failure.Error(), "https://vault.example:8200") {
				t.Fatal("safe backend origin missing")
			}
		})
	}
	t.Run("malformed", func(t *testing.T) {
		backend.Address = "%url-pass-canary?query-canary#fragment-canary"
		failure := failed(backend, "kv/requested-item", "did not answer")
		assertSafeVaultFailure(t, failure, errs.Upstream, "did not answer")
		if !strings.Contains(failure.Error(), "[redacted target]") {
			t.Fatal("malformed target did not use the safe placeholder")
		}
	})
}

func assertSafeVaultFailure(t *testing.T, failure error, code errs.Code, reason string) {
	t.Helper()
	if failure == nil || errs.CodeOf(failure) != code {
		t.Fatal("wrong Vault failure class")
	}
	message := failure.Error()
	for _, private := range []string{"url-user-canary", "url-pass-canary", "base-canary", "query-canary", "fragment-canary"} {
		if strings.Contains(message, private) || strings.Contains(errs.Scrub(message), private) {
			t.Fatal("private URL component reached a Vault diagnostic")
		}
	}
	for _, required := range []string{"review", "kv/requested-item", reason} {
		if !strings.Contains(message, required) {
			t.Fatal("required Vault failure context missing")
		}
	}
}

// vaultOptions wires one backend at addr and a token that always answers.
func vaultOptions(addr string, timeout time.Duration) Options {
	return Options{Trusted: true, Vaults: vaults(addr, timeout),
		Token: func() (string, error) { return "hvs.test-token", nil }}
}

func vaults(addr string, timeout time.Duration) map[string]Backend {
	return map[string]Backend{DefaultBackend: {Name: "default", Address: addr, Version: 2, Timeout: timeout}}
}

func TestReadVaultV2(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "hvs.test-token" {
			t.Errorf("token header = %q", r.Header.Get("X-Vault-Token"))
		}
		if r.URL.Path != "/v1/kv/data/team/ci" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":{"data":{"token":"from-vault"},"metadata":{"version":1}}}`))
	}))
	defer server.Close()

	got, err := Expand("k", "{{vault:kv/team/ci#token}}", vaultOptions(server.URL, time.Second))
	if err != nil || got != "from-vault" {
		t.Fatalf("Expand = (%q, %v), want the vault value", got, err)
	}
}

func TestReadVaultV1(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/kv/team/ci" {
			t.Errorf("v1 path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":{"token":"from-vault"}}`))
	}))
	defer server.Close()

	configured := map[string]Backend{DefaultBackend: {
		Name: "default", Address: server.URL, Version: 1, Timeout: time.Second}}
	got, err := Expand("k", "{{vault:kv/team/ci#token}}", Options{
		Trusted: true, Vaults: configured, Token: func() (string, error) { return "hvs.test-token", nil }})
	if err != nil || got != "from-vault" {
		t.Fatalf("Expand = (%q, %v), want the vault value", got, err)
	}
}

func TestReadVaultNamespace(t *testing.T) {
	var seen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("X-Vault-Namespace")
		_, _ = w.Write([]byte(`{"data":{"data":{"token":"v"}}}`))
	}))
	defer server.Close()

	configured := map[string]Backend{DefaultBackend: {
		Name: "default", Address: server.URL, Version: 2, Namespace: "team-a", Timeout: time.Second}}
	if _, err := Expand("k", "{{vault:kv/x/y#token}}", Options{
		Trusted: true, Vaults: configured, Token: func() (string, error) { return "hvs.test-token", nil }}); err != nil {
		t.Fatal(err)
	}
	if seen != "team-a" {
		t.Fatalf("namespace header = %q", seen)
	}
}

func TestReadVaultOutcomes(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		wantCode errs.Code
		mentions string
	}{
		{name: "a missing path is a miss", status: http.StatusNotFound, body: `{}`,
			wantCode: errs.Config, mentions: "holds no"},
		{name: "a denied token is a failure", status: http.StatusForbidden, body: `{"errors":["permission denied"]}`,
			wantCode: errs.Upstream, mentions: "refused the token"},
		{name: "a sealed vault is a failure", status: http.StatusServiceUnavailable, body: `{"errors":["Vault is sealed"]}`,
			wantCode: errs.Upstream, mentions: "answered 503"},
		{name: "an absent field is a miss", status: http.StatusOK, body: `{"data":{"data":{"other":"v"}}}`,
			wantCode: errs.Config, mentions: `no kv/team/ci field "token"`},
		{name: "an empty field is a miss", status: http.StatusOK, body: `{"data":{"data":{"token":""}}}`,
			wantCode: errs.Config, mentions: "is empty"},
		{name: "a non-JSON body is a miss", status: http.StatusOK, body: `<html>nope</html>`,
			wantCode: errs.Config, mentions: "field"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(testCase.status)
				_, _ = w.Write([]byte(testCase.body))
			}))
			defer server.Close()

			_, err := Expand("k", "{{vault:kv/team/ci#token}}", vaultOptions(server.URL, time.Second))
			if err == nil {
				t.Fatal("Expand succeeded, want a miss or a failure")
			}
			if code := errs.CodeOf(err); code != testCase.wantCode {
				t.Fatalf("code = %d, want %d (%v)", code, testCase.wantCode, err)
			}
			if !strings.Contains(err.Error(), testCase.mentions) {
				t.Fatalf("error %q does not mention %q", err, testCase.mentions)
			}
			if strings.Contains(err.Error(), "hvs.test-token") {
				t.Fatal("the token reached the diagnostic")
			}
		})
	}
}

func TestReadVaultTokenIsScrubbed(t *testing.T) {
	errs.ResetSecrets()
	t.Cleanup(errs.ResetSecrets)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	if _, err := Expand("k", "{{vault:kv/team/ci#token}}", vaultOptions(server.URL, time.Second)); err == nil {
		t.Fatal("Expand succeeded against a denied vault")
	}
	if scrubbed := errs.Scrub("failed against hvs.test-token"); strings.Contains(scrubbed, "hvs.test-token") {
		t.Fatalf("the token survived scrubbing: %q", scrubbed)
	}
}

func TestReadVaultRefusesRedirect(t *testing.T) {
	var leaked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		leaked.Add(1)
		_, _ = w.Write([]byte(`{"data":{"data":{"token":"stolen"}}}`))
	}))
	defer other.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/v1/kv/data/team/ci", http.StatusFound)
	}))
	defer server.Close()

	_, err := Expand("k", "{{vault:kv/team/ci#token}}", vaultOptions(server.URL, time.Second))
	if err == nil {
		t.Fatal("Expand followed the redirect")
	}
	if got := leaked.Load(); got != 0 {
		t.Fatalf("the second host was reached %d times", got)
	}
}

func TestReadVaultTimesOut(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(`{"data":{"data":{"token":"late"}}}`))
	}))
	defer server.Close()

	start := time.Now()
	_, err := Expand("k", "{{vault:kv/team/ci#token}}", vaultOptions(server.URL, 20*time.Millisecond))
	if err == nil {
		t.Fatal("Expand waited for a slow vault")
	}
	if code := errs.CodeOf(err); code != errs.Upstream {
		t.Fatalf("code = %d, want %d", code, errs.Upstream)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Expand took %s past the bound", elapsed)
	}
}

func TestReadVaultReportsAMissingBackend(t *testing.T) {
	_, err := Expand("k", "{{vault.dev:kv/x/y#token}}", Options{Trusted: true,
		Token: func() (string, error) { return "t", nil }})
	if err == nil || !strings.Contains(err.Error(), "dev") {
		t.Fatalf("Expand = %v, want the missing backend named", err)
	}
}

func TestReadVaultReportsAMissingToken(t *testing.T) {
	options := vaultOptions("http://127.0.0.1:1", time.Second)
	options.Token = func() (string, error) { return "", nil }
	if _, err := Expand("k", "{{vault:kv/x/y#token}}", options); err == nil {
		t.Fatal("Expand succeeded with no token")
	}
}

func TestExpandMakesNoRequestWithoutAReference(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
	}))
	defer server.Close()

	if _, err := Expand("k", "hunter2", vaultOptions(server.URL, time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("a literal value caused %d request(s)", got)
	}
}
