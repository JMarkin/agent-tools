package auth

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Credentials are the values one login form receives. Credentials come only
// from the caller: this package never reads the environment, never logs and
// never echoes a value.
type Credentials struct {
	User     string
	Password string
	OTP      string
}

// form is one discovered login form: where to post and under which names.
type form struct {
	action *url.URL
	fields url.Values
	user   string
	pass   string
	otp    string
}

// input is one form control reduced to the hints a matcher needs.
type input struct {
	name         string
	typ          string
	id           string
	placeholder  string
	autocomplete string
}

// userTokens are the hints that mark the account field, strongest first.
var userTokens = []string{"user", "email", "login", "account", "name"}

// otpTokens are the hints that mark the one-time code field.
var otpTokens = []string{"otp", "totp", "code", "token", "2fa"}

// errorSelectors are the places sites show a rejected login, most specific
// first.
var errorSelectors = []string{
	"[role=alert]", ".alert-danger", ".invalid-feedback", ".error", ".errors",
	".alert", "#error", "[class*=error]",
}

// Login discovers the login form of pageURL, submits the credentials and
// returns every cookie the server set along the way.
func Login(ctx context.Context, c *client.Client, pageURL string, creds Credentials) ([]*http.Cookie, error) {
	page, err := c.Get(ctx, pageURL, nil)
	if err != nil {
		return nil, err
	}
	if page.Status >= http.StatusBadRequest {
		return nil, errs.New(errs.Network, "login page returned %d", page.Status)
	}
	doc, err := parse(page.Body)
	if err != nil {
		return nil, err
	}
	f, err := findForm(doc, page.FinalURL)
	if err != nil {
		return nil, err
	}
	resp, err := submit(ctx, c, f, creds, page.SetCookies)
	if err != nil {
		return nil, err
	}
	return settle(resp, page.SetCookies)
}

// submit posts the filled form with the cookies the page handed out.
func submit(ctx context.Context, c *client.Client, f form, creds Credentials, cookies []*http.Cookie) (*client.Response, error) {
	body := url.Values{}
	for name, values := range f.fields {
		body[name] = values
	}
	body.Set(f.user, creds.User)
	body.Set(f.pass, creds.Password)
	if f.otp != "" && creds.OTP != "" {
		body.Set(f.otp, creds.OTP)
	}
	header := http.Header{"Content-Type": []string{"application/x-www-form-urlencoded"}}
	return c.Do(ctx, &client.Request{
		Method:  http.MethodPost,
		URL:     f.action,
		Header:  header,
		Cookies: hostCookies(cookies, f.action.Hostname()),
		Body:    []byte(body.Encode()),
	})
}

// settle classifies the answer: a password form that came back means the site
// rejected the credentials, an answer without one means the login worked.
func settle(resp *client.Response, earlier []*http.Cookie) ([]*http.Cookie, error) {
	cookies := mergeCookies(earlier, resp.SetCookies)
	doc, err := parse(resp.Body)
	if err != nil {
		return cookies, nil
	}
	if pickForm(doc) == nil {
		return cookies, nil
	}
	return nil, rejected(doc)
}

// rejected builds the typed error for a form that came back with a complaint.
func rejected(doc *goquery.Document) error {
	msg := "the login form came back unchanged, so the site rejected the credentials"
	if text := errorText(doc); text != "" {
		msg = "login rejected: " + text
	}
	return errs.New(errs.Failure, "%s", msg).
		WithHint("check JGET_LOGIN_<NAME>_USER and _PASSWORD, and the TOTP secret when the site asks for a code")
}

// findForm locates the password form on a page and resolves where it posts.
func findForm(doc *goquery.Document, base *url.URL) (form, error) {
	sel := pickForm(doc)
	if sel == nil {
		return form{}, errs.New(errs.Failure, "no login form with a password field on the page").
			WithHint("point login at the page that renders the form, or reuse a logged-in browser profile with --cookies")
	}
	in := inputs(sel)
	pass, ok := passwordField(in)
	if !ok {
		return form{}, errs.New(errs.Failure, "the login form has no named password field")
	}
	user, ok := chooseUser(in)
	if !ok {
		return form{}, errs.New(errs.Failure, "the login form has no account field").
			WithHint("log in with a browser and reuse the profile with --cookies")
	}
	f := form{action: actionURL(sel, base), fields: hiddenFields(sel), user: user, pass: pass}
	if otp, ok := chooseOTP(in); ok {
		f.otp = otp
	}
	return f, nil
}

// pickForm returns the form holding a password input, preferring one that posts.
func pickForm(doc *goquery.Document) *goquery.Selection {
	var found *goquery.Selection
	doc.Find("form").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		if s.Find("input[type=password]").Length() == 0 {
			return true
		}
		if strings.EqualFold(s.AttrOr("method", "get"), http.MethodPost) {
			found = s
			return false
		}
		if found == nil {
			found = s
		}
		return true
	})
	return found
}

