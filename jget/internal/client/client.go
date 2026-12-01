package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fingerprint"
)

// DefaultMaxBody caps a response when the caller sets no limit.
const DefaultMaxBody int64 = 8 << 20

// maxRetryDelay is the longest single backoff, so a Retry-After of an hour
// cannot stall an agent.
const maxRetryDelay = 5 * time.Second

// Options configures the HTTP client.
type Options struct {
	Timeout     time.Duration
	MaxBody     int64
	Retries     int
	Proxy       string
	Impersonate bool
	HTTP3       bool
	Profile     *fingerprint.Profile
	Guard       *Guard
	RootCAs     *x509.CertPool
}

// Client performs guarded requests with retries.
type Client struct {
	opts      Options
	transport Transport
}

// New builds the configured client.
func New(o Options) (*Client, error) {
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	if o.MaxBody <= 0 {
		o.MaxBody = DefaultMaxBody
	}
	if o.Guard == nil {
		guard, err := NewGuard(false, nil)
		if err != nil {
			return nil, err
		}
		o.Guard = guard
	}
	var (
		tr  Transport
		err error
	)
	if o.Impersonate {
		tr, err = newAzureTransport(o)
	} else {
		tr, err = newPlainTransport(o)
	}
	if err != nil {
		return nil, err
	}
	return &Client{opts: o, transport: tr}, nil
}

// Get fetches one URL.
func (c *Client) Get(ctx context.Context, rawURL string, header http.Header) (*Response, error) {
	return c.Do(ctx, &Request{Method: http.MethodGet, URL: mustParse(rawURL), Header: header})
}

// Head asks for the headers of one URL.
func (c *Client) Head(ctx context.Context, rawURL string, header http.Header) (*Response, error) {
	return c.Do(ctx, &Request{Method: http.MethodHead, URL: mustParse(rawURL), Header: header})
}

// Do performs one request, retrying a 429 or 503 that carries Retry-After.
func (c *Client) Do(ctx context.Context, req *Request) (*Response, error) {
	if req.URL == nil {
		return nil, errs.New(errs.Usage, "request has no URL")
	}
	if !allowedSchemes[req.URL.Scheme] {
		return nil, errs.New(errs.Usage, "unsupported scheme %q", req.URL.Scheme)
	}
	if err := c.opts.Guard.CheckURL(ctx, req.URL); err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		resp, err := c.transport.Do(ctx, req)
		if err != nil {
			return nil, err
		}
		if !retryableStatus(resp.Status) || attempt >= c.opts.Retries {
			return resp, nil
		}
		if err := sleepUntil(ctx, retryDelay(resp.Header, attempt)); err != nil {
			return nil, err
		}
	}
}

// retryableStatus reports whether a status is worth another attempt.
func retryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable
}

// retryDelay honors Retry-After and falls back to exponential backoff.
func retryDelay(h http.Header, attempt int) time.Duration {
	if raw := strings.TrimSpace(h.Get("Retry-After")); raw != "" {
		if secs, err := strconv.Atoi(raw); err == nil && secs >= 0 {
			return min(time.Duration(secs)*time.Second, maxRetryDelay)
		}
		if at, err := http.ParseTime(raw); err == nil {
			if d := time.Until(at); d > 0 {
				return min(d, maxRetryDelay)
			}
			return 0
		}
	}
	return min(time.Duration(100<<attempt)*time.Millisecond, maxRetryDelay)
}

// mustParse parses a URL the caller already validated, or returns nil which Do
// rejects with a usage error.
func mustParse(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	return u
}

// tlsClientConfig builds the TLS config, trusting extra roots when given.
func tlsClientConfig(roots *x509.CertPool) *tls.Config {
	if roots == nil {
		return &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
}
