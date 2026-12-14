package ref

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

func caFixture(t *testing.T, host string) (server *httptest.Server, bundle []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Vault test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, root, root, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	root, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{host},
		NotBefore: root.NotBefore, NotAfter: root.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, root, &leafKey.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"data":{"token":"private-ca-value"}}}`)
	}))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)
	server.URL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	return server, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func writeCA(t *testing.T, body []byte) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "ca")
	if err := os.WriteFile(name, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestVaultCustomCA(t *testing.T) {
	server, bundle := caFixture(t, "localhost")
	wrongHost, wrongHostBundle := caFixture(t, "wrong.invalid")
	_, otherBundle := caFixture(t, "localhost")
	ca := writeCA(t, bundle)
	for _, tc := range []struct {
		name, address, ca string
		code              errs.Code
	}{
		{"private CA", server.URL, ca, 0},
		{"system distrust", server.URL, "", errs.Upstream},
		{"wrong CA", server.URL, writeCA(t, otherBundle), errs.Upstream},
		{"wrong hostname", wrongHost.URL, writeCA(t, wrongHostBundle), errs.Upstream},
		{"missing", server.URL, filepath.Join(t.TempDir(), "missing"), errs.Config},
		{"malformed", server.URL, writeCA(t, []byte("credential-like-content")), errs.Config},
		{"empty", server.URL, writeCA(t, nil), errs.Config},
		{"oversize", server.URL, writeCA(t, make([]byte, (1<<20)+1)), errs.Config},
		{"directory", server.URL, t.TempDir(), errs.Config},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := vaultOptions(tc.address, time.Second)
			b := o.Vaults[DefaultBackend]
			b.CAFile = tc.ca
			o.Vaults[DefaultBackend] = b
			got, err := Expand("token", "{{vault:kv/item#token}}", o)
			if errs.CodeOf(err) != tc.code {
				t.Fatalf("Expand = %q, %v; want code %d", got, err, tc.code)
			}
			if tc.code == 0 && got != "private-ca-value" {
				t.Fatalf("value = %q", got)
			}
			if err != nil && (strings.Contains(err.Error(), tc.ca) && tc.ca != "" || strings.Contains(err.Error(), "credential-like-content")) {
				t.Fatalf("CA diagnostic exposed input: %v", err)
			}
		})
	}
}

func TestVaultCAGuards(t *testing.T) {
	ca := filepath.Join(t.TempDir(), "absent")
	o := vaultOptions("https://vault.invalid", time.Second)
	b := o.Vaults[DefaultBackend]
	b.CAFile = ca
	o.Vaults[DefaultBackend] = b
	o.Token = func() (string, error) { t.Fatal("guard read a token"); return "", nil }
	if value, err := Expand("token", "literal", o); value != "literal" || err != nil {
		t.Fatalf("literal = %q, %v", value, err)
	}
	if _, err := o.Check("{{vault:kv/item#token}}"); err != nil {
		t.Fatal(err)
	}
	if _, err := Expand("token", "{{vault.unknown:kv/item#token}}", o); errs.CodeOf(err) != errs.Config || strings.Contains(err.Error(), "ca_file") {
		t.Fatalf("unknown = %v", err)
	}
	o.Trusted = false
	if _, err := Expand("token", "{{vault:kv/item#token}}", o); errs.CodeOf(err) != errs.Config || strings.Contains(err.Error(), "ca_file") {
		t.Fatalf("untrusted = %v", err)
	}
	o.Trusted = true
	for _, token := range []func() (string, error){nil, func() (string, error) { return "", nil }} {
		o.Token = token
		if _, err := Expand("token", "{{vault:kv/item#token}}", o); errs.CodeOf(err) != errs.Config || strings.Contains(err.Error(), "ca_file") {
			t.Fatalf("no token = %v", err)
		}
	}
}

func TestVaultCATransportIsolation(t *testing.T) {
	_, bundle := caFixture(t, "localhost")
	originalTransport, originalSend := http.DefaultTransport, send
	t.Cleanup(func() { http.DefaultTransport = originalTransport; send = originalSend })
	roots := x509.NewCertPool()
	settings := &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	base := originalTransport.(*http.Transport).Clone()
	base.TLSClientConfig = settings
	proxy := &url.URL{Scheme: "http", Host: "proxy.invalid:8080"}
	base.Proxy = http.ProxyURL(proxy)
	base.TLSHandshakeTimeout = 2 * time.Second
	base.ResponseHeaderTimeout = 4 * time.Second
	base.IdleConnTimeout = 6 * time.Second
	http.DefaultTransport = base
	ca := writeCA(t, bundle)
	send = func(client *http.Client, request *http.Request) (*http.Response, error) {
		transport := client.Transport.(*http.Transport)
		if transport == base || transport.TLSClientConfig == settings || transport.TLSClientConfig.RootCAs == roots {
			t.Fatal("shared transport configuration")
		}
		if transport.TLSClientConfig.MinVersion != tls.VersionTLS12 || transport.TLSClientConfig.InsecureSkipVerify {
			t.Fatal("TLS policy changed")
		}
		if got, err := transport.Proxy(request); err != nil || got != proxy {
			t.Fatalf("proxy = %v, %v", got, err)
		}
		if transport.TLSHandshakeTimeout != base.TLSHandshakeTimeout ||
			transport.ResponseHeaderTimeout != base.ResponseHeaderTimeout || transport.IdleConnTimeout != base.IdleConnTimeout {
			t.Fatal("transport timeouts changed")
		}
		if client.Timeout != 3*time.Second {
			t.Fatalf("timeout = %v", client.Timeout)
		}
		if _, ok := request.Context().Deadline(); !ok {
			t.Fatal("missing deadline")
		}
		if err := client.CheckRedirect(request, nil); err != http.ErrUseLastResponse {
			t.Fatalf("redirect policy: %v", err)
		}
		transport.TLSClientConfig.ServerName = "changed.invalid"
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":{"data":{"token":"value"}}}`))}, nil
	}
	o := vaultOptions("https://vault.invalid", 3*time.Second)
	b := o.Vaults[DefaultBackend]
	b.CAFile = ca
	o.Vaults[DefaultBackend] = b
	if _, err := Expand("token", "{{vault:kv/item#token}}", o); err != nil {
		t.Fatal(err)
	}
	if settings.RootCAs != roots || settings.ServerName != "" {
		t.Fatal("global TLS settings changed")
	}
}

