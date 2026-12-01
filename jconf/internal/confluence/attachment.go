package confluence

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

const (
	// expandAttachment carries the size, media type and version the listing reports.
	expandAttachment = "version,metadata,extensions"
	// expandAttachmentByID adds the owning page, which the id form has no reference for.
	expandAttachmentByID = "container,extensions,version,metadata"
	// downloadCap is the D19 default for a caller that names none.
	downloadCap = 50 << 20
)

// attachmentPath is the child collection every attachment call addresses.
func attachmentPath(pageID string) string { return "/content/" + pageID + "/child/attachment" }

// Attachments lists a page's files; name filters client-side, the API has no name parameter.
func (c *Client) Attachments(ctx context.Context, pageID, name string, limit int, all bool) ([]Attachment, error) {
	query := url.Values{"expand": {expandAttachment}}
	slice, err := paginate[Attachment](ctx, c, attachmentPath(pageID), query, limit, all)
	if err != nil {
		return nil, err
	}
	files := make([]Attachment, 0, len(slice.Items))
	for _, file := range slice.Items {
		if name == "" || file.Name == name {
			files = append(files, file)
		}
	}
	return files, nil
}

// Attachment reads one file by its content id: the id form has no page to list from.
func (c *Client) Attachment(ctx context.Context, id string) (*Attachment, error) {
	query := url.Values{"expand": {expandAttachmentByID}}
	raw, err := c.Do(ctx, http.MethodGet, "/content/"+id, query, nil)
	if err != nil {
		return nil, err
	}
	return decodeAttachment(raw)
}

// Download reads one attachment through its site-root-relative link under a byte cap (D19).
// shortcut: readLink buffers the body, so the cap is checked after the read, not streamed.
func (c *Client) Download(ctx context.Context, link, name string, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = downloadCap
	}
	data, err := c.readLink(ctx, link, name)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errs.New(errs.Upstream, "attachment %s is over the %d byte download cap", name, limit)
	}
	return data, nil
}

// Upload posts one file; a repeated filename answers with a version above one (contract 19).
func (c *Client) Upload(ctx context.Context, pageID, filePath, comment string, minor bool) (*Attachment, error) {
	form, err := readUpload(filePath, comment, minor)
	if err != nil {
		return nil, err
	}
	raw, err := c.postUpload(ctx, pageID, form)
	if err != nil {
		return nil, err
	}
	return decodeAttachment(raw)
}

// UploadDry previews the multipart POST; DoDry only encodes JSON, and the file is never read.
func (c *Client) UploadDry(ctx context.Context, pageID, filePath, comment string, minor bool) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.Upload(ctx, pageID, filePath, comment, minor)
		return nil, err
	}
	return &DryRun{Method: http.MethodPost, Path: c.base.Path + attachmentPath(pageID)}, nil
}

// DeleteAttachment removes one file from a page; the server answers 204 with no body.
func (c *Client) DeleteAttachment(ctx context.Context, pageID, attachmentID string) error {
	_, err := c.Do(ctx, http.MethodDelete, attachmentPath(pageID)+"/"+attachmentID, nil, nil)
	return err
}

// DeleteAttachmentDry previews the delete without sending it.
func (c *Client) DeleteAttachmentDry(ctx context.Context, pageID, attachmentID string) (*DryRun, error) {
	if !c.DryRunEnabled() {
		return nil, c.DeleteAttachment(ctx, pageID, attachmentID)
	}
	return c.DoDry(ctx, http.MethodDelete, attachmentPath(pageID)+"/"+attachmentID, nil, nil)
}

// uploadForm is one multipart upload: the file plus the optional note and minor flag.
type uploadForm struct {
	Name    string
	Data    []byte
	Comment string
	Minor   bool
}

// readUpload keeps the server-side name: the base name, never the local directory.
func readUpload(filePath, comment string, minor bool) (uploadForm, error) {
	data, err := os.ReadFile(filePath) // #nosec G304 -- the path is the caller's own argument.
	if err != nil {
		return uploadForm{}, errs.Wrap(errs.Failure, err, "read %s", filePath)
	}
	form := uploadForm{Name: filepath.Base(filePath), Data: data, Comment: comment, Minor: minor}
	return form, nil
}

// encode renders the multipart body; the content type carries the boundary the server needs.
func (f uploadForm) encode() (payload []byte, contentType string, err error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	contentType = writer.FormDataContentType()
	if err := f.write(writer); err != nil {
		return nil, "", err
	}
	if err := writer.Close(); err != nil {
		return nil, "", errs.Wrap(errs.Failure, err, "encode upload %s", f.Name)
	}
	return buf.Bytes(), contentType, nil
}

// write fills the one required file part plus the optional upload fields.
func (f uploadForm) write(writer *multipart.Writer) error {
	part, err := writer.CreateFormFile("file", f.Name)
	if err != nil {
		return errs.Wrap(errs.Failure, err, "encode upload %s", f.Name)
	}
	if _, err := part.Write(f.Data); err != nil {
		return errs.Wrap(errs.Failure, err, "encode upload %s", f.Name)
	}
	if f.Comment != "" {
		if err := writer.WriteField("comment", f.Comment); err != nil {
			return errs.Wrap(errs.Failure, err, "encode upload comment")
		}
	}
	if f.Minor {
		if err := writer.WriteField("minorEdit", "true"); err != nil {
			return errs.Wrap(errs.Failure, err, "encode minor flag")
		}
	}
	return nil
}

// postUpload sends the form; transfer skips the JSON check, which file bytes never pass.
func (c *Client) postUpload(ctx context.Context, pageID string, form uploadForm) ([]byte, error) {
	payload, contentType, err := form.encode()
	if err != nil {
		return nil, err
	}
	path := attachmentPath(pageID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+path, bytes.NewReader(payload))
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "build upload %s", form.Name)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", c.authHeader())
	req.Header.Set("User-Agent", c.opts.UserAgent)
	req.Header.Set("X-Atlassian-Token", "no-check")
	req.Header.Set("Content-Type", contentType)
	return c.transfer(req, http.MethodPost, path)
}

// decodeAttachment flattens one attachment response; an empty body leaves the zero file.
func decodeAttachment(raw []byte) (*Attachment, error) {
	file := Attachment{}
	if len(raw) == 0 {
		return &file, nil
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, errs.Wrap(errs.Upstream, err, "decode attachment")
	}
	return &file, nil
}
