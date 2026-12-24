package cli

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/output"
)

// run is one ExecuteArgs call with captured streams.
func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = ExecuteArgs(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// hit is one request the fake instance received, below the /rest/api prefix.
type hit struct {
	method string
	path   string
	query  url.Values
	body   []byte
}

// canned is a fake instance: respond decides each answer, seen records every request.
type canned struct {
	respond func(w http.ResponseWriter, r *http.Request)
	mu      sync.Mutex
	seen    []hit
}

func (c *canned) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	c.seen = append(c.seen, hit{
		method: r.Method,
		path:   strings.TrimPrefix(r.URL.Path, "/rest/api"),
		query:  r.URL.Query(),
		body:   raw,
	})
	c.mu.Unlock()
	c.respond(w, r)
}

// requests returns the requests received so far.
func (c *canned) requests() []hit {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]hit(nil), c.seen...)
}

// isolateWithServer points the config at a fake instance; the token stays in the environment.
func isolateWithServer(t *testing.T, handler http.Handler) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	path := filepath.Join(t.TempDir(), "config.toml")
	body := fmt.Sprintf("default = \"unit\"\n\n[targets.unit]\nurl = %q\ntimeout = \"5s\"\n", srv.URL)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv(config.EnvPath, path)
	t.Setenv("JCONF_UNIT_TOKEN", "s3cr3t")
}

// newCanned starts a fake instance and wires the config to it.
func newCanned(t *testing.T, respond func(w http.ResponseWriter, r *http.Request)) *canned {
	t.Helper()
	c := &canned{respond: respond}
	isolateWithServer(t, c)
	return c
}

type mutablePage struct {
	*canned
	version atomic.Int32
	status  atomic.Int32
}

func largePage(t *testing.T) *mutablePage {
	t.Helper()
	t.Chdir(t.TempDir())
	p := &mutablePage{}
	p.version.Store(7)
	body := "<h1>Deploy</h1><p>" + strings.Repeat("x", 100_000) + "</p><p>Last line</p>"
	p.canned = newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		if status := p.status.Load(); status != 0 {
			failJSON(w, int(status), "unavailable")
			return
		}
		v := int(p.version.Load())
		if !strings.Contains(r.URL.Query().Get("expand"), "body.storage") {
			writeJSON(w, fmt.Sprintf(`{"id":"123","title":"Runbook","space":{"key":"DEV"},"version":{"number":%d}}`, v))
			return
		}
		writeJSON(w, answerPage("123", "Runbook", body, v))
	})
	return p
}

func TestLargePageFixture(t *testing.T) {
	p := largePage(t)
	code, out, _ := run(t, "page", "get", "123", "--max-bytes", "0")
	if code != 0 || len(p.requests()) != 1 || len(out) < 100_000 {
		t.Fatalf("exit %d, requests %d, bytes %d", code, len(p.requests()), len(out))
	}
	wantContains(t, "page", out, "version=7", "Last line")
}

// writeJSON answers with one canned JSON body.
func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

// failJSON answers with one status and a JSON error body.
func failJSON(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `{"message":%q}`, message)
}

// fixture answers one canned body per path, as returned by paths.
func fixture(bodies map[string]string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodies[strings.TrimPrefix(r.URL.Path, "/rest/api")]
		if !ok {
			failJSON(w, http.StatusNotFound, "no such page")
			return
		}
		writeJSON(w, body)
	}
}

// pageFixture is the wire shape of one page read; body is storage XHTML.
func pageFixture(id, title, body string) string {
	return fmt.Sprintf(`{"id":%q,"title":%q,"space":{"key":"DEV"},"ancestors":[{"id":"9"}],`+
		`"version":{"number":7,"when":"2026-11-30T13:00:00Z"},`+
		`"history":{"lastUpdated":{"when":"2026-11-30T13:00:00Z"}},`+
		`"body":{"storage":{"value":%q}},`+
		`"metadata":{"labels":{"results":[{"name":"ops","prefix":"global"}]}},`+
		`"_links":{"base":"https://wiki.example.com","webui":"/spaces/DEV/pages/%s/Runbook"}}`,
		id, title, body, id)
}