func TestVaultCARejectsInheritedTLSDialers(t *testing.T) {
	for _, name := range []string{"context", "legacy"} {
		t.Run(name, func(t *testing.T) {
			server, bundle := caFixture(t, "wrong.invalid")
			var hooks, requests, tokens, dials atomic.Int32
			handler := server.Config.Handler
			server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Header.Get("X-Vault-Token") != "" {
					tokens.Add(1)
				}
				handler.ServeHTTP(w, r)
			})
			original := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = original })
			base := original.(*http.Transport).Clone()
			t.Cleanup(base.CloseIdleConnections)
			base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				dials.Add(1)
				return (&net.Dialer{}).DialContext(ctx, network, addr)
			}
			dialer := &tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true}}
			if name == "context" {
				base.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
					hooks.Add(1)
					return dialer.DialContext(ctx, network, addr)
				}
			} else {
				base.DialTLS = func(network, addr string) (net.Conn, error) { //nolint:staticcheck // Exercise the inherited legacy bypass.
					hooks.Add(1)
					return dialer.Dial(network, addr)
				}
			}
			http.DefaultTransport = base
			o := vaultOptions(server.URL, time.Second)
			b := o.Vaults[DefaultBackend]
			b.CAFile = writeCA(t, bundle)
			o.Vaults[DefaultBackend] = b
			value, err := Expand("token", "{{vault:kv/item#token}}", o)
			if errs.CodeOf(err) != errs.Upstream || value != "" {
				t.Errorf("Expand = %q, %v; want Upstream (13)", value, err)
			}
			if hooks.Load() != 0 || requests.Load() != 0 || tokens.Load() != 0 {
				t.Errorf("TLS hooks = %d, Vault requests = %d, tokens transferred = %d", hooks.Load(), requests.Load(), tokens.Load())
			}
			if dials.Load() == 0 {
				t.Error("ordinary DialContext was not preserved")
			}
			if name == "context" && base.DialTLSContext == nil || name == "legacy" && base.DialTLS == nil { //nolint:staticcheck // Legacy hooks must remain unchanged on the original.
				t.Error("original TLS hook changed")
			}
			unchanged, err := vaultTransport("")
			if err != nil || unchanged != base || http.DefaultTransport != base {
				t.Fatalf("empty CA transport = %v, %v", unchanged, err)
			}
		})
	}
}

