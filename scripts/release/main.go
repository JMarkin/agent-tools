// Command release holds the release decisions that can be wrong: how a tag
// becomes an asset name, which ldflags each tool needs, and what a complete
// asset set is. The shell scripts around it only orchestrate platforms.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	modulePath    = "git.jmarkin.ru/jmarkin/agent-tools"
	checksumsName = "checksums-sha256.txt"
)

// tool is one executable the release ships.
type tool struct {
	name string
	// versionVar is the ldflags variable name inside the tool's cli package.
	versionVar string
	// probe prints the version line; args are passed through as-is.
	probe []string
	// expect is the fmt pattern of the whole version line, args: version.
	expect string
	// needsKitesurf means the binary stamps jget's engine identity.
	needsKitesurf bool
}

var tools = []tool{
	{name: "jmdb", versionVar: "Version", probe: []string{"--version"}, expect: "%s version %s"},
	{name: "jmmail", versionVar: "Version", probe: []string{"--version"}, expect: "%s version %s"},
	{name: "jconf", versionVar: "version", probe: []string{"--version"}, expect: "%s version %s"},
	{name: "jget", versionVar: "version", probe: []string{"version"}, expect: "%s %s", needsKitesurf: true},
}

// platform is one build row. Windows is amd64 only: the pinned engine ships no
// prebuilt Windows arm64 C API, and no test covers that combination.
type platform struct {
	goos   string
	goarch string
	ext    string
}

var platforms = []platform{
	{"linux", "amd64", ".tar.gz"},
	{"linux", "arm64", ".tar.gz"},
	{"darwin", "amd64", ".tar.gz"},
	{"darwin", "arm64", ".tar.gz"},
	{"windows", "amd64", ".zip"},
}

func findTool(name string) (tool, error) {
	for _, t := range tools {
		if t.name == name {
			return t, nil
		}
	}
	return tool{}, fmt.Errorf("unknown tool %q", name)
}

var unsafeAssetChars = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// assetVersion turns a tag into the filesystem-safe segment used in asset names.
// The version stamped inside the binary stays the raw tag.
func assetVersion(tag string) (string, error) {
	if tag == "" {
		return "", errors.New("empty version")
	}
	safe := unsafeAssetChars.ReplaceAllString(strings.ReplaceAll(tag, "/", "-"), "-")
	if safe == "" || strings.HasPrefix(safe, ".") {
		return "", fmt.Errorf("version %q has no usable asset form", tag)
	}
	return safe, nil
}

func expectedNames(version string) []string {
	names := make([]string, 0, len(tools)*len(platforms))
	for _, t := range tools {
		for _, p := range platforms {
			names = append(names, fmt.Sprintf("%s-%s-%s-%s%s", t.name, version, p.goos, p.goarch, p.ext))
		}
	}
	return names
}

func expectLine(toolName, version string) (string, error) {
	t, err := findTool(toolName)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(t.expect, t.name, version), nil
}

// kitesurf is jget's engine image identity, stamped through ldflags.
type kitesurf struct {
	imageName   string
	imageDigest string
	version     string
	ref         string
}

var (
	assignRe = regexp.MustCompile(`^\s*(imageName|imageDigest|version)\s*=\s*"([^"]+)";\s*$`)
	refRe    = regexp.MustCompile(`^\s*ref\s*=\s*"\$\{imageName\}@\$\{imageDigest\}";\s*$`)
	digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// parseKitesurf reads the nix file that names the engine image, so CI does not
// need Nix and a rewritten file fails instead of stamping "unknown".
func parseKitesurf(data []byte) (kitesurf, error) {
	values := map[string]string{}
	var refSeen bool
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := scanner.Text()
		if refRe.MatchString(line) {
			refSeen = true
			continue
		}
		m := assignRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if _, dup := values[m[1]]; dup {
			return kitesurf{}, fmt.Errorf("duplicate %s in kitesurf image", m[1])
		}
		values[m[1]] = m[2]
	}
	if err := scanner.Err(); err != nil {
		return kitesurf{}, err
	}
	for _, key := range []string{"imageName", "imageDigest", "version"} {
		if values[key] == "" {
			return kitesurf{}, fmt.Errorf("missing %s in kitesurf image", key)
		}
	}
	if !digestRe.MatchString(values["imageDigest"]) {
		return kitesurf{}, fmt.Errorf("imageDigest %q is not a sha256 digest", values["imageDigest"])
	}
	if !refSeen {
		return kitesurf{}, errors.New(`ref is not the literal "${imageName}@${imageDigest}" expression`)
	}
	k := kitesurf{
		imageName:   values["imageName"],
		imageDigest: values["imageDigest"],
		version:     values["version"],
	}
	k.ref = k.imageName + "@" + k.imageDigest
	return k, nil
}

func ldflagsFor(toolName, version string, k kitesurf) (string, error) {
	t, err := findTool(toolName)
	if err != nil {
		return "", err
	}
	if version == "" {
		return "", errors.New("empty version")
	}
	base := modulePath + "/" + t.name + "/internal/cli."
	flags := []string{"-X " + base + t.versionVar + "=" + version}
	if t.needsKitesurf {
		if k.imageDigest == "" || k.version == "" || k.ref == "" {
			return "", errors.New("jget needs the kitesurf image identity")
		}
		flags = append(flags,
			"-X "+base+"kitesurfDigest="+k.imageDigest,
			"-X "+base+"kitesurfVersion="+k.version,
			"-X "+base+"kitesurfRef="+k.ref,
		)
	}
	return strings.Join(flags, " "), nil
}

