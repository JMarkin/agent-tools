package site

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/html"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Provider matches the URLs of one site. The body comes from either contract
// below: an Extractor converts the page it was handed, a Requester makes its own
// request. A provider that offers neither is a programming error, not a page.
type Provider interface {
	Name() string
	Match(u *url.URL) bool
}

// Extractor is a provider that converts the page body it was handed.
type Extractor interface {
	Extract(body []byte, u *url.URL) (content.Document, error)
}

// Getter performs one extra request for a provider with the credentials of the
// page request it was built for. A non-2xx status is not an error, so the
// provider can tell 401 from 404.
type Getter func(ctx context.Context, u *url.URL) (body []byte, status int, err error)

// Requester is a provider that needs a second request to build its document.
// The request state lives in the getter, never on the provider: several fetches
// with different credentials may run at once.
type Requester interface {
	Body(ctx context.Context, page []byte, u *url.URL, get Getter) (content.Document, error)
}

// AuthRefused marks an answer that is a login page rather than the requested
// page. The registry never falls back to the generic path for it: converting a
// login form would store it as page content.
type AuthRefused struct {
	Cause error
}

// Error implements error.
func (e *AuthRefused) Error() string { return e.Cause.Error() }

// Unwrap exposes the cause, which carries the exit code.
func (e *AuthRefused) Unwrap() error { return e.Cause }

// Registry holds providers in match order.
type Registry struct {
	providers []Provider
}

// New builds a registry. The first provider whose Match returns true wins.
func New(providers ...Provider) *Registry {
	return &Registry{providers: providers}
}

// Lookup returns the provider for the URL, or nil when nothing matches.
func (r *Registry) Lookup(u *url.URL) Provider {
	for _, p := range r.providers {
		if p.Match(u) {
			return p
		}
	}
	return nil
}

// Extract runs the matching provider. A provider failure becomes a warning and
// the generic path runs instead; an unmatched URL goes straight to generic.
func (r *Registry) Extract(ctx context.Context, body []byte, u *url.URL, get Getter) (content.Document, error) {
	p := r.Lookup(u)
	if p == nil {
		return generic(body, u)
	}
	doc, err := extract(ctx, p, body, u, get)
	if err == nil {
		return doc, nil
	}
	var login *AuthRefused
	if errors.As(err, &login) {
		return content.Document{}, err
	}
	doc, gerr := generic(body, u)
	if gerr != nil {
		return content.Document{}, gerr
	}
	doc.Warnings = append(doc.Warnings, fmt.Sprintf("provider %s failed: %v", p.Name(), err))
	return doc, nil
}

// extract calls the richest contract the provider offers.
func extract(ctx context.Context, p Provider, body []byte, u *url.URL, get Getter) (content.Document, error) {
	if requester, ok := p.(Requester); ok {
		return requester.Body(ctx, body, u, get)
	}
	if extractor, ok := p.(Extractor); ok {
		return extractor.Extract(body, u)
	}
	return content.Document{}, errs.New(errs.Unreadable, "provider %s offers no extraction", p.Name())
}

// generic converts any page with the shared extractor.
func generic(body []byte, u *url.URL) (content.Document, error) {
	doc, err := html.Convert(body, html.Options{BaseURL: u})
	if err != nil {
		return content.Document{}, err
	}
	doc.Provider = "generic"
	return doc, nil
}
