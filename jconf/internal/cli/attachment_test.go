package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// attachmentFixture is the wire shape of one attachment; mediaType "" makes the extension decide.
func attachmentFixture(id, name, mediaType string, size int64, version int) string {
	return fmt.Sprintf(`{"id":%q,"container":{"id":"1","type":"page"},"title":%q,`+
		`"extensions":{"fileSize":%d,"mediaType":%q},"version":{"number":%d,`+
		`"when":"2026-11-30T13:00:00Z"},"_links":{"download":"/download/attachments/1/%s"}}`,
		id, name, size, mediaType, version, name)
}

// fileBody is the bytes every fake download serves.
const fileBody = "col_a,col_b\n1,2\n"

// attachmentsServer serves page 1, two attachments and their downloads.
func attachmentsServer(t *testing.T) *canned {
	t.Helper()
	files := listFixture([]string{
		attachmentFixture("700", "report.csv", "text/csv", int64(len(fileBody)), 1),
		attachmentFixture("701", "logo.png", "image/png", 4, 1),
	}, 0, "")
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/content/1":
			writeJSON(w, pageFixture("1", "Runbook", storageBody))
		case "/rest/api/content/1/child/attachment":
			writeJSON(w, files)
		case "/download/attachments/1/report.csv":
			_, _ = io.WriteString(w, fileBody)
		case "/download/attachments/1/logo.png":
			_, _ = io.WriteString(w, "PNG!")
		default:
			failJSON(w, http.StatusNotFound, "no such attachment")
		}
	})
}

// TestAttachmentList covers FR-025: one line per file with type, size, version and link.
func TestAttachmentList(t *testing.T) {
	attachmentsServer(t)
	code, stdout, stderr := run(t, "attachment", "list", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout,
		fmt.Sprintf("id=700 name=report.csv type=text/csv size=%d version=1 ", len(fileBody)),
		"/download/attachments/1/report.csv",
		"id=701 name=logo.png type=image/png size=4 version=1")
}

// TestAttachmentListName covers --name: the API has no such filter, the CLI drops the rest.
func TestAttachmentListName(t *testing.T) {
	attachmentsServer(t)
	code, stdout, stderr := run(t, "attachment", "list", "1", "--name", "report.csv")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=700")
	wantMissing(t, "stdout", stdout, "id=701")
}

// TestAttachmentListJSON covers the JSON shape: the model, as one array.
func TestAttachmentListJSON(t *testing.T) {
	attachmentsServer(t)
	code, stdout, stderr := run(t, "attachment", "list", "1", "--format", "json")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout = %q, not a JSON array: %v", stdout, err)
	}
	if len(got) != 2 {
		t.Fatalf("attachments = %v, want 2", got)
	}
	for field, want := range map[string]any{
		"id": "700", "name": "report.csv", "media_type": "text/csv",
		"size": float64(len(fileBody)), "version": float64(1),
		"download": "/download/attachments/1/report.csv",
	} {
		if got[0][field] != want {
			t.Fatalf("%s = %v, want %v (%v)", field, got[0][field], want, got[0])
		}
	}
}

// pagedAttachmentsServer answers two attachment pages, linked by _links.next.
func pagedAttachmentsServer(t *testing.T) *canned {
	t.Helper()
	first := listFixture([]string{attachmentFixture("700", "report.csv", "text/csv", 1, 1)}, 0,
		"/rest/api/content/1/child/attachment?start=1&limit=25")
	second := listFixture([]string{attachmentFixture("701", "logo.png", "image/png", 1, 1)}, 1, "")
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/content/1":
			writeJSON(w, pageFixture("1", "Runbook", storageBody))
		case r.URL.Path == "/rest/api/content/1/child/attachment" && r.URL.Query().Get("start") == "1":
			writeJSON(w, second)
		case r.URL.Path == "/rest/api/content/1/child/attachment":
			writeJSON(w, first)
		default:
			failJSON(w, http.StatusNotFound, "no such attachment")
		}
	})
}

// TestAttachmentListAll covers D8: --all follows pagination instead of stopping at one page.
func TestAttachmentListAll(t *testing.T) {
	c := pagedAttachmentsServer(t)
	code, stdout, stderr := run(t, "attachment", "list", "1", "--all")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=700", "id=701")
	if got := len(c.requests()); got != 3 {
		t.Fatalf("requests = %d, want 3 (page, start=0, start=1): %v", got, c.requests())
	}
}

// downloadServer serves one attachment's metadata and its bytes.
func downloadServer(t *testing.T) *canned {
	t.Helper()
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/content/700":
			writeJSON(w, attachmentFixture("700", "report.csv", "text/csv", int64(len(fileBody)), 1))
		case "/download/attachments/1/report.csv":
			_, _ = io.WriteString(w, fileBody)
		default:
			failJSON(w, http.StatusNotFound, "no such attachment")
		}
	})
}

