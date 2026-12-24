package fetch

import (
	"context"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/dispatch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// LocalSource is a body read from disk or stdin instead of the network.
type LocalSource struct {
	// Name is "-" for stdin, or the file path.
	Name string
	Body []byte
	// ContentType overrides the sniffed type when the caller knows it.
	ContentType string
}

// Local runs the extraction pipeline over a local body. It never touches the
// network, never escalates to a browser, and never writes the archive: there is
// no server and no cache key.
func (f *Fetcher) Local(ctx context.Context, o Options, source LocalSource) (Result, error) {
	if len(source.Body) == 0 {
		return Result{}, errs.New(errs.Unreadable, "%s is empty", source.Name)
	}
	contentType := source.ContentType
	if contentType == "" {
		contentType = contentTypeOf(dispatch.KindOfBody(source.Body))
	}
	o.URL = localURL(source.Name)
	o.NoBrowser = true
	o.NoCache = true
	o.NoArchive = true
	resp := &client.Response{
		Status:   http.StatusOK,
		Header:   http.Header{"Content-Type": {contentType}},
		Body:     source.Body,
		FinalURL: &url.URL{Scheme: "file", Path: source.Name},
	}
	start := f.now()
	doc, mode, err := f.extract(ctx, resp, o)
	if err != nil {
		return Result{}, err
	}
	report, err := f.scanBody(doc, resp.Body, o)
	if err != nil {
		return Result{}, err
	}
	doc.Markdown = report.Markdown
	res := f.result(doc, mode, resp, o, start, report.Report)
	res.Envelope.URL = o.URL
	res.Envelope.FinalURL = o.URL
	res.Envelope.Cache = output.CacheBypass
	return res, nil
}

// localURL renders the URL an envelope reports for a local source.
func localURL(name string) string {
	if name == "-" {
		return "stdin"
	}
	return "file://" + name
}

// contentTypeOf maps a sniffed kind to the header a server would have sent.
func contentTypeOf(kind dispatch.Kind) string {
	switch kind {
	case dispatch.HTML:
		return "text/html; charset=utf-8"
	case dispatch.JSON:
		return "application/json"
	case dispatch.PDF:
		return "application/pdf"
	case dispatch.Plain:
		return "text/plain; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

// ParseContentType validates a caller-supplied content type.
func ParseContentType(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	media, _, err := mime.ParseMediaType(raw)
	if err != nil || !strings.Contains(media, "/") {
		return "", errs.New(errs.Usage, "bad --content-type %q, want type/subtype", raw)
	}
	return raw, nil
}