// inputs reduces the controls of one form to their matching hints.
func inputs(sel *goquery.Selection) []input {
	out := make([]input, 0, 8)
	sel.Find("input").Each(func(_ int, s *goquery.Selection) {
		name, ok := fieldName(s)
		if !ok {
			return
		}
		out = append(out, input{
			name:         name,
			typ:          strings.ToLower(s.AttrOr("type", "text")),
			id:           s.AttrOr("id", ""),
			placeholder:  s.AttrOr("placeholder", ""),
			autocomplete: strings.ToLower(s.AttrOr("autocomplete", "")),
		})
	})
	return out
}

// fieldName returns the key a control submits under.
func fieldName(s *goquery.Selection) (string, bool) {
	if name := strings.TrimSpace(s.AttrOr("name", "")); name != "" {
		return name, true
	}
	if id := strings.TrimSpace(s.AttrOr("id", "")); id != "" {
		return id, true
	}
	return "", false
}

// passwordField returns the name of the password input.
func passwordField(in []input) (string, bool) {
	for _, f := range in {
		if f.typ == "password" {
			return f.name, true
		}
	}
	return "", false
}

// chooseUser returns the field that carries the account name.
func chooseUser(in []input) (string, bool) {
	for _, f := range in {
		if f.typ == "email" || f.autocomplete == "username" {
			return f.name, true
		}
	}
	for _, token := range userTokens {
		for _, f := range in {
			if textInput(f) && hasToken(f, token) {
				return f.name, true
			}
		}
	}
	for _, f := range in {
		if textInput(f) {
			return f.name, true
		}
	}
	return "", false
}

// chooseOTP returns the field that carries a one-time code.
func chooseOTP(in []input) (string, bool) {
	for _, token := range otpTokens {
		for _, f := range in {
			if textInput(f) && hasToken(f, token) {
				return f.name, true
			}
		}
	}
	return "", false
}

// textInput reports whether a control takes free text, never a secret or a
// value the browser resubmits unchanged.
func textInput(f input) bool {
	return f.typ == "text" || f.typ == "email" || f.typ == "tel" || f.typ == ""
}

// hasToken reports whether a control carries token in its name, id or hint.
func hasToken(f input, token string) bool {
	return strings.Contains(strings.ToLower(f.name), token) ||
		strings.Contains(strings.ToLower(f.id), token) ||
		strings.Contains(strings.ToLower(f.placeholder), token)
}

// hiddenFields copies the controls the browser would resubmit unchanged, so a
// CSRF field survives the fill.
func hiddenFields(sel *goquery.Selection) url.Values {
	out := url.Values{}
	sel.Find("input[type=hidden][name]").Each(func(_ int, s *goquery.Selection) {
		out.Set(s.AttrOr("name", ""), s.AttrOr("value", ""))
	})
	return out
}

// actionURL resolves the form target against the page URL.
func actionURL(sel *goquery.Selection, base *url.URL) *url.URL {
	raw := strings.TrimSpace(sel.AttrOr("action", ""))
	if raw == "" || base == nil {
		return base
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return base
	}
	return base.ResolveReference(ref)
}

// errorText returns the complaint a rejected login left on the page.
func errorText(doc *goquery.Document) string {
	for _, selector := range errorSelectors {
		if text := strings.TrimSpace(doc.Find(selector).First().Text()); text != "" {
			return shorten(text)
		}
	}
	return ""
}

// shorten caps a free-text complaint so one hostile page cannot flood stderr.
func shorten(text string) string {
	if len([]rune(text)) <= 200 {
		return text
	}
	return string([]rune(text)[:200]) + "…"
}

// mergeCookies unions two cookie lists, the later cookie winning on a name clash.
func mergeCookies(earlier, later []*http.Cookie) []*http.Cookie {
	all := make([]*http.Cookie, 0, len(earlier)+len(later))
	all = append(append(all, earlier...), later...)
	positions := make(map[string]int, len(all))
	out := make([]*http.Cookie, 0, len(all))
	for _, c := range all {
		if at, ok := positions[c.Name]; ok {
			out[at] = c
			continue
		}
		positions[c.Name] = len(out)
		out = append(out, c)
	}
	return out
}

// hostCookies drops the cookies of other hosts, so an SSO hop cannot leak its
// cookies to the site being logged into.
func hostCookies(cookies []*http.Cookie, host string) []*http.Cookie {
	out := make([]*http.Cookie, 0, len(cookies))
	for _, c := range cookies {
		if cookieFitsHost(c, host) {
			out = append(out, c)
		}
	}
	return out
}

// cookieFitsHost applies the domain-match rule: an empty Domain is host-only.
func cookieFitsHost(c *http.Cookie, host string) bool {
	if c.Domain == "" {
		return true
	}
	host = strings.ToLower(host)
	domain := strings.ToLower(strings.TrimPrefix(c.Domain, "."))
	if net.ParseIP(host) != nil || net.ParseIP(domain) != nil {
		return host == domain // an IP literal has no subdomains
	}
	// shortcut: no public-suffix list, so a cookie for ".com" still matches here.
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// parse reads a page into a queryable document.
func parse(body []byte) (*goquery.Document, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, errs.Wrap(errs.Unreadable, err, "parse the login page")
	}
	return doc, nil
}
