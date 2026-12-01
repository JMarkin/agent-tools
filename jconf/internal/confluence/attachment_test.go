package confluence

import (
	"bytes"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// attachmentFixture renders one child-attachment answer; version above one means an overwrite.
func attachmentFixture(id, title string, version int, size int64) map[string]any {
	return map[string]any{
		"id":        id,
		"container": map[string]any{"id": "123", "type": "page"},
		"title":     title,
		"extensions": map[string]any{
			"fileSize":  size,
			"mediaType": "image/png",
		},
		"metadata": map[string]any{"mediaType": "image/png"},
		"version":  map[string]any{"number": version},
		"_links": map[string]any{
			"base":     "https://wiki.example.com",
			"download": "/download/attachments/123/" + url.PathEscape(title),
		},
	}
}

// uploadPart is one file part of a multipart upload, read before the reader closes it.
type uploadPart struct {
	Field    string
	Filename string
	Content  string
}

// uploadParts splits a recorded multipart body into its text fields and its file part.
func uploadParts(t *testing.T, call apiCall) (map[string]string, *uploadPart) {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(call.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("content type = %q: %v", call.Header.Get("Content-Type"), err)
	}
	reader := multipart.NewReader(bytes.NewReader(call.Body), params["boundary"])
	fields := make(map[string]string, 2)
	var file *uploadPart
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return fields, file
		}
		if err != nil {
			t.Fatalf("read part: %v", err)
		}
		raw, err := io.ReadAll(part)
		if err != nil {
			t.Fatalf("read part %s: %v", part.FormName(), err)
		}
		if part.FileName() != "" {
			file = &uploadPart{Field: part.FormName(), Filename: part.FileName(), Content: string(raw)}
			continue
		}
		fields[part.FormName()] = string(raw)
	}
}

func TestAttachmentsList(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{
			"results": []any{
				attachmentFixture("att1", "diagram.png", 2, 2048),
				attachmentFixture("att2", "notes.txt", 1, 12),
			},
			"start": 0,
			"limit": 25,
			"size":  2,
		})
	})
	files, err := client.Attachments(context.Background(), "123", "", 0, false)
	pass(t, "Attachments", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodGet, "/content/123/child/attachment")
	sameQuery(t, call, url.Values{"expand": {"version,metadata,extensions"}, "limit": {"25"}, "start": {"0"}})
	sameInt(t, "files", len(files), 2)

	file := files[0]
	same(t, "id", file.ID, "att1")
	same(t, "page", file.PageID, "123")
	same(t, "name", file.Name, "diagram.png")
	same(t, "media type", file.MediaType, "image/png")
	if file.Size != 2048 {
		t.Fatalf("size = %d, want 2048", file.Size)
	}
	sameInt(t, "version", file.Version, 2)
	same(t, "download", file.Download, "/download/attachments/123/diagram.png")
}

func TestAttachmentsFilterByName(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, map[string]any{
			"results": []any{
				attachmentFixture("att1", "diagram.png", 1, 10),
				attachmentFixture("att2", "notes.txt", 1, 12),
			},
			"start": 0,
			"limit": 25,
			"size":  2,
		})
	})
	files, err := client.Attachments(context.Background(), "123", "notes.txt", 0, false)
	pass(t, "Attachments", err)
	sameInt(t, "files", len(files), 1)
	same(t, "name", files[0].Name, "notes.txt")
}

func TestDownloadWithinCap(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		if _, err := w.Write([]byte("png-bytes")); err != nil {
			t.Errorf("write body: %v", err)
		}
	})
	data, err := client.Download(context.Background(), "/download/attachments/123/diagram.png", "diagram.png", 64)
	pass(t, "Download", err)
	same(t, "bytes", string(data), "png-bytes")
	sameCall(t, apiOne(t, calls()), http.MethodGet, "/download/attachments/123/diagram.png")
}

func TestDownloadOverCapReturnsNoBytes(t *testing.T) {
	client, _ := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		w.Header().Set("Content-Length", "11")
		if _, err := w.Write([]byte("png-bytes!!")); err != nil {
			t.Errorf("write body: %v", err)
		}
	})
	data, err := client.Download(context.Background(), "/download/attachments/123/diagram.png", "diagram.png", 4)
	sameCode(t, err, errs.Upstream)
	mentions(t, err, "diagram.png")
	mentions(t, err, "4")
	if data != nil {
		t.Fatalf("bytes = %q, want none", data)
	}
}