// rowFixture is one listing row: id, title, version and the ancestor chain.
func rowFixture(id, title string, ancestors ...string) string {
	chain := make([]string, len(ancestors))
	for i, ancestor := range ancestors {
		chain[i] = fmt.Sprintf(`{"id":%q}`, ancestor)
	}
	return fmt.Sprintf(`{"id":%q,"title":%q,"space":{"key":"DEV"},"ancestors":[%s],`+
		`"version":{"number":3,"when":"2026-11-30T13:00:00Z"},`+
		`"_links":{"base":"https://wiki.example.com","webui":"/spaces/DEV/pages/%s/%s"}}`,
		id, title, strings.Join(chain, ","), id, title)
}

// listFixture wraps rows into one v1 list answer; next is the _links.next link.
func listFixture(rows []string, start int, next string) string {
	links := ""
	if next != "" {
		links = fmt.Sprintf(`,"_links":{"next":%q}`, next)
	}
	return fmt.Sprintf(`{"results":[%s],"start":%d,"limit":%d,"size":%d%s}`,
		strings.Join(rows, ","), start, len(rows), len(rows), links)
}

// wantContains fails unless got holds every fragment.
func wantContains(t *testing.T, what, got string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(got, fragment) {
			t.Fatalf("%s = %q, want it to contain %q", what, got, fragment)
		}
	}
}

// wantMissing fails if got holds any fragment.
func wantMissing(t *testing.T, what, got string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if strings.Contains(got, fragment) {
			t.Fatalf("%s = %q, want it to miss %q", what, got, fragment)
		}
	}
}

// TestFailureDiagnosticsCarryNoToken covers FR-001: an instance that echoes the
// bearer token back must not get it into either stream, in any format.
func TestFailureDiagnosticsCarryNoToken(t *testing.T) {
	const token = "sentinel-token-0123"
	for _, format := range []string{output.Text, output.JSON, output.JSONL} {
		t.Run(format, func(t *testing.T) {
			newCanned(t, func(w http.ResponseWriter, r *http.Request) {
				failJSON(w, http.StatusInternalServerError, "rejected bearer "+r.Header.Get("Authorization"))
			})
			t.Setenv("JCONF_UNIT_TOKEN", token)

			code, stdout, stderr := run(t, "page", "get", "1", "-f", format)
			if code != int(errs.Upstream) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.Upstream, stderr)
			}
			wantMissing(t, "stdout", stdout, token)
			wantMissing(t, "stderr", stderr, token)
			wantContains(t, "stderr", stderr, "500", "rejected bearer")
		})
	}
}

// TestPreConfigFailureScrubsURLUserinfo covers FR-001/R2: an error raised before the
// config loads carries no configured token, but it can carry the command line's URL.
func TestPreConfigFailureScrubsURLUserinfo(t *testing.T) {
	const password = "s3cret-speak-friend"
	t.Setenv(config.EnvPath, filepath.Join(t.TempDir(), "absent.toml"))

	code, stdout, stderr := run(t, "page", "get", "https://agent:"+password+"@wiki.example.com/nope")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantMissing(t, "stdout", stdout, password)
	wantMissing(t, "stderr", stderr, password)
	wantContains(t, "stderr", stderr, "https://***@wiki.example.com/nope")
}

func TestBareInvocationIsUsage(t *testing.T) {
	code, stdout, stderr := run(t)
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if !strings.Contains(stdout, "Usage:") {
		t.Fatalf("no help on an empty call: %q", stdout)
	}
}

func TestUnknownCommandIsUsage(t *testing.T) {
	code, _, stderr := run(t, "nosuch")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if !strings.Contains(stderr, "unknown command") {
		t.Fatalf("stderr = %q", stderr)
	}
}

// TestRootListsResourceGroups covers the help contract: root names its groups.
func TestRootListsResourceGroups(t *testing.T) {
	code, stdout, stderr := run(t, "--help")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "help", stdout, "page", "search")
}

// TestMissingConfigIsConfigError covers the documented exit code for an unreadable config.
func TestMissingConfigIsConfigError(t *testing.T) {
	t.Setenv(config.EnvPath, filepath.Join(t.TempDir(), "absent.toml"))
	code, stdout, stderr := run(t, "page", "get", "1")
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Config, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "no config at")
}

