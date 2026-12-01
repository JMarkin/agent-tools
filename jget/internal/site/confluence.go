package site

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Instance names one Confluence deployment the settings trust. Only the origin
// matters here: an entry says "this host is Confluence", never a credential.
type Instance struct {
	Origin string
}

// Confluence reads Server and Data Center pages. Cloud is out of scope: it
// answers a plain request with a JavaScript shell.
type Confluence struct {
	instances []Instance
}

// NewConfluence builds the provider for the origins the settings name.
func NewConfluence(instances []Instance) Confluence {
	return Confluence{instances: instances}
}

// Name implements Provider.
func (Confluence) Name() string { return "confluence" }

// Match implements Provider: /spaces/<KEY>/pages/<n> and /display/<KEY>/<Title>
// are Confluence shapes on any host, while ?pageId= and a bare /pages/<n> are
// claimed only for an origin the settings name, because other sites serve them.
func (c Confluence) Match(u *url.URL) bool {
	if u == nil {
		return false
	}
	return c.configured(u) || shapePage(u)
}

// Body implements Requester: the content interface when the URL carries a page
// identity, the content region the server already rendered otherwise.
func (c Confluence) Body(ctx context.Context, page []byte, u *url.URL, get Getter) (content.Document, error) {
	if loginForm(page) {
		return content.Document{}, c.loginRefusal(u)
	}
	id := pageID(u)
	if id == "" {
		return fromPage(page, u)
	}
	return c.fromAPI(ctx, u, id, get)
}

// fromAPI reads the page from the REST v1 content interface, which returns the
// body already rendered to HTML.
func (c Confluence) fromAPI(ctx context.Context, u *url.URL, id string, get Getter) (content.Document, error) {
	if get == nil {
		return content.Document{}, errs.New(errs.Unreadable, "no getter for the content interface")
	}
	body, status, err := get(ctx, contentAPI(u, id))
	if err != nil {
		return content.Document{}, err
	}
	if err := c.contentStatus(u, status); err != nil {
		return content.Document{}, err
	}
	var payload confluencePage
	if !json.Valid(body) {
		return content.Document{}, c.authProblem(u, noJSONReason(body))
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return content.Document{}, c.authProblem(u, "the content interface answered no page")
	}
	if strings.TrimSpace(payload.ID) == "" {
		return content.Document{}, c.authProblem(u, "the content interface answered no page identity")
	}
	if strings.TrimSpace(payload.Body.View.Value) == "" {
		return content.Document{}, errs.New(errs.Unreadable, "confluence page %s carries no rendered body", u)
	}
	return confluenceDocument(payload, origin(u))
}

// fromPage converts the content region of the page HTML a Data Center server
// rendered, so a URL without a page identity yields the same shape.
func fromPage(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	region := first(doc, "#main-content", ".wiki-content", "#content")
	if region == nil {
		return content.Document{}, errs.New(errs.Unreadable, "confluence page %s carries no content region", u)
	}
	markup, err := region.Html()
	if err != nil {
		return content.Document{}, errs.Wrap(errs.Unreadable, err, "read the confluence content region")
	}
	markdown, err := confluenceMarkdown(markup, u)
	if err != nil {
		return content.Document{}, err
	}
	return content.Document{
		Title:        confluenceTitle(doc),
		Byline:       meta(doc, `meta[name="author"]`),
		SiteName:     meta(doc, `meta[name="confluence-space-name"]`),
		Markdown:     markdown,
		Provider:     "confluence",
		SourceMarkup: []byte(markup),
	}, nil
}

// configured reports whether the settings name this URL's origin as an instance.
func (c Confluence) configured(u *url.URL) bool {
	for _, instance := range c.instances {
		if instance.serves(u) {
			return true
		}
	}
	return false
}

// serves reports whether the entry speaks for the URL's origin.
func (i Instance) serves(u *url.URL) bool {
	entry, err := url.Parse(strings.TrimSpace(i.Origin))
	if err != nil || entry.Host == "" {
		return false
	}
	return OriginKey(entry) == OriginKey(u)
}

