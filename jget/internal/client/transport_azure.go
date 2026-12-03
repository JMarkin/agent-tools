package client

import (
	"context"
	"crypto/x509"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	azuretls "github.com/Noooste/azuretls-client"
	utls "github.com/Noooste/utls"
	"golang.org/x/net/http/httpproxy"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fingerprint"
)

// http3Settings is the QUIC SETTINGS frame and pseudo-header order this build
// offers. HTTP/3 is opt-in; HTTP/2 remains the default.
//
// shortcut: one SETTINGS profile, add per-browser variants when a site
// fingerprints HTTP/3 specifically.
const http3Settings = "1:16383;7:100;GREASE|m,s,a,p"

// azureTransport is the impersonated path: azuretls with a browser fingerprint.
type azureTransport struct {
	session *azuretls.Session
	profile fingerprint.Profile
	guard   *Guard
	maxBody int64
	// http3 is this transport's own setting; the request carries it, so no fetch
	// rewrites state another concurrent fetch reads.
	http3 bool
	// envProxy is set when the environment names a proxy that --proxy does not override.
	envProxy bool
	// mu guards the session proxy: azuretls holds one proxy for the whole session.
	mu      sync.Mutex
	applied string
}

// applyHTTP3 turns on HTTP/3 when the caller asked for it.
func applyHTTP3(s *azuretls.Session, o Options) error {
	if !o.HTTP3 {
		return nil
	}
	if err := s.ApplyHTTP3(http3Settings); err != nil {
		return errs.Wrap(errs.Usage, err, "http/3 settings are not supported").
			WithHint("drop --http3 to use HTTP/2")
	}
	return nil
}

// newAzureTransport builds an azuretls session that presents the profile.
func newAzureTransport(o Options) (*azureTransport, error) {
	if o.Profile == nil {
		return nil, errs.New(errs.Usage, "impersonation needs a browser profile")
	}
	s := azuretls.NewSession()
	s.Browser = o.Profile.Browser
	s.UserAgent = o.Profile.UserAgent
	s.TimeOut = o.Timeout
	s.MaxRedirects = maxRedirects
	s.DisableAutoDecompression = true
	guard := o.Guard
	if guard == nil {
		guard, _ = NewGuard(false, nil)
	}
	s.ModifyDialer = func(d *net.Dialer) error {
		d.Control = guard.Control
		return nil
	}
	if err := setSessionProxy(s, o.Proxy); err != nil {
		return nil, err
	}
	if err := applyHTTP3(s, o); err != nil {
		return nil, err
	}
	if o.RootCAs != nil {
		s.ModifyConfig = func(c *utls.Config) error {
			c.RootCAs = o.RootCAs
			return nil
		}
	}
	s.CheckRedirect = func(req *azuretls.Request, via []*azuretls.Request) error {
		if len(via) >= maxRedirects {
			return errs.New(errs.Network, "stopped after %d redirects", maxRedirects)
		}
		if req.Response != nil {
			spanFrom(req.Context()).add(http.Header(req.Response.Header))
		}
		u, err := validURL(req.Url)
		if err != nil {
			return err
		}
		if err := guard.CheckURL(context.Background(), u); err != nil {
			return err
		}
		return redirectAllowed(req.Context(), u)
	}
	return &azureTransport{
		session:  s,
		profile:  *o.Profile,
		guard:    guard,
		maxBody:  o.MaxBody,
		http3:    o.HTTP3,
		envProxy: envProxyUsed(o.Proxy),
	}, nil
}