// TestUnknownTargetIsUsage covers FR-003: an unknown target names the configured ones.
func TestUnknownTargetIsUsage(t *testing.T) {
	newCanned(t, fixture(nil))
	code, _, stderr := run(t, "page", "get", "1", "--target", "other")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantContains(t, "stderr", stderr, "unknown target", "unit")
}

// TestUnknownFlagIsUsage covers the flag error path every command inherits.
func TestUnknownFlagIsUsage(t *testing.T) {
	newCanned(t, fixture(nil))
	code, _, stderr := run(t, "page", "get", "1", "--nope")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantContains(t, "stderr", stderr, "unknown flag")
}

// readCommands is every US1 command that takes a page reference.
func readCommands(ref string) map[string][]string {
	return map[string][]string{
		"get":          {"page", "get", ref},
		"children":     {"page", "children", ref},
		"history":      {"page", "history", ref},
		"diff":         {"page", "diff", ref, "--from", "1", "--to", "2"},
		"restrictions": {"page", "restrictions", "get", ref},
	}
}

// TestReadCommandsRejectBadReferences covers the US1 checkpoint: junk exits 2, no request.
func TestReadCommandsRejectBadReferences(t *testing.T) {
	for name, args := range readCommands("nonsense") {
		t.Run(name, func(t *testing.T) {
			c := newCanned(t, fixture(nil))
			code, stdout, stderr := run(t, args...)
			if code != int(errs.Usage) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty on a failure", stdout)
			}
			if got := c.requests(); len(got) != 0 {
				t.Fatalf("requests = %v, want none", got)
			}
		})
	}
}

// TestReadCommandsReportMissingPage covers the US1 checkpoint: a 404 exits 4.
func TestReadCommandsReportMissingPage(t *testing.T) {
	reads := readCommands("1")
	reads["search"] = []string{"search", "deploy"}
	for name, args := range reads {
		t.Run(name, func(t *testing.T) {
			newCanned(t, func(w http.ResponseWriter, _ *http.Request) {
				failJSON(w, http.StatusNotFound, "no such page")
			})
			code, _, stderr := run(t, args...)
			if code != int(errs.NotFound) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.NotFound, stderr)
			}
			wantContains(t, "stderr", stderr, "no such page")
		})
	}
}

// writeCommands is every US2 write command, ready to run with --dry-run.
func writeCommands() map[string][]string {
	return map[string][]string{
		"create":       {"page", "create", "--space", "DEV", "--title", "New", "--body", "hi", "--dry-run"},
		"update":       {"page", "update", "1", "--body", "hi", "--dry-run"},
		"delete":       {"page", "delete", "1", "--force", "--dry-run"},
		"move":         {"page", "move", "1", "--parent", "9", "--dry-run"},
		"copy":         {"page", "copy", "1", "--space", "OPS", "--title", "Copy", "--dry-run"},
		"restrictions": {"page", "restrictions", "set", "1", "--read-users", "alice", "--dry-run"},
	}
}

// TestWriteCommandsDryRunSendsNothing covers FR-020: a dry run prints the request and writes nothing.
// The reads a request is built from still happen, so only non-GET calls are counted.
func TestWriteCommandsDryRunSendsNothing(t *testing.T) {
	for name, args := range writeCommands() {
		t.Run(name, func(t *testing.T) {
			c := newCanned(t, fixture(map[string]string{
				"/content/1": pageFixture("1", "Runbook", storageBody),
			}))
			code, stdout, stderr := run(t, args...)
			if code != int(errs.OK) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
			}
			wantContains(t, "stdout", stdout, "/rest/api/content")
			for _, got := range c.requests() {
				if got.method != http.MethodGet {
					t.Fatalf("dry run sent %s %s", got.method, got.path)
				}
			}
		})
	}
}