// shapePage reports a URL path only Confluence serves: a /display/<KEY>/<Title>
// short link or a /spaces/<KEY>/pages/<n> page.
func shapePage(u *url.URL) bool {
	segments := pathSegments(u.Path)
	for i, segment := range segments {
		switch {
		case segment == "display" && i+2 < len(segments):
			return true
		case segment == "pages" && i >= 2 && segments[i-2] == "spaces" && i+1 < len(segments) && isDigits(segments[i+1]):
			return true
		}
	}
	return false
}

// pageID reads the numeric page identity from the URL alone. Selection happens
// before a body exists, and taking an identity from a response would let a page
// aim the credential elsewhere.
func pageID(u *url.URL) string {
	if id := u.Query().Get("pageId"); isDigits(id) {
		return id
	}
	segments := pathSegments(u.Path)
	for i := 0; i+1 < len(segments); i++ {
		if segments[i] != "pages" || !isDigits(segments[i+1]) {
			continue
		}
		// <host>/pages/<n> is a common path outside Confluence, so the bare form is
		// claimed only with a trailing title or a /spaces/<KEY>/ parent
		if i+2 < len(segments) || (i >= 2 && segments[i-2] == "spaces") {
			return segments[i+1]
		}
	}
	return ""
}

// contextPath is the deployment context the page URL carries: the prefix before
// its /pages/ or /spaces/ segment, else a leading /wiki, else empty at the root.
func contextPath(path string) string {
	segments := pathSegments(path)
	for i, segment := range segments {
		if segment == "pages" || segment == "spaces" {
			return prefixPath(segments[:i])
		}
	}
	if len(segments) > 0 && segments[0] == "wiki" {
		return "/wiki"
	}
	return ""
}

// prefixPath renders the leading segments of a path as a context path.
func prefixPath(segments []string) string {
	if len(segments) == 0 {
		return ""
	}
	return "/" + strings.Join(segments, "/")
}

// contentAPI builds the content-interface URL from the page origin and its
// context path, and from nothing a response said.
func contentAPI(u *url.URL, id string) *url.URL {
	return &url.URL{
		Scheme:   u.Scheme,
		Host:     u.Host,
		Path:     contextPath(u.Path) + "/rest/api/content/" + id,
		RawQuery: "expand=body.view,space,version,history",
	}
}

// contentStatus turns a failed content-interface answer into the error the
// registry reports. Neither message carries a request header.
func (c Confluence) contentStatus(u *url.URL, status int) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return c.authProblem(u, fmt.Sprintf("the content interface answered http %d", status))
	case status < http.StatusOK || status > 299:
		return errs.New(errs.Network, "confluence content interface answered %d for %s", status, u)
	}
	return nil
}

// loginMarks are the paths a login page, an SSO landing or an identity provider
// hop carries; an answer pointing at one is not the page that was asked for.
var loginMarks = []string{"/login.action", "/login", "/sso", "/idp"}

// loginRefusal reports the instance's login form, which the registry may not
// paper over with the generic path: a login page is not page content.
func (c Confluence) loginRefusal(u *url.URL) error {
	return &AuthRefused{Cause: c.authProblem(u, "the instance answered its login form instead of the page")}
}

// loginForm reports whether the HTML is the instance's sign-in form.
func loginForm(page []byte) bool {
	doc, err := parse(page)
	if err != nil {
		return false
	}
	return first(doc, "#loginform", "#loginForm", `form[action*="login.action"]`,
		`form[action*="/login"]`, `form[action*="/sso"]`, `input[name="os_username"]`) != nil
}

// authProblem reports an answer that is a login page or an SSO landing rather
// than content. The message names the entry to fix and never a credential; an
// unconfigured origin hears why the URL was taken for a Confluence page.
func (c Confluence) authProblem(u *url.URL, reason string) error {
	if c.configured(u) {
		return errs.New(errs.Network,
			"confluence authentication failed for %s: %s; check the [[confluence.instances]] entry for %s in .jget/settings.toml",
			u, reason, origin(u))
	}
	return errs.New(errs.Network,
		"confluence took %s for a page because of its URL shape: %s; add the [[confluence.instances]] entry for %s in .jget/settings.toml",
		u, reason, origin(u))
}