// Do performs one request and caps the body.
func (t *azureTransport) Do(ctx context.Context, req *Request) (*Response, error) {
	if t.envProxy {
		t.mu.Lock()
		defer t.mu.Unlock()
		if err := t.useEnvProxy(req.URL); err != nil {
			return nil, err
		}
	}
	ctx, span := withCookieSpan(ctx)
	r := &azuretls.Request{
		Method:         req.method(),
		Url:            req.URL.String(),
		Body:           req.Body,
		TimeOut:        t.session.TimeOut,
		ForceHTTP3:     t.http3,
		IgnoreBody:     true,
		OrderedHeaders: t.orderedHeaders(req),
	}
	r.SetContext(withRedirect(ctx, req.Redirect))
	resp, err := t.session.Do(r)
	if err != nil && r.ForceHTTP3 {
		// QUIC is often filtered: fall back once before giving up. Clearing the
		// toggle is not enough, an Alt-Svc h3 entry for the host reselects HTTP/3,
		// so force HTTP/1.1. The retry is this request's own: the session keeps
		// HTTP/3 for every other fetch.
		r.ForceHTTP3 = false
		r.ForceHTTP1 = true
		resp, err = t.session.Do(r)
	}
	if err != nil {
		return nil, networkError(req.URL, err)
	}
	defer func() { _ = resp.CloseBody() }()
	payload, truncated, err := readCapped(resp.RawBody, t.maxBody, resp.Header.Get("Content-Encoding"))
	if err != nil {
		return nil, networkError(req.URL, err)
	}
	final, err := validURL(resp.Url)
	if err != nil {
		return nil, err
	}
	return &Response{
		Status:     resp.StatusCode,
		Header:     http.Header(resp.Header),
		Body:       payload,
		FinalURL:   final,
		Truncated:  truncated,
		SetCookies: append(span.cookies, hopCookies(http.Header(resp.Header))...),
	}, nil
}

// setSessionProxy installs --proxy on the session, which wins over the environment.
func setSessionProxy(s *azuretls.Session, proxy string) error {
	if proxy == "" {
		return nil
	}
	if err := s.SetProxy(proxy); err != nil {
		return errs.Wrap(errs.Usage, err, "bad proxy %q", proxy)
	}
	return nil
}

// useEnvProxy installs the proxy the environment picks for target.
//
// shortcut: the session keeps one proxy chosen from the first URL, so redirect
// hops ignore NO_PROXY, and an env proxy serializes Do; upgrade for per-request proxy.
func (t *azureTransport) useEnvProxy(target *url.URL) error {
	if !t.envProxy {
		return nil
	}
	want, err := envProxy(target)
	if err != nil {
		return err
	}
	if want == t.applied {
		return nil
	}
	if want == "" {
		t.session.ClearProxy()
	} else if err := t.session.SetProxy(want); err != nil {
		return errs.Wrap(errs.Usage, err, "bad proxy %q", want)
	}
	t.applied = want
	return nil
}

// envProxy resolves HTTP(S)_PROXY for target, honoring the NO_PROXY exclusions.
func envProxy(target *url.URL) (string, error) {
	u, err := httpproxy.FromEnvironment().ProxyFunc()(target)
	if err != nil {
		return "", errs.Wrap(errs.Usage, err, "resolve the proxy for %s", target.Host)
	}
	if u == nil {
		return "", nil
	}
	return u.String(), nil
}

// envProxyUsed reports whether the environment, not --proxy, decides the proxy.
func envProxyUsed(explicit string) bool {
	if explicit != "" {
		return false
	}
	cfg := httpproxy.FromEnvironment()
	return cfg.HTTPProxy != "" || cfg.HTTPSProxy != ""
}

// orderedHeaders renders the profile order with the caller's overrides applied.
func (t *azureTransport) orderedHeaders(req *Request) azuretls.OrderedHeaders {
	overrides := req.headers()
	out := make(azuretls.OrderedHeaders, 0, len(t.profile.Headers)+len(overrides))
	for _, h := range t.profile.Headers {
		if values, ok := overrides[http.CanonicalHeaderKey(h.Name)]; ok {
			out.Set(h.Name, values...)
			continue
		}
		out.Set(h.Name, h.Value)
	}
	for name, values := range overrides {
		if t.profileHas(name) {
			continue
		}
		out.Set(name, values...)
	}
	if cookie := cookieHeader(req.Cookies); cookie != "" {
		out.Set("cookie", cookie)
	}
	return out
}

// cookieHeader renders explicit cookies as one Cookie header value.
func cookieHeader(cookies []*http.Cookie) string {
	parts := make([]string, 0, len(cookies))
	for _, c := range cookies {
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}

// profileHas reports whether the profile already sends a header.
func (t *azureTransport) profileHas(name string) bool {
	for _, h := range t.profile.Headers {
		if http.CanonicalHeaderKey(h.Name) == http.CanonicalHeaderKey(name) {
			return true
		}
	}
	return false
}

// roots returns the configured test roots, if any.
var _ = x509.NewCertPool