// TestWriteCommandsRequireForce covers FR-017: a delete without --force writes nothing at all.
func TestWriteCommandsRequireForce(t *testing.T) {
	c := newCanned(t, fixture(map[string]string{"/content/1": pageFixture("1", "Runbook", storageBody)}))
	code, stdout, stderr := run(t, "page", "delete", "1")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "refusing to delete", "1", "--force")
	if got := c.requests(); len(got) != 0 {
		t.Fatalf("requests = %v, want none", got)
	}
}

// leakToken is the secret the fake instance below is configured with: no output, at any
// format and on any failure path, may contain it (FR-032, SC-008).
const leakToken = "SECRET-TOKEN-9f3a"

// leakAnswers are the four upstream answers the leak loop replays against every command:
// success, an auth failure, a version conflict, and an HTML page served with 200.
var leakAnswers = []string{"200", "401", "409", "html-200"}

// leakBody satisfies every reader: one JSON document holding the fields each command decodes,
// so a single fake instance serves all five resource groups.
const leakBody = `{"id":"1","title":"Runbook","space":{"key":"DEV"},"ancestors":[{"id":"9"}],` +
	`"version":{"number":7,"when":"2026-11-30T13:00:00Z"},` +
	`"history":{"lastUpdated":{"when":"2026-11-30T13:00:00Z"}},` +
	`"body":{"storage":{"value":"<p>hi</p>"}},"metadata":{"labels":{"results":[]}},` +
	`"name":"report.txt","download":"/download/attachments/1/report.txt","results":[],` +
	`"_links":{"base":"https://wiki.example.com","webui":"/spaces/DEV/pages/1/Runbook",` +
	`"download":"/download/attachments/1/report.txt"}}`

// leakInstance answers whatever the loop selected and records the Authorization header, so the
// test proves the token really was in flight.
type leakInstance struct {
	mu     sync.Mutex
	answer string
	auths  []string
}

func (l *leakInstance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	l.auths = append(l.auths, r.Header.Get("Authorization"))
	answer := l.answer
	l.mu.Unlock()
	switch answer {
	case "401":
		failJSON(w, http.StatusUnauthorized, "token rejected")
	case "409":
		failJSON(w, http.StatusConflict, "Version mismatch")
	case "html-200":
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body>maintenance</body></html>")
	default:
		if strings.HasPrefix(r.URL.Path, "/download/") {
			_, _ = io.WriteString(w, "file bytes\n")
			return
		}
		writeJSON(w, leakBody)
	}
}

// use selects the answer the next requests receive.
func (l *leakInstance) use(answer string) {
	l.mu.Lock()
	l.answer = answer
	l.mu.Unlock()
}

// sawToken reports whether any request carried leakToken.
func (l *leakInstance) sawToken() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.auths, "Bearer "+leakToken)
}

// newLeakInstance points the config at the fake instance with leakToken in the environment.
func newLeakInstance(t *testing.T) *leakInstance {
	t.Helper()
	instance := &leakInstance{answer: "200"}
	isolateWithServer(t, instance)
	t.Setenv("JCONF_UNIT_TOKEN", leakToken)
	return instance
}

// leakCommand is one invocation the loop replays; args builds a fresh -o path under dir.
type leakCommand struct {
	name string
	args func(dir string) []string
}

