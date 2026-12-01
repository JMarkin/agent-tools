// Package cookies reads the owner's browser cookies through sweetcookie.
package cookies

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sort"
	"strings"
	"time"

	sweetcookie "github.com/steipete/sweetcookie"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Cookie is one cookie record. A value is never printed by this package.
type Cookie struct {
	Name     string
	Value    string
	Domain   string
	Path     string
	Secure   bool
	HTTPOnly bool
	Expires  *time.Time
}

// Listed is the printable projection of a cookie: no value, ever.
type Listed struct {
	Name    string     `json:"name"`
	Domain  string     `json:"domain"`
	Expires *time.Time `json:"expires,omitempty"`
}

// Source is one loaded cookie set with the warnings of its readers.
type Source struct {
	Browser  string
	Cookies  []Cookie
	Warnings []string
}

// Inline feeds cookies without a browser. Tests and --cookie use it.
type Inline struct {
	JSON []byte
	File string
}

// Options configures a load.
type Options struct {
	URL      string
	Browser  string
	AllHosts bool
	Timeout  time.Duration
	Inline   *Inline
	// FirefoxProfile overrides Firefox discovery: a profile dir or a cookies.sqlite
	// path. Needed where the browser keeps its data outside the standard root.
	FirefoxProfile string
}

// KnownBrowsers are the values --cookies accepts besides auto and none.
var KnownBrowsers = []string{"auto", "chrome", "brave", "firefox", "safari", "edge", "none"}

// browserMap maps the CLI names onto sweetcookie sources.
var browserMap = map[string]sweetcookie.Browser{
	"chrome":  sweetcookie.BrowserChrome,
	"brave":   sweetcookie.BrowserBrave,
	"firefox": sweetcookie.BrowserFirefox,
	"safari":  sweetcookie.BrowserSafari,
	"edge":    sweetcookie.BrowserEdge,
}

// Validate rejects a browser name the contract does not list.
func Validate(browser string) error {
	for _, b := range KnownBrowsers {
		if b == browser {
			return nil
		}
	}
	return errs.New(errs.Usage, "bad --cookies %q, want one of %s", browser, strings.Join(KnownBrowsers, ", "))
}

// Load reads the selected browser profile, or nothing for "none".
func Load(ctx context.Context, o Options) (*Source, error) {
	if err := Validate(o.Browser); err != nil {
		return nil, err
	}
	if o.Browser == "none" {
		return &Source{Browser: "none"}, nil
	}
	opts := sweetcookie.Options{URL: o.URL, AllowAllHosts: o.AllHosts, Timeout: o.Timeout}
	if o.Browser != "auto" {
		opts.Browsers = []sweetcookie.Browser{browserMap[o.Browser]}
	}
	if o.FirefoxProfile != "" {
		opts.Profiles = map[sweetcookie.Browser]string{sweetcookie.BrowserFirefox: o.FirefoxProfile}
	}
	if o.Inline != nil {
		opts.Inline = sweetcookie.InlineCookies{JSON: o.Inline.JSON, File: o.Inline.File}
	}
	res, err := sweetcookie.Get(ctx, opts)
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "read %s cookies", o.Browser).
			WithHint("check that the browser is installed and its profile is readable")
	}
	src := &Source{Browser: o.Browser, Warnings: res.Warnings}
	for _, c := range res.Cookies {
		src.Cookies = append(src.Cookies, Cookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Secure:   c.Secure,
			HTTPOnly: c.HTTPOnly,
			Expires:  c.Expires,
		})
	}
	return src, nil
}

// Names returns the sorted distinct cookie names.
func (s *Source) Names() []string {
	if s == nil {
		return nil
	}
	seen := make(map[string]bool, len(s.Cookies))
	names := make([]string, 0, len(s.Cookies))
	for _, c := range s.Cookies {
		if c.Name == "" || seen[c.Name] {
			continue
		}
		seen[c.Name] = true
		names = append(names, c.Name)
	}
	sort.Strings(names)
	return names
}

// Listing returns the printable projection, sorted by name then domain.
func (s *Source) Listing() []Listed {
	if s == nil {
		return nil
	}
	out := make([]Listed, 0, len(s.Cookies))
	for _, c := range s.Cookies {
		out = append(out, Listed{Name: c.Name, Domain: c.Domain, Expires: c.Expires})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Domain < out[j].Domain
	})
	return out
}

// RequestCookies returns the loaded cookies ready for one request.
func (s *Source) RequestCookies() []*http.Cookie {
	if s == nil {
		return nil
	}
	out := make([]*http.Cookie, 0, len(s.Cookies))
	for _, c := range s.Cookies {
		//nolint:gosec // attributes come from the browser profile, not from us
		out = append(out, &http.Cookie{
			Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
			Secure: c.Secure, HttpOnly: c.HTTPOnly, Expires: expiryOf(c.Expires),
		})
	}
	return out
}

// expiryOf dereferences an optional expiry.
func expiryOf(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
}

// Fingerprint is credFP: a hash of the sorted cookie names.
func (s *Source) Fingerprint() string {
	return Fingerprint(s.Names())
}

// Fingerprint derives credFP from cookie names plus extra identity tokens such
// as an Authorization scheme. Values never enter it.
func Fingerprint(names []string, extra ...string) string {
	parts := append(append([]string{}, names...), extra...)
	if len(parts) == 0 {
		return "anon"
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}
