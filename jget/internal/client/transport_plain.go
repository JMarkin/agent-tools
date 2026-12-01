package client

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fingerprint"
)

// maxRedirects caps one fetch. More than this is a loop, not a redirect chain.
const maxRedirects = 10

// plainTransport is the --no-impersonate path: stock net/http.
type plainTransport struct {
	http    *http.Client
	profile *fingerprint.Profile
	maxBody int64
}

// newPlainTransport builds the stock Go client behind the guard.
func newPlainTransport(o Options) (*plainTransport, error) {
	tr := &http.Transport{
		DialContext:           o.Guard.DialContext,
		TLSHandshakeTimeout:   o.Timeout,
		ResponseHeaderTimeout: o.Timeout,
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   4,
		TLSClientConfig:       tlsClientConfig(o.RootCAs),
	}
	tr.Proxy = http.ProxyFromEnvironment
	if o.Proxy != "" {
		proxyURL, err := url.Parse(o.Proxy)
		if err != nil {
			return nil, errs.Wrap(errs.Usage, err, "bad proxy %q", o.Proxy)
		}
		tr.Proxy = http.ProxyURL(proxyURL)
	}
	cl := &http.Client{
		Transport:     tr,
		Timeout:       o.Timeout,
		CheckRedirect: redirectPolicy(o.Guard),
	}
	return &plainTransport{http: cl, profile: o.Profile, maxBody: o.MaxBody}, nil
}

// Do performs one request.
func (t *plainTransport) Do(ctx context.Context, req *Request) (*Response, error) {
	var body io.Reader
	if len(req.Body) > 0 {
		body = bytes.NewReader(req.Body)
	}
	ctx, span := withCookieSpan(ctx)
	hr, err := http.NewRequestWithContext(withRedirect(ctx, req.Redirect), req.method(), req.URL.String(), body)
	if err != nil {
		return nil, errs.Wrap(errs.Usage, err, "build request for %s", req.URL)
	}
	applyProfile(hr.Header, t.profile)
	for k, v := range req.headers() {
		hr.Header[k] = v
	}
	for _, c := range req.Cookies {
		hr.AddCookie(c)
	}
	resp, err := t.http.Do(hr)
	if err != nil {
		return nil, networkError(req.URL, err)
	}
	defer resp.Body.Close()
	payload, truncated, err := readCapped(resp.Body, t.maxBody, resp.Header.Get("Content-Encoding"))
	if err != nil {
		return nil, networkError(req.URL, err)
	}
	final, err := validURL(resp.Request.URL.String())
	if err != nil {
		return nil, err
	}
	return &Response{
		Status:     resp.StatusCode,
		Header:     resp.Header,
		Body:       payload,
		FinalURL:   final,
		Truncated:  truncated,
		SetCookies: append(span.cookies, hopCookies(resp.Header)...),
	}, nil
}

// applyProfile writes the fingerprint headers into a header map.
func applyProfile(dst http.Header, p *fingerprint.Profile) {
	if p == nil {
		return
	}
	for _, h := range p.Headers {
		dst.Set(h.Name, h.Value)
	}
}

// redirectPolicy validates every hop, keeps its cookies and stops runaway chains.
func redirectPolicy(g *Guard) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errs.New(errs.Network, "stopped after %d redirects", maxRedirects)
		}
		if req.Response != nil {
			spanFrom(req.Context()).add(req.Response.Header)
		}
		if err := g.CheckURL(req.Context(), req.URL); err != nil {
			return err
		}
		return redirectAllowed(req.Context(), req.URL)
	}
}

// validURL parses an absolute URL and rejects the schemes we do not speak.
func validURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errs.Wrap(errs.Usage, err, "bad URL %q", raw)
	}
	if !allowedSchemes[u.Scheme] {
		return nil, errs.New(errs.Usage, "unsupported scheme %q in %q", u.Scheme, raw)
	}
	return u, nil
}

// networkError classifies a transport failure.
func networkError(u *url.URL, err error) error {
	var typed *errs.Error
	if errors.As(err, &typed) {
		return err
	}
	if os.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded) {
		return errs.Wrap(errs.Network, err, "request to %s timed out", u.Host)
	}
	return errs.Wrap(errs.Network, err, "request to %s failed", u.Host)
}

// readCapped reads at most limit bytes, decompressing afterwards.
func readCapped(r io.Reader, limit int64, encoding string) (data []byte, truncated bool, err error) {
	if limit <= 0 {
		limit = DefaultMaxBody
	}
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, false, err
	}
	if len(raw) == 0 {
		// A bodiless 304 or HEAD still carries Content-Encoding; gzip on zero bytes is io.EOF.
		return nil, false, nil
	}
	truncated = int64(len(raw)) > limit
	if truncated {
		raw = raw[:limit]
	}
	decoded, cut, err := decompress(raw, encoding, limit)
	if err != nil {
		return nil, false, err
	}
	return decoded, truncated || cut, nil
}

// decompress decodes the encodings the fingerprint advertises.
func decompress(body []byte, encoding string, limit int64) (data []byte, truncated bool, err error) {
	var reader io.Reader
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "gzip", "x-gzip":
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, false, err
		}
		defer zr.Close()
		reader = zr
	case "deflate":
		zr, err := zlib.NewReader(bytes.NewReader(body))
		if err != nil {
			fr := flate.NewReader(bytes.NewReader(body))
			defer fr.Close()
			reader = fr
			break
		}
		defer zr.Close()
		reader = zr
	case "br":
		reader = brotli.NewReader(bytes.NewReader(body))
	case "zstd":
		zr, err := zstd.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, false, err
		}
		defer zr.Close()
		reader = zr
	default:
		// identity, empty, or an encoding we cannot read: pass the bytes through.
		return body, false, nil
	}
	out, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(out)) > limit {
		return out[:limit], true, nil
	}
	return out, false, nil
}

// sleepUntil waits for d or for the context to end.
func sleepUntil(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return errs.Wrap(errs.Network, ctx.Err(), "request canceled")
	case <-timer.C:
		return nil
	}
}
