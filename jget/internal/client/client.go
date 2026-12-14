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
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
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
	Log         liblog.Logger
}

// Client performs guarded requests with retries.
type Client struct {
	opts      Options
	transport Transport
	log       liblog.Logger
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
	o.Log.Infof("http client: impersonate=%t http3=%t proxy=%t timeout=%s max_body=%d retries=%d",
		o.Impersonate, o.HTTP3, o.Proxy != "", o.Timeout, o.MaxBody, o.Retries)
	return &Client{opts: o, transport: tr, log: o.Log}, nil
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
		start := time.Now()
		resp, err := c.transport.Do(ctx, req)
		if err != nil {
			c.log.Debugf("%s %s failed in %s: %T", req.Method, requestTarget(req), took(start), err)
			return nil, err
		}
		c.log.Debugf("%s %s -> %d (%d bytes) in %s (attempt %d)",
			req.Method, requestTarget(req), resp.Status, len(resp.Body), took(start), attempt+1)
		c.log.Tracef("response %s: status=%d bytes=%d", requestTarget(req), resp.Status, len(resp.Body))
		if !retryableStatus(resp.Status) || attempt >= c.opts.Retries {
			return resp, nil
		}
		delay := retryDelay(resp.Header, attempt)
		c.log.Debugf("retry %d for %s in %s", resp.Status, requestTarget(req), delay)
		if err := sleepUntil(ctx, delay); err != nil {
			return nil, err
		}
	}
}

// took renders a duration at a stable millisecond resolution for log lines.
func took(start time.Time) time.Duration {
	return time.Since(start).Round(time.Millisecond)
}

// requestTarget keeps private URL components out of transport events.
func requestTarget(req *Request) string {
	if req.URL == nil {
		return ""
	}
	return liblog.URLTarget(req.URL.String())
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