func TestUploadSendsMultipart(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "diagram.png")
	if err := os.WriteFile(filePath, []byte("png-bytes"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, attachmentFixture("att9", "diagram.png", 2, 9))
	})
	file, err := client.Upload(context.Background(), "123", filePath, "first upload", true)
	pass(t, "Upload", err)
	sameInt(t, "version", file.Version, 2)

	call := apiOne(t, calls())
	sameCall(t, call, http.MethodPost, "/content/123/child/attachment")
	same(t, "token header", call.Header.Get("X-Atlassian-Token"), "no-check")
	fields, part := uploadParts(t, call)
	if part == nil {
		t.Fatal("no file part in the upload")
	}
	same(t, "form field", part.Field, "file")
	same(t, "filename", part.Filename, "diagram.png")
	same(t, "file bytes", part.Content, "png-bytes")
	same(t, "comment field", fields["comment"], "first upload")
	same(t, "minor field", fields["minorEdit"], "true")
}

func TestUploadOmitsEmptyFields(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(filePath, []byte("hi"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, attachmentFixture("att10", "plain.txt", 1, 2))
	})
	_, err := client.Upload(context.Background(), "123", filePath, "", false)
	pass(t, "Upload", err)
	fields, _ := uploadParts(t, apiOne(t, calls()))
	if len(fields) != 0 {
		t.Fatalf("fields = %v, want none", fields)
	}
}

func TestDeleteAttachment(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		w.WriteHeader(http.StatusNoContent)
	})
	pass(t, "DeleteAttachment", client.DeleteAttachment(context.Background(), "123", "att1"))
	sameCall(t, apiOne(t, calls()), http.MethodDelete, "/content/123/child/attachment/att1")
}

func TestAttachmentDryRuns(t *testing.T) {
	client, calls := apiServer(t, Options{DryRun: true}, func(w http.ResponseWriter, _ apiCall) {
		t.Error("a dry run must send nothing")
	})
	upload, err := client.UploadDry(context.Background(), "123", "/nowhere/diagram.png", "note", false)
	pass(t, "UploadDry", err)
	same(t, "method", upload.Method, http.MethodPost)
	same(t, "path", upload.Path, "/rest/api/content/123/child/attachment")
	del, err := client.DeleteAttachmentDry(context.Background(), "123", "att1")
	pass(t, "DeleteAttachmentDry", err)
	same(t, "method", del.Method, http.MethodDelete)
	same(t, "path", del.Path, "/rest/api/content/123/child/attachment/att1")
	sameCount(t, calls(), 0)
}

// TestAttachmentByID covers the id form: one read with every field the listing reports.
func TestAttachmentByID(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		apiJSON(t, w, attachmentFixture("att1", "diagram.png", 2, 2048))
	})
	file, err := client.Attachment(context.Background(), "att1")
	pass(t, "Attachment", err)
	call := apiOne(t, calls())
	sameCall(t, call, http.MethodGet, "/content/att1")
	sameQuery(t, call, url.Values{"expand": {"container,extensions,version,metadata"}})
	same(t, "name", file.Name, "diagram.png")
	sameInt(t, "size", int(file.Size), 2048)
	sameInt(t, "version", file.Version, 2)
}

// TestDownloadRejectsForeignLink covers D3: an absolute link must not carry the token off site.
func TestDownloadRejectsForeignLink(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		t.Errorf("a foreign download link reached the instance")
	})
	_, err := client.Download(context.Background(), "http://evil.example/payload", "a.txt", 0)
	sameCode(t, err, errs.Upstream)
	mentions(t, err, "evil.example")
	sameCount(t, calls(), 0)
}

// TestDownloadRejectsEmptyLink covers the removed fallback: no link means no request at all.
func TestDownloadRejectsEmptyLink(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		t.Errorf("an empty download link reached the instance")
	})
	_, err := client.Download(context.Background(), "  ", "a.txt", 0)
	sameCode(t, err, errs.Upstream)
	sameCount(t, calls(), 0)
}

// TestDownloadAllowsSameHostLink keeps the absolute form working when it stays on the site.
func TestDownloadAllowsSameHostLink(t *testing.T) {
	client, calls := apiServer(t, Options{}, func(w http.ResponseWriter, _ apiCall) {
		if _, err := io.WriteString(w, "file bytes"); err != nil {
			t.Errorf("write file: %v", err)
		}
	})
	link := client.site.String() + "/download/attachments/123/a.txt"
	data, err := client.Download(context.Background(), link, "a.txt", 0)
	pass(t, "Download", err)
	same(t, "body", string(data), "file bytes")
	sameCall(t, apiOne(t, calls()), http.MethodGet, "/download/attachments/123/a.txt")
}
