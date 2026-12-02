package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssetVersion(t *testing.T) {
	cases := []struct{ in, want string }{
		{"v0.12.0", "v0.12.0"},
		{"test/release-1", "test-release-1"},
		{"v1.0.0-rc.1", "v1.0.0-rc.1"},
		{"release 2", "release-2"},
		{"v1_beta", "v1_beta"},
	}
	for _, c := range cases {
		got, err := assetVersion(c.in)
		if err != nil {
			t.Fatalf("assetVersion(%q): %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("assetVersion(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"", ".hidden"} {
		if _, err := assetVersion(bad); err == nil {
			t.Fatalf("assetVersion(%q) should fail", bad)
		}
	}
}

func TestExpectedNames(t *testing.T) {
	names := expectedNames("v0.12.0")
	if len(names) != 20 {
		t.Fatalf("expected 20 archive names, got %d: %v", len(names), names)
	}
	seen := map[string]bool{}
	var windows, unix int
	for _, n := range names {
		if seen[n] {
			t.Fatalf("duplicate asset name %q", n)
		}
		seen[n] = true
		switch {
		case strings.HasSuffix(n, ".zip"):
			windows++
			if !strings.Contains(n, "-windows-amd64.zip") {
				t.Fatalf("unexpected zip asset %q", n)
			}
		case strings.HasSuffix(n, ".tar.gz"):
			unix++
		default:
			t.Fatalf("asset %q has no known extension", n)
		}
	}
	if windows != 4 || unix != 16 {
		t.Fatalf("want 4 zips and 16 tarballs, got %d and %d", windows, unix)
	}
	want := "jget-v0.12.0-darwin-arm64.tar.gz"
	if !seen[want] {
		t.Fatalf("missing %q in %v", want, names)
	}
}

func TestLdflags(t *testing.T) {
	k := kitesurf{
		imageName:   "ghcr.io/cloudflare/kitesurf",
		imageDigest: "sha256:" + strings.Repeat("a", 64),
		version:     "2026.11.11",
		ref:         "ghcr.io/cloudflare/kitesurf@sha256:" + strings.Repeat("a", 64),
	}
	got, err := ldflagsFor("jget", "v1.0.0", k)
	if err != nil {
		t.Fatalf("ldflagsFor(jget): %v", err)
	}
	for _, want := range []string{
		"-X " + modulePath + "/jget/internal/cli.version=v1.0.0",
		"-X " + modulePath + "/jget/internal/cli.kitesurfDigest=" + k.imageDigest,
		"-X " + modulePath + "/jget/internal/cli.kitesurfVersion=" + k.version,
		"-X " + modulePath + "/jget/internal/cli.kitesurfRef=" + k.ref,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("ldflags missing %q in %q", want, got)
		}
	}

	got, err = ldflagsFor("jmmail", "v1.0.0", k)
	if err != nil {
		t.Fatalf("ldflagsFor(jmmail): %v", err)
	}
	if want := "-X " + modulePath + "/jmmail/internal/cli.Version=v1.0.0"; got != want {
		t.Fatalf("jmmail ldflags = %q, want %q", got, want)
	}

	if _, err := ldflagsFor("jget", "v1.0.0", kitesurf{}); err == nil {
		t.Fatal("jget ldflags without kitesurf values should fail")
	}
	if _, err := ldflagsFor("nope", "v1.0.0", k); err == nil {
		t.Fatal("unknown tool should fail")
	}
}

func TestExpectLine(t *testing.T) {
	cases := []struct{ tool, want string }{
		{"jmdb", "jmdb version v1.2.3"},
		{"jmmail", "jmmail version v1.2.3"},
		{"jconf", "jconf version v1.2.3"},
		{"jget", "jget v1.2.3"},
	}
	for _, c := range cases {
		got, err := expectLine(c.tool, "v1.2.3")
		if err != nil {
			t.Fatalf("expectLine(%q): %v", c.tool, err)
		}
		if got != c.want {
			t.Fatalf("expectLine(%q) = %q, want %q", c.tool, got, c.want)
		}
	}
}

const goodKitesurf = `
rec {
  imageName = "ghcr.io/cloudflare/kitesurf";
  imageDigest = "sha256:ea0f4459d6e268c3cdd4d511423cf3f413d803e7edb0a63a62e2fae2f5223244";

  # KITESURF_VERSION of that digest, read from the image config, not from a tag.
  version = "2026.11.11";

  # Single-file pack of a multi-arch index; smolvm picks the host platform.
  ref = "${imageName}@${imageDigest}";
}
`

func TestParseKitesurf(t *testing.T) {
	k, err := parseKitesurf([]byte(goodKitesurf))
	if err != nil {
		t.Fatalf("parseKitesurf: %v", err)
	}
	if k.imageName != "ghcr.io/cloudflare/kitesurf" {
		t.Fatalf("imageName = %q", k.imageName)
	}
	if k.version != "2026.11.11" {
		t.Fatalf("version = %q", k.version)
	}
	if k.ref != k.imageName+"@"+k.imageDigest {
		t.Fatalf("ref = %q", k.ref)
	}

	bad := map[string]string{
		"missing version":   strings.Replace(goodKitesurf, `  version = "2026.11.11";`, "", 1),
		"bad digest":        strings.Replace(goodKitesurf, "sha256:ea0f", "sha256:zzzz", 1),
		"rewritten ref":     strings.Replace(goodKitesurf, `ref = "${imageName}@${imageDigest}";`, `ref = "${imageName}:latest";`, 1),
		"duplicate version": strings.Replace(goodKitesurf, `version = "2026.11.11";`, "version = \"1\";\n  version = \"2\";", 1),
	}
	for name, src := range bad {
		if _, err := parseKitesurf([]byte(src)); err == nil {
			t.Fatalf("parseKitesurf(%s) should fail", name)
		}
	}
}

func TestChecksumsSetCheck(t *testing.T) {
	dir := t.TempDir()
	names := expectedNames("v9.9.9")
	for i, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte{byte(i)}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writeChecksums(dir, "v9.9.9"); err != nil {
		t.Fatalf("writeChecksums: %v", err)
	}
	if err := verifyChecksums(dir); err != nil {
		t.Fatalf("verifyChecksums: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := writeChecksums(dir, "v9.9.9"); err == nil {
		t.Fatal("an extra file must fail the set check")
	}
	if err := os.Remove(filepath.Join(dir, "extra.txt")); err != nil {
		t.Fatal(err)
	}

	missing := names[0]
	if err := os.Remove(filepath.Join(dir, missing)); err != nil {
		t.Fatal(err)
	}
	if _, err := writeChecksums(dir, "v9.9.9"); err == nil {
		t.Fatalf("a missing asset (%s) must fail the set check", missing)
	}
}

func TestVerifyChecksumsDetectsTamper(t *testing.T) {
	dir := t.TempDir()
	for _, n := range expectedNames("v1.0.0") {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("payload"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writeChecksums(dir, "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, expectedNames("v1.0.0")[3])
	if err := os.WriteFile(target, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyChecksums(dir); err == nil {
		t.Fatal("verifyChecksums must fail after a file changed")
	}
}