// TestAttachmentDownloadSingle covers FR-026: the id form writes the file -o names.
func TestAttachmentDownloadSingle(t *testing.T) {
	downloadServer(t)
	path := filepath.Join(t.TempDir(), "out.csv")
	code, stdout, stderr := run(t, "attachment", "download", "700", "-o", path)
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want the file only", stdout)
	}
	wantContains(t, "stderr", stderr, fmt.Sprintf("wrote %d bytes to %s", len(fileBody), path))
	if got, err := os.ReadFile(path); err != nil || string(got) != fileBody {
		t.Fatalf("file = %q (%v), want %q", got, err, fileBody)
	}
}

// TestAttachmentDownloadDefaultName covers the documented default: ./<server filename>.
func TestAttachmentDownloadDefaultName(t *testing.T) {
	downloadServer(t)
	dir := t.TempDir()
	t.Chdir(dir)
	code, _, stderr := run(t, "attachment", "download", "700")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "report.csv")); err != nil || string(got) != fileBody {
		t.Fatalf("file = %q (%v), want %q", got, err, fileBody)
	}
}

// TestAttachmentDownloadAll covers --all -o DIR: every file lands under its server name.
func TestAttachmentDownloadAll(t *testing.T) {
	attachmentsServer(t)
	dir := t.TempDir()
	code, _, stderr := run(t, "attachment", "download", "1", "--all", "-o", dir)
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	for name, want := range map[string]string{"report.csv": fileBody, "logo.png": "PNG!"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Fatalf("%s = %q (%v), want %q", name, got, err, want)
		}
	}
	wantContains(t, "stderr", stderr, "wrote ", "report.csv", "logo.png")
}

// TestAttachmentDownloadAllNeedsDir covers validation rule 5: --all without -o is a usage error.
func TestAttachmentDownloadAllNeedsDir(t *testing.T) {
	c := attachmentsServer(t)
	code, stdout, stderr := run(t, "attachment", "download", "1", "--all")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	if got := c.requests(); len(got) != 0 {
		t.Fatalf("requests = %v, want none", got)
	}
}

// TestAttachmentImages covers `attachment images`: media type first, the extension as fallback.
func TestAttachmentImages(t *testing.T) {
	files := listFixture([]string{
		attachmentFixture("700", "report.csv", "text/csv", 1, 1),
		attachmentFixture("701", "logo.png", "image/png", 1, 1),
		attachmentFixture("702", "chart.svg", "", 1, 1),
		attachmentFixture("703", "notes.txt", "text/plain", 1, 1),
	}, 0, "")
	newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/content/1":
			writeJSON(w, pageFixture("1", "Runbook", storageBody))
		case "/rest/api/content/1/child/attachment":
			writeJSON(w, files)
		default:
			_, _ = io.WriteString(w, "bytes")
		}
	})
	// chart.svg has no media type: only the extension fallback can keep it.
	dir := t.TempDir()
	code, _, stderr := run(t, "attachment", "images", "1", "-o", dir)
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 2 || entries[0].Name() != "chart.svg" || entries[1].Name() != "logo.png" {
		t.Fatalf("files = %v, want chart.svg and logo.png", entries)
	}
}

// TestAttachmentDownloadCap covers D19: a download over the cap exits 13 and writes nothing.
func TestAttachmentDownloadCap(t *testing.T) {
	isolateCap(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/content/700":
			writeJSON(w, attachmentFixture("700", "report.csv", "text/csv", int64(len(fileBody)), 1))
		default:
			_, _ = io.WriteString(w, fileBody)
		}
	}), "10")
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	code, stdout, stderr := run(t, "attachment", "download", "700", "-o", path)
	if code != int(errs.Upstream) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Upstream, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "download cap")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("files = %v, want no file and no leftover temp file", entries)
	}
}

// TestAttachmentDownloadRefusesExisting covers rule 5: an existing -o is never overwritten.
func TestAttachmentDownloadRefusesExisting(t *testing.T) {
	downloadServer(t)
	path := filepath.Join(t.TempDir(), "out.csv")
	if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
		t.Fatalf("write existing file: %v", err)
	}
	code, stdout, stderr := run(t, "attachment", "download", "700", "-o", path)
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "already exists")
	if got, err := os.ReadFile(path); err != nil || string(got) != "mine" {
		t.Fatalf("file = %q (%v), want the original bytes", got, err)
	}
}

// TestAttachmentDownloadBadID covers the id form: a non-numeric id is a usage error.
func TestAttachmentDownloadBadID(t *testing.T) {
	c := downloadServer(t)
	code, _, stderr := run(t, "attachment", "download", "report.csv")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if got := c.requests(); len(got) != 0 {
		t.Fatalf("requests = %v, want none", got)
	}
}