// writeChecksums refuses any set other than the expected archives, then writes
// and self-verifies checksums-sha256.txt.
func writeChecksums(dir, version string) (string, error) {
	found, err := archiveSet(dir, version)
	if err != nil {
		return "", err
	}
	var buf strings.Builder
	for _, name := range found {
		sum, err := hashFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&buf, "%s  %s\n", sum, name)
	}
	path := filepath.Join(dir, checksumsName)
	if err := os.WriteFile(path, []byte(buf.String()), 0o600); err != nil {
		return "", err
	}
	if err := verifyChecksums(dir); err != nil {
		return "", err
	}
	return path, nil
}

// archiveSet returns the sorted archive names in dir, and fails when the set is
// not exactly the expected one.
func archiveSet(dir, version string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	expected := map[string]bool{}
	for _, n := range expectedNames(version) {
		expected[n] = true
	}
	var found, missing []string
	for _, e := range entries {
		if e.IsDir() || e.Name() == checksumsName {
			continue
		}
		if !expected[e.Name()] {
			return nil, fmt.Errorf("unexpected file in release set: %s", e.Name())
		}
		delete(expected, e.Name())
		found = append(found, e.Name())
	}
	for n := range expected {
		missing = append(missing, n)
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("release set is missing %d archives: %s",
			len(missing), strings.Join(missing, ", "))
	}
	sort.Strings(found)
	return found, nil
}

// verifyChecksums re-hashes every listed file and rejects a mismatch.
func verifyChecksums(dir string) error {
	path := filepath.Join(dir, checksumsName)
	data, err := os.ReadFile(path) //nolint:gosec // the directory is the caller's own archive set
	if err != nil {
		return err
	}
	lines := 0
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "  ", 2)
		if len(parts) != 2 {
			return fmt.Errorf("malformed checksum line: %q", line)
		}
		lines++
		sum, err := hashFile(filepath.Join(dir, parts[1]))
		if err != nil {
			return err
		}
		if sum != parts[0] {
			return fmt.Errorf("%s: digest mismatch", parts[1])
		}
	}
	if lines == 0 {
		return fmt.Errorf("%s lists no archives", checksumsName)
	}
	return nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // the path is one this command just wrote
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

// options carries every subcommand flag; each subcommand reads only its own.
type options struct {
	version  string
	file     string
	dir      string
	tool     string
	kDigest  string
	kVersion string
	kRef     string
}

func parseOptions(cmd string, rest []string) (options, error) {
	var o options
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.version, "version", "", "release tag")
	fs.StringVar(&o.file, "file", "", "path to a nix file")
	fs.StringVar(&o.dir, "dir", "", "directory holding the archives")
	fs.StringVar(&o.tool, "tool", "", "tool name")
	fs.StringVar(&o.kDigest, "kitesurf-digest", "", "engine image digest")
	fs.StringVar(&o.kVersion, "kitesurf-version", "", "engine image version")
	fs.StringVar(&o.kRef, "kitesurf-ref", "", "engine image ref")
	return o, fs.Parse(rest)
}

// commands dispatches one subcommand; each entry is small enough to read alone.
var commands = map[string]func(options, io.Writer) error{
	"kitesurf":         printKitesurf,
	"asset-version":    printAssetVersion,
	"names":            printNames,
	"ldflags":          printLdflags,
	"expect":           printExpect,
	"checksums":        printChecksums,
	"verify-checksums": verifyChecksumFile,
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: release <kitesurf|asset-version|names|ldflags|expect|checksums|verify-checksums> [flags]")
	}
	cmd := args[0]
	o, err := parseOptions(cmd, args[1:])
	if err != nil {
		return err
	}
	handler, ok := commands[cmd]
	if !ok {
		return fmt.Errorf("unknown subcommand %q", cmd)
	}
	return handler(o, out)
}

func printAssetVersion(o options, out io.Writer) error {
	safe, err := assetVersion(o.version)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, safe)
	return nil
}

func printNames(o options, out io.Writer) error {
	safe, err := assetVersion(o.version)
	if err != nil {
		return err
	}
	for _, n := range expectedNames(safe) {
		fmt.Fprintln(out, n)
	}
	return nil
}

func printLdflags(o options, out io.Writer) error {
	k := kitesurf{imageDigest: o.kDigest, version: o.kVersion, ref: o.kRef}
	flags, err := ldflagsFor(o.tool, o.version, k)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, flags)
	return nil
}

func printExpect(o options, out io.Writer) error {
	line, err := expectLine(o.tool, o.version)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, line)
	return nil
}

func printChecksums(o options, out io.Writer) error {
	safe, err := assetVersion(o.version)
	if err != nil {
		return err
	}
	path, err := writeChecksums(o.dir, safe)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, path)
	return nil
}

func verifyChecksumFile(o options, _ io.Writer) error {
	return verifyChecksums(o.dir)
}

func printKitesurf(o options, out io.Writer) error {
	data, err := os.ReadFile(o.file) //nolint:gosec // the path is the caller's --file argument
	if err != nil {
		return err
	}
	k, err := parseKitesurf(data)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "image_name=%s\nimage_digest=%s\nversion=%s\nref=%s\n",
		k.imageName, k.imageDigest, k.version, k.ref)
	return nil
}
