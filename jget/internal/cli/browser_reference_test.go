package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

type browserReferenceRender func(context.Context, string, []*http.Cookie) ([]byte, error)

func (f browserReferenceRender) Render(ctx context.Context, target string, cookies []*http.Cookie) ([]byte, error) {
	return f(ctx, target, cookies)
}

func browserReferenceApp(t *testing.T, reference string, untrusted bool) (*app, *bytes.Buffer, *int) {
	t.Helper()
	configHome(t)
	clearTokenEnv(t)
	t.Setenv("JGET_BROWSER_REFERENCE_MISSING", "")
	originalChain, originalTransport := secret.Chain, http.DefaultTransport
	lookups := new(int)
	secret.Chain = func(_, _ string) (string, error) { return "synthetic-browser-token", nil }
	http.DefaultTransport = trustTransport(func(*http.Request) (*http.Response, error) {
		*lookups++
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})
	t.Cleanup(func() { secret.Chain, http.DefaultTransport = originalChain, originalTransport })
	out := new(bytes.Buffer)
	a := newApp(out, io.Discard, strings.NewReader(""))
	a.cfg.Cookies, a.cfg.Format = "none", "json"
	a.cfg.Vault = VaultConfig{Address: "https://vault.invalid", KV: 2}
	if reference != "" {
		entry := InstanceEntry{URL: "https://wiki.example", Token: reference}
		if untrusted {
			a.project = ProjectSettings{Instances: []InstanceEntry{entry}}
		} else {
			a.cfg.Confluence.Instances = []InstanceEntry{entry}
		}
	}
	return a, out, lookups
}

func TestBrowserReference(t *testing.T) {
	for _, tc := range []struct {
		name, reference string
		untrusted       bool
		code            errs.Code
	}{
		{"missing", "{{env:JGET_BROWSER_REFERENCE_MISSING}}", false, errs.Config},
		{"malformed", "{{unknown:synthetic-browser-canary}}", false, errs.Config},
		{"untrusted", "{{vault:kv/test#token}}", true, errs.Config},
		{"upstream", "{{vault:kv/test#token}}", false, errs.Upstream},
		{"no-cookie", "", false, errs.OK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, out, lookups := browserReferenceApp(t, tc.reference, tc.untrusted)
			constructions, renders := 0, 0
			a.forcedBrowserFactory = func() (fetch.Browser, error) {
				constructions++
				return browserReferenceRender(func(context.Context, string, []*http.Cookie) ([]byte, error) {
					renders++
					return []byte("<html><title>Fixture</title><body><p>Browser fixture success.</p></body></html>"), nil
				}), nil
			}
			failure := a.doBrowser(context.Background(), "https://wiki.example/pages/1/Test", &fetchOptions{})
			if errs.CodeOf(failure) != tc.code {
				t.Errorf("wrong credential error code: got %d, want %d", errs.CodeOf(failure), tc.code)
			}
			want := 0
			if tc.code == errs.OK {
				want = 1
			}
			if constructions != want || renders != want {
				t.Errorf("construction/render = %d/%d, want %d", constructions, renders, want)
			}
			if tc.code != errs.OK && out.Len() != 0 {
				t.Error("credential failure produced page content")
			}
			if tc.code == errs.OK && !strings.Contains(out.String(), "Browser fixture success.") {
				t.Error("ordinary no-cookie render failed")
			}
			wantLookup := 0
			if tc.name == "upstream" {
				wantLookup = 1
			}
			if *lookups != wantLookup {
				t.Error("unexpected credential-source access")
			}
		})
	}
}
