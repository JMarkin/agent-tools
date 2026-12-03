package client

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// guardFor builds a guard the way the cli does, with the declared origins.
func guardFor(t *testing.T, origins ...string) *Guard {
	t.Helper()
	guard, err := NewGuard(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	guard.AllowOrigins(origins)
	return guard
}

// TestGuardRefusesUndeclaredPrivateRanges covers FR-015 for a plain guard: no
// declaration, no private address.
func TestGuardRefusesUndeclaredPrivateRanges(t *testing.T) {
	t.Parallel()
	guard := guardFor(t)
	cases := []struct {
		ip      string
		blocked bool
	}{
		{ip: "127.0.0.1", blocked: true},
		{ip: "127.0.0.2", blocked: true},
		{ip: "10.1.2.3", blocked: true},
		{ip: "172.20.0.1", blocked: true},
		{ip: "192.168.1.5", blocked: true},
		{ip: "169.254.169.254", blocked: true},
		{ip: "::1", blocked: true},
		{ip: "fd00::1", blocked: true},
		{ip: "93.184.216.34"},
		{ip: "2606:2800:220:1::1"},
	}
	for _, tc := range cases {
		err := guard.Check(net.ParseIP(tc.ip))
		if tc.blocked && errs.CodeOf(err) != errs.Blocked {
			t.Fatalf("%s: err = %v, want blocked", tc.ip, err)
		}
		if !tc.blocked && err != nil {
			t.Fatalf("%s: err = %v, want nil", tc.ip, err)
		}
	}
}

// TestGuardAllowlistPermitsOneRange keeps the explicit CIDR escape working.
func TestGuardAllowlistPermitsOneRange(t *testing.T) {
	t.Parallel()
	guard, err := NewGuard(false, []string{"10.1.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if err := guard.Check(net.ParseIP("10.1.2.3")); err != nil {
		t.Fatalf("allowlisted range refused: %v", err)
	}
	if err := guard.Check(net.ParseIP("10.1.3.3")); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("range outside the allowlist: err = %v, want blocked", err)
	}
}

// TestGuardDeclaredOriginIsReachable covers FR-015 on the guard: the declared
// origin passes, and no other private host or port of it does.
func TestGuardDeclaredOriginIsReachable(t *testing.T) {
	t.Parallel()
	guard := guardFor(t, "https://127.0.0.1:8443")
	cases := []struct {
		raw     string
		blocked bool
	}{
		{raw: "https://127.0.0.1:8443/api/v4/projects"},
		{raw: "https://127.0.0.1:8443/owner/repo/blob/main/a.md"},
		{raw: "https://127.0.0.1:9443/api/v4/projects", blocked: true},
		{raw: "https://127.0.0.2:8443/api/v4/projects", blocked: true},
		{raw: "https://10.0.0.5:8443/api/v4/projects", blocked: true},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		err = guard.CheckURL(context.Background(), u)
		if tc.blocked && errs.CodeOf(err) != errs.Blocked {
			t.Fatalf("%s: err = %v, want blocked", tc.raw, err)
		}
		if !tc.blocked && err != nil {
			t.Fatalf("%s: err = %v, want nil", tc.raw, err)
		}
	}
	// The exemption is the named origin, not the address: a bare address check
	// stays strict, so an undeclared host resolving there is still refused.
	if err := guard.Check(net.ParseIP("127.0.0.1")); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("Check on a declared address = %v, want blocked", err)
	}
}

// TestGuardControlTrustsOnlyRecordedPeers covers the impersonated transport, where
// the dialer hands the guard an address and no name: a peer passes only after the
// guard itself resolved a declared origin to it.
func TestGuardControlTrustsOnlyRecordedPeers(t *testing.T) {
	t.Parallel()
	guard := guardFor(t, "https://127.0.0.1:8443")
	if err := guard.Control("tcp", "127.0.0.1:8443", nil); err != nil {
		t.Fatalf("declared peer refused: %v", err)
	}
	if err := guard.Control("tcp", "127.0.0.1:9443", nil); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("undeclared port: err = %v, want blocked", err)
	}
	if err := guard.Control("tcp", "127.0.0.2:8443", nil); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("undeclared host: err = %v, want blocked", err)
	}
	if err := guard.Control("tcp", "not-an-address", nil); err == nil {
		t.Fatal("control accepted an unparsable peer")
	}

	// A declared name proves itself through the address the guard recorded while
	// resolving that name, never through a fresh lookup at Control time.
	named := guardFor(t, "https://localhost:8443")
	if err := named.Control("tcp", "127.0.0.1:8443", nil); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("unrecorded peer of a declared name: err = %v, want blocked", err)
	}
	if err := named.CheckURL(context.Background(), mustURL(t, "https://localhost:8443/x")); err != nil {
		t.Fatalf("declared name refused: %v", err)
	}
	if err := named.Control("tcp", "127.0.0.1:8443", nil); err != nil {
		t.Fatalf("recorded peer of a declared name refused: %v", err)
	}
	if err := named.Control("tcp", "127.0.0.2:8443", nil); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("foreign peer on a recorded port: err = %v, want blocked", err)
	}
	if err := named.Control("tcp", "127.0.0.1:9443", nil); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("recorded peer on an undeclared port: err = %v, want blocked", err)
	}
}