// leakCommands is every leaf that talks to the instance, including the two that write files.
func leakCommands() []leakCommand {
	return []leakCommand{
		{"page get", func(string) []string { return []string{"page", "get", "1"} }},
		{"page get -o", func(dir string) []string {
			return []string{"page", "get", "1", "-o", filepath.Join(dir, "body.md")}
		}},
		{"page children", func(string) []string { return []string{"page", "children", "1", "--all"} }},
		{"page tree", func(string) []string { return []string{"page", "tree", "--space", "DEV"} }},
		{"page history", func(string) []string { return []string{"page", "history", "1"} }},
		{"page diff", func(string) []string {
			return []string{"page", "diff", "1", "--from", "1", "--to", "2"}
		}},
		{"page create", func(string) []string {
			return []string{"page", "create", "--space", "DEV", "--title", "New", "--body", "hi"}
		}},
		{"page update", func(string) []string { return []string{"page", "update", "1", "--body", "hi"} }},
		{"page delete", func(string) []string { return []string{"page", "delete", "1", "--force"} }},
		{"page move", func(string) []string { return []string{"page", "move", "1", "--parent", "9"} }},
		{"page copy", func(string) []string {
			return []string{"page", "copy", "1", "--space", "OPS", "--title", "Copy"}
		}},
		{"page restrictions get", func(string) []string {
			return []string{"page", "restrictions", "get", "1"}
		}},
		{"page restrictions set", func(string) []string {
			return []string{"page", "restrictions", "set", "1", "--read-users", "alice"}
		}},
		{"comment list", func(string) []string { return []string{"comment", "list", "1", "--all"} }},
		{"comment add", func(string) []string { return []string{"comment", "add", "1", "--body", "hi"} }},
		{"attachment list", func(string) []string { return []string{"attachment", "list", "1", "--all"} }},
		{"attachment download", func(dir string) []string {
			return []string{"attachment", "download", "4242", "-o", filepath.Join(dir, "report.txt")}
		}},
		{"attachment download --all", func(dir string) []string {
			return []string{"attachment", "download", "1", "--all", "-o", dir}
		}},
		{"attachment images", func(dir string) []string {
			return []string{"attachment", "images", "1", "-o", dir}
		}},
		{"attachment upload", func(dir string) []string {
			return []string{"attachment", "upload", "1", "--file", filepath.Join(dir, "upload.txt")}
		}},
		{"attachment delete", func(string) []string {
			return []string{"attachment", "delete", "1", "99", "--force"}
		}},
		{"label list", func(string) []string { return []string{"label", "list", "1"} }},
		{"label add", func(string) []string { return []string{"label", "add", "1", "ops"} }},
		{"search", func(string) []string { return []string{"search", "deploy"} }},
	}
}

// TestNoOutputLeaksTheToken covers FR-032 / SC-008: no command, format or failure path prints the
// token, an Authorization header or a credential-bearing URL, and neither does a file it writes.
func TestNoOutputLeaksTheToken(t *testing.T) {
	for _, command := range leakCommands() {
		t.Run(command.name, func(t *testing.T) {
			instance := newLeakInstance(t)
			for _, answer := range leakAnswers {
				runLeakFormats(t, command, instance, answer)
			}
			if !instance.sawToken() {
				t.Fatalf("%s never received the token, so the loop proved nothing", command.name)
			}
		})
	}
}

// runLeakFormats replays one answer in every format and checks what each run produced.
func runLeakFormats(t *testing.T, command leakCommand, instance *leakInstance, answer string) {
	t.Helper()
	for _, format := range []string{"text", "json", "jsonl"} {
		name := command.name + " " + answer + " " + format
		t.Run(answer+" "+format, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "upload.txt"), []byte("x"), 0o600); err != nil {
				t.Fatalf("%s: write upload: %v", name, err)
			}
			instance.use(answer)
			code, stdout, stderr := run(t, append(command.args(dir), "-f", format)...)
			wantNoLeak(t, name+" stdout", stdout)
			wantNoLeak(t, name+" stderr", stderr)
			wantNoLeakInFiles(t, name, dir)
			if answer == "200" && code != int(errs.OK) {
				t.Fatalf("%s: code = %d, want %d (%q)", name, code, errs.OK, stderr)
			}
		})
	}
}

// wantNoLeak fails when a stream or file holds the token or a bare Authorization header.
func wantNoLeak(t *testing.T, what, got string) {
	t.Helper()
	for _, secret := range []string{leakToken, "Authorization"} {
		if strings.Contains(got, secret) {
			t.Fatalf("%s leaks %q: %q", what, secret, got)
		}
	}
}

// wantNoLeakInFiles checks every file the command left in dir, -o and download output included.
func wantNoLeakInFiles(t *testing.T, name, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		wantNoLeak(t, name+" file "+path, string(data))
		return nil
	})
	if err != nil {
		t.Fatalf("%s: walk %s: %v", name, dir, err)
	}
}

// exitCase is one documented exit code and a real invocation that produces it; a nil run means
// the contract documents the code but no command reaches it yet.
type exitCase struct {
	name string
	code errs.Code
	want int
	run  func(t *testing.T) (code int, stderr string)
}