func TestVaultCAInvalidFileDiagnostic(t *testing.T) {
	_, err := vaultRoots(filepath.Join(t.TempDir(), "sensitive-path-canary"))
	const want = "vault ca_file is unreadable, unsafe, oversized or not a regular PEM bundle"
	if errs.CodeOf(err) != errs.Config || err.Error() != want {
		t.Fatalf("vaultRoots = %v; want Config (3), %q", err, want)
	}
}

func assertCAConfigError(t *testing.T, name string) {
	t.Helper()
	_, err := vaultRoots(name)
	if errs.CodeOf(err) != errs.Config {
		t.Fatalf("vaultRoots = %v", err)
	}
	if strings.Contains(err.Error(), name) {
		t.Fatalf("CA path leaked: %v", err)
	}
}

func TestVaultCASelectedBackendOnly(t *testing.T) {
	server, bundle := caFixture(t, "localhost")
	o := vaultOptions("https://unused.invalid", time.Second)
	o.Vaults[DefaultBackend] = Backend{Address: "https://unused.invalid", CAFile: "missing-unused-ca"}
	o.Vaults["private"] = Backend{Address: server.URL, CAFile: writeCA(t, bundle)}
	value, err := Expand("token", "{{vault.private:kv/item#token}}", o)
	if err != nil || value != "private-ca-value" {
		t.Fatalf("named backend = %q, %v", value, err)
	}
}

func TestVaultCAEnforcesTargetHostname(t *testing.T) {
	server, bundle := caFixture(t, "wrong.invalid")
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	base := original.(*http.Transport).Clone()
	base.TLSClientConfig = &tls.Config{InsecureSkipVerify: true, ServerName: "wrong.invalid"} //nolint:gosec // Tests must reject inherited insecure defaults.
	http.DefaultTransport = base
	o := vaultOptions(server.URL, time.Second)
	b := o.Vaults[DefaultBackend]
	b.CAFile = writeCA(t, bundle)
	o.Vaults[DefaultBackend] = b
	if _, err := Expand("token", "{{vault:kv/item#token}}", o); errs.CodeOf(err) != errs.Upstream {
		t.Fatalf("wrong hostname = %v", err)
	}
	if !base.TLSClientConfig.InsecureSkipVerify || base.TLSClientConfig.ServerName != "wrong.invalid" {
		t.Fatal("global TLS settings changed")
	}
}

type caRoundTripper struct{}

func (caRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":{"data":{"token":"custom-transport"}}}`))}, nil
}

func TestVaultCAKeepsCustomTransportWithoutCA(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = caRoundTripper{}
	o := vaultOptions("https://vault.invalid", time.Second)
	value, err := Expand("token", "{{vault:kv/item#token}}", o)
	if err != nil || value != "custom-transport" {
		t.Fatalf("custom transport = %q, %v", value, err)
	}
	_, bundle := caFixture(t, "localhost")
	b := o.Vaults[DefaultBackend]
	b.CAFile = writeCA(t, bundle)
	o.Vaults[DefaultBackend] = b
	if _, err := Expand("token", "{{vault:kv/item#token}}", o); errs.CodeOf(err) != errs.Config {
		t.Fatalf("custom CA transport = %v", err)
	}
}