// mustURL parses a fixture URL or stops the test.
func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}

// TestGuardDialReachesTheDeclaredOrigin covers the plain transport, where the
// guard owns the dial and sees the name.
func TestGuardDialReachesTheDeclaredOrigin(t *testing.T) {
	t.Parallel()
	reached := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
	}))
	defer srv.Close()

	fetch := func(guard *Guard) error {
		c, err := New(Options{Timeout: time.Second, Guard: guard})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Get(context.Background(), srv.URL, nil)
		return err
	}
	if err := fetch(guardFor(t, srv.URL)); err != nil {
		t.Fatalf("declared loopback refused: %v", err)
	}
	if !reached {
		t.Fatal("the declared request never reached the server")
	}
	reached = false
	if err := fetch(guardFor(t)); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("undeclared loopback: err = %v, want blocked", err)
	}
	if reached {
		t.Fatal("the undeclared request reached the server")
	}
}

// TestGuardDialRefusesAForeignNameForADeclaredAddress covers F2: a declaration
// covers one name, so another name that resolves to the declared address is not
// the declaration and keeps the private-range refusal.
func TestGuardDialRefusesAForeignNameForADeclaredAddress(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()

	client, err := New(Options{Timeout: time.Second, Guard: guardFor(t, srv.URL)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(context.Background(), srv.URL, nil); err != nil {
		t.Fatalf("declared address refused: %v", err)
	}

	foreign := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	if _, err := client.Get(context.Background(), foreign, nil); errs.CodeOf(err) != errs.Blocked {
		t.Fatalf("a foreign name for the declared address: err = %v, want blocked", err)
	}
}

// TestGuardRefusesEmbeddedTransitionAddresses covers FR-002: a transition wrapper
// must not hide an address the policy already refuses, and a public payload stays
// allowed so legitimate NAT64 egress keeps working.
func TestGuardRefusesEmbeddedTransitionAddresses(t *testing.T) {
	t.Parallel()
	guard := guardFor(t)
	cases := []struct {
		name    string
		ip      string
		blocked bool
	}{
		{"NAT64 well-known loopback", "64:ff9b::7f00:1", true},
		{"NAT64 well-known private", "64:ff9b::a00:5", true},
		{"NAT64 well-known public", "64:ff9b::5db8:d822", false},
		{"NAT64 local-use loopback", "64:ff9b:1::7f00:1", true},
		{"NAT64 local-use private", "64:ff9b:1::a00:5", true},
		{"NAT64 local-use public", "64:ff9b:1::5db8:d822", false},
		// RFC 6052 s2.2 puts a /48 prefix's IPv4 at bits 48-63 and 72-87, RFC 8215
		// s5 mandates no position: a private payload must not pass in either layout.
		{"NAT64 local-use private, RFC 6052 /48 layout", "64:ff9b:1:a00:0:500::", true},
		{"6to4 loopback", "2002:7f00:1::1", true},
		{"6to4 private", "2002:a00:5::1", true},
		{"6to4 public", "2002:5db8:d822::1", false},
		{"Teredo loopback", "2001:0:4136:e378:8000:63bf:80ff:fffe", true},
		{"Teredo private", "2001:0:4136:e378:8000:63bf:f5ff:fffa", true},
		{"Teredo public", "2001:0:4136:e378:8000:63bf:a247:27dd", false},
		{"IPv4-mapped loopback", "::ffff:127.0.0.1", true},
		{"IPv4-mapped private", "::ffff:10.0.0.5", true},
		{"IPv4-mapped public", "::ffff:93.184.216.34", false},
		{"plain global unicast", "2606:2800:220:1::1", false},
		{"plain global unicast, similar prefix", "2001:4860:4860::8888", false},
	}
	for _, tc := range cases {
		err := guard.Check(net.ParseIP(tc.ip))
		if tc.blocked && errs.CodeOf(err) != errs.Blocked {
			t.Fatalf("%s (%s): err = %v, want blocked", tc.name, tc.ip, err)
		}
		if !tc.blocked && err != nil {
			t.Fatalf("%s (%s): err = %v, want nil", tc.name, tc.ip, err)
		}
	}
}