// TestExitCodesCoverTheDocumentedTable covers SC-007 / FR-031: every code in contracts/cli.md has
// a producing scenario, and the errs numbering still matches that table.
func TestExitCodesCoverTheDocumentedTable(t *testing.T) {
	for _, tc := range exitCases() {
		t.Run(tc.name, func(t *testing.T) {
			// Numbers are append-only: a renumber breaks every agent's script.
			if int(tc.code) != tc.want {
				t.Fatalf("%s = %d, want %d from the documented table", tc.name, tc.code, tc.want)
			}
			if tc.run == nil {
				t.Skip("documented, but no command produces it yet")
			}
			code, stderr := tc.run(t)
			if code != tc.want {
				t.Fatalf("%s: code = %d, want %d (%q)", tc.name, code, tc.want, stderr)
			}
		})
	}
}

// exitCases is the documented exit-code table with one producing invocation per code.
func exitCases() []exitCase {
	page := func(t *testing.T) {
		t.Helper()
		pageServer(t)
	}
	return []exitCase{
		{"0 success", errs.OK, 0, func(t *testing.T) (int, string) {
			page(t)
			code, _, stderr := run(t, "page", "get", "1")
			return code, stderr
		}},
		{"1 failure", errs.Failure, 1, func(t *testing.T) (int, string) {
			page(t)
			code, _, stderr := run(t, "page", "get", "1", "-o", filepath.Join(t.TempDir(), "absent", "b.md"))
			return code, stderr
		}},
		{"2 bad reference", errs.Usage, 2, func(t *testing.T) (int, string) {
			page(t)
			code, _, stderr := run(t, "page", "get", "nonsense")
			return code, stderr
		}},
		{"2 unknown target", errs.Usage, 2, func(t *testing.T) (int, string) {
			page(t)
			code, _, stderr := run(t, "page", "get", "1", "--target", "other")
			return code, stderr
		}},
		{"2 missing force", errs.Usage, 2, func(t *testing.T) (int, string) {
			page(t)
			code, _, stderr := run(t, "page", "delete", "1")
			return code, stderr
		}},
		{"3 unreadable config", errs.Config, 3, func(t *testing.T) (int, string) {
			t.Setenv(config.EnvPath, filepath.Join(t.TempDir(), "absent.toml"))
			code, _, stderr := run(t, "page", "get", "1")
			return code, stderr
		}},
		{"3 target without token", errs.Config, 3, func(t *testing.T) (int, string) {
			page(t)
			t.Setenv("JCONF_UNIT_TOKEN", "")
			code, _, stderr := run(t, "page", "get", "1")
			return code, stderr
		}},
		{"4 missing page", errs.NotFound, 4, func(t *testing.T) (int, string) {
			newCanned(t, func(w http.ResponseWriter, _ *http.Request) {
				failJSON(w, http.StatusNotFound, "no such page")
			})
			code, _, stderr := run(t, "page", "get", "1")
			return code, stderr
		}},
		{"13 upstream error", errs.Upstream, 13, func(t *testing.T) (int, string) {
			newCanned(t, func(w http.ResponseWriter, _ *http.Request) {
				failJSON(w, http.StatusInternalServerError, "boom")
			})
			code, _, stderr := run(t, "page", "get", "1")
			return code, stderr
		}},
		{"13 html answer", errs.Upstream, 13, func(t *testing.T) (int, string) {
			newCanned(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				_, _ = io.WriteString(w, "<html><body>login</body></html>")
			})
			code, _, stderr := run(t, "page", "get", "1")
			return code, stderr
		}},
		{"6 busy", errs.Busy, 6, nil},
		{"5 unauthorized", errs.Auth, 5, func(t *testing.T) (int, string) {
			newCanned(t, func(w http.ResponseWriter, _ *http.Request) {
				failJSON(w, http.StatusUnauthorized, "token rejected")
			})
			code, _, stderr := run(t, "page", "get", "1")
			return code, stderr
		}},
		{"5 forbidden", errs.Auth, 5, func(t *testing.T) (int, string) {
			newCanned(t, func(w http.ResponseWriter, _ *http.Request) {
				failJSON(w, http.StatusForbidden, "not permitted")
			})
			code, _, stderr := run(t, "page", "get", "1")
			return code, stderr
		}},
		{"7 update conflict", errs.Conflict, 7, func(t *testing.T) (int, string) {
			newCanned(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					failJSON(w, http.StatusConflict, "Version mismatch")
					return
				}
				writeJSON(w, pageFixture("1", "Runbook", storageBody))
			})
			code, _, stderr := run(t, "page", "update", "1", "--body", "hi")
			return code, stderr
		}},
	}
}

