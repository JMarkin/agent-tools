// Package confluence is the hand-rolled Confluence Server/Data Center REST client (D1).
package confluence

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	urlpath "path"
	"strconv"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

const (
	// maxResponse caps every JSON response; anything larger is an upstream error.
	maxResponse = 1 << 20
	// excerptCap bounds the body text quoted back on an unexpected response.
	excerptCap = 400
	// maxRedirects mirrors the net/http default of ten hops.
	maxRedirects = 10
)

// Options configures one Client. Timeout 0 falls back to the target's timeout.
type Options struct {
	Timeout   time.Duration
	DryRun    bool
	UserAgent string
	Log       liblog.Logger
}

// Client talks to one instance: base is <url>/rest/api, site is <url> for _links joins.
type Client struct {
	target string
	base   *url.URL
	site   *url.URL
	token  string
	http   *http.Client
	opts   Options
	log    liblog.Logger
}

// New validates the target and derives the two base URLs; a bad target is a config error.
func New(t *config.Target, o Options) (*Client, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	site, err := url.Parse(t.URL)
	if err != nil {
		return nil, errs.Wrap(errs.Config, err, "target %q url", t.Name)
	}
	site.Path = strings.TrimSuffix(site.Path, "/")
	site.RawPath, site.RawQuery, site.Fragment = "", "", ""
	base := *site
	base.Path += "/rest/api"
	if o.Timeout <= 0 {
		timeout, err := t.Duration()
		if err != nil {
			return nil, errs.Wrap(errs.Config, err, "target %q timeout", t.Name)
		}
		o.Timeout = timeout
	}
	if o.UserAgent == "" {
		o.UserAgent = "jconf"
	}
	o.Log.Infof("confluence %s (timeout %s, dry-run %t)", liblog.URLTarget(site.String()), o.Timeout, o.DryRun)
	return &Client{
		target: t.Name,
		base:   &base,
		site:   site,
		token:  t.Secret(),
		http:   &http.Client{CheckRedirect: redirectPolicy(site)},
		opts:   o,
		log:    o.Log,
	}, nil
}

// authHeader is the only auth this client speaks: a personal access token (D3).
func (c *Client) Instance() (target, server string) { return c.target, c.site.String() }

func (c *Client) authHeader() string { return "Bearer " + c.token }

// DryRunEnabled reports whether write helpers must call DoDry instead of Do.
func (c *Client) DryRunEnabled() bool { return c.opts.DryRun }

// Do sends one call and returns the raw response body; path is relative to /rest/api.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body any) ([]byte, error) {
	payload, err := marshalBody(body)
	if err != nil {
		return nil, err
	}
	req, err := c.request(ctx, method, path, query, payload)
	if err != nil {
		return nil, err
	}
	c.log.Debugf("%s %s (request %d bytes)", method, path, len(payload))
	c.log.Tracef("request %s %s: bytes=%d", method, path, len(payload))
	return c.send(req, method, path)
}

// DoDry builds the request Do would send and returns it unsent, for --dry-run reporting.
func (c *Client) DoDry(ctx context.Context, method, path string, query url.Values, body any) (*DryRun, error) {
	payload, err := marshalBody(body)
	if err != nil {
		return nil, err
	}
	req, err := c.request(ctx, method, path, query, payload)
	if err != nil {
		return nil, err
	}
	c.log.Infof("dry-run: %s %s (nothing sent)", method, path)
	return &DryRun{Method: method, Path: req.URL.RequestURI(), Body: payload}, nil
}

// marshalBody encodes a JSON request body; nil means "this call has no body".
func marshalBody(body any) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "encode request body")
	}
	return raw, nil
}

// request builds the authenticated call; the caller owns sending it.
func (c *Client) request(ctx context.Context, method, path string, query url.Values, payload []byte) (*http.Request, error) {
	target := *c.base
	target.Path = c.base.Path + "/" + strings.TrimPrefix(path, "/")
	target.RawQuery = ""
	if query != nil {
		target.RawQuery = query.Encode()
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "build %s %s", method, path)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", c.authHeader())
	req.Header.Set("User-Agent", c.opts.UserAgent)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// send runs the request under the per-call timeout and maps the answer to a payload or a code.
func (c *Client) send(req *http.Request, method, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(req.Context(), c.opts.Timeout)
	defer cancel()
	start := time.Now()
	resp, err := c.http.Do(req.WithContext(ctx))
	if err != nil {
		c.log.Debugf("%s %s failed in %s: %T", method, path, took(start), err)
		return nil, errs.Wrap(errs.Upstream, err, "%s %s", method, path)
	}
	defer resp.Body.Close()
	raw, over, err := textcap.Read(resp.Body, maxResponse)
	if err != nil {
		return nil, errs.Wrap(errs.Upstream, err, "read %s %s response", method, path)
	}
	c.log.Debugf("%s %s -> %d (%d bytes) in %s", method, path, resp.StatusCode, len(raw), took(start))
	c.log.Tracef("response %s %s: status=%d bytes=%d", method, path, resp.StatusCode, len(raw))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &responseError{statusError(method, resp, raw), resp.StatusCode}
	}
	if over {
		return nil, errs.New(errs.Upstream, "%s %s: response over the %d byte cap", method, path, maxResponse)
	}
	if len(raw) > 0 && !json.Valid(raw) {
		return nil, errs.New(errs.Upstream, "%s %s: %s body is not JSON: %s", method, path, resp.Status, excerpt(raw))
	}
	return raw, nil
}