// isolateCap points the config at a fake instance with a small download cap.
func isolateCap(t *testing.T, handler http.Handler, maxDownload string) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	path := filepath.Join(t.TempDir(), "config.toml")
	body := fmt.Sprintf("default = \"unit\"\n\n[targets.unit]\nurl = %q\ntimeout = \"5s\"\nmax_download = %q\n",
		srv.URL, maxDownload)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvPath, path)
	t.Setenv("JCONF_UNIT_TOKEN", "s3cr3t")
}

// uploadSpy answers uploads and records the headers of every request it saw.
type uploadSpy struct {
	mu      sync.Mutex
	headers []http.Header
	posts   int
}

// respond serves the page read, then one upload answer per POST: a second POST of the same
// name answers version 2.
func (s *uploadSpy) respond(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.headers = append(s.headers, r.Header.Clone())
	version := 1
	if r.Method == http.MethodPost {
		s.posts++
		version = s.posts
	}
	s.mu.Unlock()
	if r.Method == http.MethodGet {
		writeJSON(w, pageFixture("1", "Runbook", storageBody))
		return
	}
	writeJSON(w, attachmentFixture("700", "report.csv", "text/csv", 5, version))
}

// uploadRecord is one received upload: the part, its fields and the header the API requires.
type uploadRecord struct {
	token  string
	name   string
	file   string
	fields map[string]string
}

// records parses every recorded upload; the headers of a request sit at the same index.
func (s *uploadSpy) records(t *testing.T, c *canned) []uploadRecord {
	t.Helper()
	requests := c.requests()
	out := make([]uploadRecord, 0, len(requests))
	for i, got := range requests {
		if got.method != http.MethodPost {
			continue
		}
		if got.path != "/content/1/child/attachment" {
			t.Fatalf("POST path = %q, want /content/1/child/attachment", got.path)
		}
		out = append(out, parseUpload(t, got, s.headers[i]))
	}
	return out
}

// parseUpload reads one multipart body through a throwaway request.
func parseUpload(t *testing.T, got hit, header http.Header) uploadRecord {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(got.body))
	req.Header.Set("Content-Type", header.Get("Content-Type"))
	if err := req.ParseMultipartForm(1 << 20); err != nil {
		t.Fatalf("POST body is not multipart: %v", err)
	}
	record := uploadRecord{
		token:  header.Get("X-Atlassian-Token"),
		fields: map[string]string{},
	}
	for key, values := range req.MultipartForm.Value {
		record.fields[key] = values[0]
	}
	for _, part := range req.MultipartForm.File["file"] {
		record.name = part.Filename
		content, err := part.Open()
		if err != nil {
			t.Fatalf("open part: %v", err)
		}
		data, err := io.ReadAll(content)
		_ = content.Close()
		if err != nil {
			t.Fatalf("read part: %v", err)
		}
		record.file = string(data)
	}
	return record
}

// uploadFixture writes one local file and returns its path.
func uploadFixture(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write upload fixture: %v", err)
	}
	return path
}

// TestAttachmentUpload covers FR-027: one multipart request per --file, each result reported.
func TestAttachmentUpload(t *testing.T) {
	spy := &uploadSpy{}
	c := newCanned(t, spy.respond)
	first := uploadFixture(t, "report.csv", "a,b")
	second := uploadFixture(t, "logo.png", "PNG!")
	code, stdout, stderr := run(t, "attachment", "upload", "1",
		"--file", first, "--file", second, "--comment", "nightly", "--minor")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	records := spy.records(t, c)
	if len(records) != 2 {
		t.Fatalf("uploads = %d, want one request per file: %v", len(records), c.requests())
	}
	for i, want := range []uploadRecord{
		{name: "report.csv", file: "a,b"},
		{name: "logo.png", file: "PNG!"},
	} {
		got := records[i]
		if got.name != want.name || got.file != want.file {
			t.Fatalf("upload %d = %+v, want %v", i, got, want)
		}
		if got.token != "no-check" {
			t.Fatalf("X-Atlassian-Token = %q, want no-check", got.token)
		}
		if got.fields["comment"] != "nightly" || got.fields["minorEdit"] != "true" {
			t.Fatalf("fields = %v, want the comment and the minor flag", got.fields)
		}
	}
	wantContains(t, "stdout", stdout,
		"id=700 version=1 new_version=false",
		"id=700 version=2 new_version=true")
}

// TestAttachmentUploadJSON covers the per-file JSON report.
func TestAttachmentUploadJSON(t *testing.T) {
	spy := &uploadSpy{}
	newCanned(t, spy.respond)
	path := uploadFixture(t, "report.csv", "a,b")
	code, stdout, stderr := run(t, "attachment", "upload", "1", "--file", path, "--format", "json")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout = %q, not a JSON array: %v", stdout, err)
	}
	if len(got) != 1 || got[0]["name"] != "report.csv" || got[0]["new_version"] != false {
		t.Fatalf("json = %v, want one report for report.csv", got)
	}
}