// commentsOf answers a walk of n comments in batches of limit, linked by _links.next.
func commentsOf(t *testing.T, n int) *canned {
	t.Helper()
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/content/1" {
			writeJSON(w, pageFixture("1", "Runbook", storageBody))
			return
		}
		start, err := strconv.Atoi(r.URL.Query().Get("start"))
		if err != nil {
			failJSON(w, http.StatusBadRequest, "bad start")
			return
		}
		limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil || limit <= 0 {
			failJSON(w, http.StatusBadRequest, "bad limit")
			return
		}
		end := min(start+limit, n)
		rows := make([]string, 0, end-start)
		for i := start; i < end; i++ {
			rows = append(rows, commentFixture(strconv.Itoa(i+1), "<p>body</p>"))
		}
		next := ""
		if end < n {
			next = fmt.Sprintf("/rest/api/content/1/child/comment?start=%d&limit=%d", end, limit)
		}
		writeJSON(w, listFixture(rows, start, next))
	})
}

// TestPaginationAllGetsEverything covers SC-010 / D8: a 200-item list comes back whole in one call.
func TestPaginationAllGetsEverything(t *testing.T) {
	c := commentsOf(t, 200)
	code, stdout, stderr := run(t, "comment", "list", "1", "--all", "--limit", "100", "--max-bytes", "0")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if lines := len(strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")); lines != 200 {
		t.Fatalf("lines = %d, want 200", lines)
	}
	wantMissing(t, "stderr", stderr, "more results exist", "truncated")
	if got := len(c.requests()); got != 3 {
		t.Fatalf("requests = %d, want 3 (the page and two batches): %v", got, c.requests())
	}
}

// TestPaginationStopsAtTheCap covers SC-010 / D8: the walk stops at 1000 items, says so, exits 0.
func TestPaginationStopsAtTheCap(t *testing.T) {
	c := commentsOf(t, 2500)
	code, stdout, stderr := run(t, "comment", "list", "1", "--all", "--limit", "100", "--max-bytes", "0")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stderr", stderr, "more results exist: rerun with --limit")
	if lines := len(strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")); lines != 1000 {
		t.Fatalf("lines = %d, want the 1000-item cap", lines)
	}
	if got := len(c.requests()); got != 11 {
		t.Fatalf("requests = %d, want 11 (the page and ten batches): %v", got, c.requests())
	}
}

// TestFlagTokenIsMaskedBeforeConfigLoad covers the one window where a flag value
// can reach a diagnostic: validation runs before the config is read, so the
// --token value has to be registered first.
func TestFlagTokenIsMaskedBeforeConfigLoad(t *testing.T) {
	const secret = "flag-sentinel-token"
	t.Setenv(config.EnvPath, filepath.Join(t.TempDir(), "absent.toml"))

	code, stdout, stderr := run(t, "page", "get", "1", "--token", secret, "--format", secret)
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantMissing(t, "stdout", stdout, secret)
	wantMissing(t, "stderr", stderr, secret)
	wantContains(t, "stderr", stderr, "unknown format")
}

func TestOfflineSkipsUpgrade(t *testing.T) {
	for _, arg := range []string{"--offline", "--offline=true"} {
		notified := false
		notifyOnline([]string{"page", "get", "123", arg}, func() { notified = true })
		if notified {
			t.Errorf("would start interactive upgrade check for %s", arg)
		}
	}
	notified := false
	notifyOnline([]string{"page", "get", "123", "--offline=false"}, func() { notified = true })
	if !notified {
		t.Fatal("online check disabled")
	}
}