type responseError struct {
	error
	status int
}

func (e *responseError) Unwrap() error { return e.error }

// HTTPStatus keeps exact status codes distinct even when they share an exit code.
func HTTPStatus(err error) int {
	var response *responseError
	if errors.As(err, &response) {
		return response.status
	}
	return 0
}

// took renders a duration at a stable millisecond resolution for log lines.
func took(start time.Time) time.Duration {
	return time.Since(start).Round(time.Millisecond)
}

func redirectPolicy(site *url.URL) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		// The server may have committed a write even if the redirect switches to GET.
		if via[0].Method != http.MethodGet || len(via) >= maxRedirects {
			return http.ErrUseLastResponse
		}
		u := req.URL
		if u.User != nil || !sameOrigin(site, u) || !withinContext(site.Path, u) {
			return http.ErrUseLastResponse
		}
		return nil
	}
}

func withinContext(base string, u *url.URL) bool {
	if strings.ContainsAny(u.Path, "\\%") || strings.Contains(strings.ToLower(u.RawPath), "%2f") {
		return false
	}
	if u.Path != "/" && urlpath.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") {
		return false
	}
	return u.Path == base || strings.HasPrefix(u.Path, base+"/")
}

// sameOrigin compares scheme, case-folded host and effective port; every other
// part of a redirect target may differ without moving the origin.
func sameOrigin(from, to *url.URL) bool {
	return strings.EqualFold(from.Scheme, to.Scheme) &&
		strings.EqualFold(from.Hostname(), to.Hostname()) &&
		effectivePort(from) == effectivePort(to)
}

// effectivePort fills in the scheme's default, so :443 and no port agree on https.
func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	}
	return ""
}

// statusError maps one non-2xx answer onto the documented exit codes.
func statusError(method string, resp *http.Response, raw []byte) error {
	status := resp.StatusCode
	msg := apiMessage(raw)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return errs.New(errs.Auth, "%s", statusText(resp, msg))
	case status == http.StatusNotFound:
		return errs.New(errs.NotFound, "%s", statusText(resp, msg))
	case status == http.StatusConflict && method != http.MethodPost:
		// A POST conflict is a duplicate title, not a version race (contracts/confluence-api.md).
		return conflictError(msg)
	case status >= 300 && status < 400:
		return errs.New(errs.Upstream, "%d redirect not followed (%s)", status, resp.Header.Get("Location"))
	case status == http.StatusTooManyRequests:
		return errs.New(errs.Upstream, "%s%s", statusText(resp, msg), retryAfter(resp))
	}
	return errs.New(errs.Upstream, "%s", statusText(resp, msg))
}

// statusText renders "<code> <text>" plus the API message when there is one.
func statusText(resp *http.Response, msg string) string {
	text := strconv.Itoa(resp.StatusCode) + " " + http.StatusText(resp.StatusCode)
	if msg == "" {
		return text
	}
	return text + ": " + msg
}

// retryAfter appends the server's Retry-After when it sent one; the client never retries.
func retryAfter(resp *http.Response) string {
	if value := resp.Header.Get("Retry-After"); value != "" {
		return " (retry after " + value + ")"
	}
	return ""
}

// conflictError words an update conflict with both versions when the message names them.
func conflictError(msg string) error {
	if sent, server, ok := conflictVersions(msg); ok {
		return errs.New(errs.Conflict, "version conflict: sent %d, server has %d", sent, server)
	}
	if msg == "" {
		return errs.New(errs.Conflict, "version conflict")
	}
	return errs.New(errs.Conflict, "version conflict: %s", msg)
}

// conflictVersions pulls the first two integers out of the server's conflict wording.
func conflictVersions(msg string) (sent, server int, ok bool) {
	var nums [2]int
	found := 0
	for i := 0; i < len(msg); i++ {
		if msg[i] < '0' || msg[i] > '9' {
			continue
		}
		end := i
		for end < len(msg) && msg[end] >= '0' && msg[end] <= '9' {
			end++
		}
		value, err := strconv.Atoi(msg[i:end])
		if err != nil || found == len(nums) {
			return 0, 0, false
		}
		nums[found] = value
		found++
		i = end - 1
	}
	if found != len(nums) {
		return 0, 0, false
	}
	return nums[0], nums[1], true
}

// apiMessage decodes Confluence's {"message": "..."}; anything else becomes an excerpt.
func apiMessage(raw []byte) string {
	var envelope struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.Message != "" {
		return clip(envelope.Message)
	}
	return excerpt(raw)
}

// excerpt renders at most excerptCap bytes of a response with the markup stripped.
func excerpt(raw []byte) string { return clip(stripTags(string(raw))) }

// stripTags drops markup so an error page stays readable on a single line.
func stripTags(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	inTag := false
	for _, r := range text {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
			out.WriteByte(' ')
		case !inTag:
			out.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

// clip bounds text to the excerpt cap without splitting a rune.
func clip(text string) string {
	body, cut := textcap.Cut(text, excerptCap)
	if !cut {
		return text
	}
	return body + "…"
}

// fetchJSON runs a GET and decodes the response into T; an empty body leaves the zero value.
func fetchJSON[T any](ctx context.Context, c *Client, path string, query url.Values) (T, error) {
	var out T
	raw, err := c.Do(ctx, http.MethodGet, path, query, nil)
	if err != nil {
		return out, err
	}
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, errs.Wrap(errs.Upstream, err, "decode %s", path)
	}
	return out, nil
}