// TestAttachmentUploadMissingFile covers validation rule 4: a missing file aborts before a request.
func TestAttachmentUploadMissingFile(t *testing.T) {
	spy := &uploadSpy{}
	c := newCanned(t, spy.respond)
	code, stdout, stderr := run(t, "attachment", "upload", "1",
		"--file", filepath.Join(t.TempDir(), "absent.csv"))
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	if got := c.requests(); len(got) != 0 {
		t.Fatalf("requests = %v, want none", got)
	}
}

// TestAttachmentUploadNeedsFile covers validation rule 4: no --file at all is a usage error.
func TestAttachmentUploadNeedsFile(t *testing.T) {
	c := newCanned(t, (&uploadSpy{}).respond)
	code, _, stderr := run(t, "attachment", "upload", "1")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if got := c.requests(); len(got) != 0 {
		t.Fatalf("requests = %v, want none", got)
	}
}

// TestAttachmentUploadDryRun covers D9: one preview per file, no upload sent.
func TestAttachmentUploadDryRun(t *testing.T) {
	spy := &uploadSpy{}
	c := newCanned(t, spy.respond)
	first := uploadFixture(t, "report.csv", "a,b")
	second := uploadFixture(t, "logo.png", "PNG!")
	code, stdout, stderr := run(t, "attachment", "upload", "1",
		"--file", first, "--file", second, "--dry-run")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "POST /rest/api/content/1/child/attachment")
	if got := writes(c, http.MethodPost); len(got) != 0 {
		t.Fatalf("POST requests = %v, want none", got)
	}
}

// attachmentServer answers the page read and the attachment DELETE.
func attachmentServer(t *testing.T, status int) *canned {
	t.Helper()
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete && status != http.StatusNoContent:
			failJSON(w, status, "not allowed")
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			writeJSON(w, pageFixture("1", "Runbook", storageBody))
		}
	})
}

// TestAttachmentDeleteRequiresForce covers FR-028: no --force, no request.
func TestAttachmentDeleteRequiresForce(t *testing.T) {
	c := attachmentServer(t, http.StatusNoContent)
	code, stdout, stderr := run(t, "attachment", "delete", "1", "700")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "refusing to delete", "700", "--force")
	if got := c.requests(); len(got) != 0 {
		t.Fatalf("requests = %v, want none", got)
	}
}

// TestAttachmentDelete covers the two positional ids: the page reference and the attachment.
func TestAttachmentDelete(t *testing.T) {
	c := attachmentServer(t, http.StatusNoContent)
	code, stdout, stderr := run(t, "attachment", "delete", "1", "700", "--force")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "deleted id=700")
	sent := oneWrite(t, c, http.MethodDelete)
	if sent.path != "/content/1/child/attachment/700" {
		t.Fatalf("DELETE path = %q, want the page's attachment id", sent.path)
	}
}

// TestAttachmentDeleteDryRun covers D18: --force --dry-run stops at printing the DELETE.
func TestAttachmentDeleteDryRun(t *testing.T) {
	c := attachmentServer(t, http.StatusNoContent)
	code, stdout, stderr := run(t, "attachment", "delete", "1", "700", "--force", "--dry-run")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "DELETE /rest/api/content/1/child/attachment/700")
	if got := writes(c, http.MethodDelete); len(got) != 0 {
		t.Fatalf("DELETE requests = %v, want none", got)
	}
}

// TestAttachmentDeleteForbidden covers the exit table: 403 is an auth failure, code 5.
func TestAttachmentDeleteForbidden(t *testing.T) {
	attachmentServer(t, http.StatusForbidden)
	code, _, stderr := run(t, "attachment", "delete", "1", "700", "--force")
	if code != int(errs.Auth) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Auth, stderr)
	}
	wantContains(t, "stderr", stderr, "403")
}

// TestAttachmentDownloadExpands covers the id form: it asks for the fields the listing reports,
// so size, media type and version never arrive as _expandable stubs.
func TestAttachmentDownloadExpands(t *testing.T) {
	c := downloadServer(t)
	code, _, stderr := run(t, "attachment", "download", "700", "-o", filepath.Join(t.TempDir(), "out.csv"))
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	first := c.requests()[0]
	if first.path != "/content/700" {
		t.Fatalf("path = %q, want the attachment read", first.path)
	}
	want := "container,extensions,version,metadata"
	if got := first.query.Get("expand"); got != want {
		t.Fatalf("expand = %q, want %q", got, want)
	}
}