// noJSONReason tells a login or SSO answer from any other non-JSON one.
func noJSONReason(body []byte) string {
	if mark := loginPath(body); mark != "" {
		return "the instance redirected to " + mark + " and answered no JSON"
	}
	return "the content interface answered no JSON where JSON was expected"
}

// loginTargets are the attributes a sign-in or SSO hop names its destination
// in: a form action, a meta refresh and a link.
var loginTargets = []struct{ selector, attr string }{
	{`form[action]`, "action"},
	{`meta[http-equiv="refresh"]`, "content"},
	{`a[href]`, "href"},
}

// loginPath reports the login or SSO path an answer points at, empty when none.
// Only a URL on the page counts: a word in body text is not a redirect.
func loginPath(body []byte) string {
	doc, err := parse(body)
	if err != nil {
		return ""
	}
	for _, target := range loginTargets {
		if mark := loginMark(doc.Find(target.selector), target.attr); mark != "" {
			return mark
		}
	}
	return ""
}

// loginMark returns the login mark of the first node whose attribute names one.
func loginMark(nodes *goquery.Selection, attr string) string {
	mark := ""
	nodes.EachWithBreak(func(_ int, node *goquery.Selection) bool {
		value, _ := node.Attr(attr)
		mark = markIn(value)
		return mark == ""
	})
	return mark
}

// markIn returns the first login mark a path or URL carries.
func markIn(value string) string {
	lower := strings.ToLower(value)
	for _, mark := range loginMarks {
		if strings.Contains(lower, mark) {
			return mark
		}
	}
	return ""
}

// origin is the scheme and host of a URL, without its path.
func origin(u *url.URL) *url.URL {
	return &url.URL{Scheme: u.Scheme, Host: u.Host}
}

// confluenceTitle prefers the page heading over the <title>, which carries the
// space and the site name too.
func confluenceTitle(root finder) string {
	if title := text(root, "#title-text", "h1"); title != "" {
		return title
	}
	return pageTitle(root)
}

// pathSegments splits a URL path into its non-empty parts.
func pathSegments(path string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// isDigits reports whether a string is a non-empty run of ASCII digits.
func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// confluenceSpace is the space part of a content response.
type confluenceSpace struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// confluencePage is the REST v1 content subset this provider reads.
type confluencePage struct {
	ID      string          `json:"id"`
	Title   string          `json:"title"`
	Space   confluenceSpace `json:"space"`
	Version struct {
		Number int `json:"number"`
	} `json:"version"`
	History struct {
		LastUpdated struct {
			By struct {
				DisplayName string `json:"displayName"`
			} `json:"by"`
			When string `json:"when"`
		} `json:"lastUpdated"`
	} `json:"history"`
	Body struct {
		View struct {
			Value string `json:"value"`
		} `json:"view"`
	} `json:"body"`
}

// confluenceDocument maps the payload onto the document: title, author, space
// name and the body, plus identity kept out of the output.
func confluenceDocument(p confluencePage, base *url.URL) (content.Document, error) {
	markdown, err := confluenceMarkdown(p.Body.View.Value, base)
	if err != nil {
		return content.Document{}, err
	}
	return content.Document{
		Title:        strings.TrimSpace(p.Title),
		Byline:       strings.TrimSpace(p.History.LastUpdated.By.DisplayName),
		SiteName:     strings.TrimSpace(p.Space.Name),
		Markdown:     markdown,
		Provider:     "confluence",
		Meta:         confluenceMeta(p),
		SourceMarkup: []byte(p.Body.View.Value),
	}, nil
}

// confluenceMeta keeps page identity and freshness for internal use; the output
// envelope never serializes it.
func confluenceMeta(p confluencePage) map[string]string {
	meta := map[string]string{
		"page_id":   p.ID,
		"space_key": p.Space.Key,
		"updated":   p.History.LastUpdated.When,
	}
	if p.Version.Number > 0 {
		meta["version"] = strconv.Itoa(p.Version.Number)
	}
	for key, value := range meta {
		if strings.TrimSpace(value) == "" {
			delete(meta, key)
		}
	}
	return meta
}
