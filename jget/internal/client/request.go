package client

import (
	"context"
	"net/http"
	"net/url"
)

// Request is one HTTP request in transport-neutral form.
type Request struct {
	Method  string
	URL     *url.URL
	Header  http.Header
	Cookies []*http.Cookie
	Body    []byte
	// Redirect, when set, vetoes a redirect hop before it is followed, so a
	// credential never reaches an origin the caller did not name.
	Redirect func(to *url.URL) error
}

// Response is one HTTP response with a capped body.
type Response struct {
	Status    int
	Header    http.Header
	Body      []byte
	FinalURL  *url.URL
	Truncated bool
	// SetCookies holds every cookie the redirect chain set, oldest hop first.
	SetCookies []*http.Cookie
}

// Transport performs a request. The impersonated session and plain net/http
// both satisfy it.
type Transport interface {
	Do(ctx context.Context, req *Request) (*Response, error)
}

// allowedSchemes are the only schemes the fetcher speaks.
var allowedSchemes = map[string]bool{"http": true, "https": true}

// redirectKey hangs a request's redirect policy on its context, so the shared
// client keeps one policy and one session.
type redirectKey struct{}

// withRedirect carries the request's redirect policy in its context.
func withRedirect(ctx context.Context, check func(*url.URL) error) context.Context {
	if check == nil {
		return ctx
	}
	return context.WithValue(ctx, redirectKey{}, check)
}

// redirectAllowed runs the request's redirect policy, if it carries one.
func redirectAllowed(ctx context.Context, to *url.URL) error {
	check, ok := ctx.Value(redirectKey{}).(func(*url.URL) error)
	if !ok {
		return nil
	}
	return check(to)
}

// headers returns a copy of the request headers, never nil.
func (r *Request) headers() http.Header {
	if r.Header == nil {
		return http.Header{}
	}
	return r.Header
}

// method returns the HTTP method, GET by default.
func (r *Request) method() string {
	if r.Method == "" {
		return http.MethodGet
	}
	return r.Method
}
