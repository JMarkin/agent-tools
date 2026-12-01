package fingerprint

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// TTL is how long a generated profile stays pinned on this machine.
const TTL = 14 * 24 * time.Hour

// Header is one ordered request header.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Profile is one consistent browser identity: user agent, client hints and the
// header order that browser sends.
type Profile struct {
	Browser        string    `json:"browser"`
	Version        int       `json:"version"`
	Platform       string    `json:"platform"`
	UserAgent      string    `json:"user_agent"`
	SecCHUA        string    `json:"sec_ch_ua"`
	AcceptLanguage string    `json:"accept_language"`
	Headers        []Header  `json:"headers"`
	Order          []string  `json:"order"`
	GeneratedAt    time.Time `json:"generated_at"`
}

// table lists the versions this build knows about, newest first. The newest entry is
// checked against nixpkgs (chromium/firefox/microsoft-edge) and the installed Safari; a
// bump invalidates the pinned profile (see Cache.Profile). azuretls presets the TLS
// fingerprint by browser family, not by version, so a UA-only bump keeps the pair
// consistent.
var table = map[string][]int{
	BrowserChrome:  {157, 156, 155},
	BrowserFirefox: {160, 159, 158},
	BrowserSafari:  {27, 26},
	BrowserEdge:    {157, 156, 155},
}

// Supported browsers.
const (
	BrowserChrome  = "chrome"
	BrowserFirefox = "firefox"
	BrowserSafari  = "safari"
	BrowserEdge    = "edge"
)

// languages rotates Accept-Language for callers that ask for several profiles.
var languages = []string{
	"en-US,en;q=0.9",
	"en-GB,en;q=0.9",
	"de-DE,de;q=0.9,en;q=0.8",
	"fr-FR,fr;q=0.9,en;q=0.8",
}

// Generate returns n profiles of one browser. Version and language vary; the
// header order stays that browser's own.
func Generate(browser string, n int) ([]Profile, error) {
	versions, ok := table[browser]
	if !ok {
		return nil, fmt.Errorf("unknown browser %q, want chrome, firefox, safari or edge", browser)
	}
	if n < 1 {
		return nil, fmt.Errorf("count must be at least 1, got %d", n)
	}
	out := make([]Profile, n)
	for i := range out {
		out[i] = build(browser, versions[i%len(versions)], languages[i%len(languages)])
	}
	return out, nil
}

// build assembles one profile.
func build(browser string, version int, language string) Profile {
	p := Profile{
		Browser:        browser,
		Version:        version,
		Platform:       "macOS",
		UserAgent:      userAgent(browser, version),
		AcceptLanguage: language,
	}
	if browser == BrowserChrome || browser == BrowserEdge {
		p.SecCHUA = clientHints(browser, version)
	}
	p.Headers = headers(p)
	p.Order = make([]string, len(p.Headers))
	for i, h := range p.Headers {
		p.Order[i] = h.Name
	}
	return p
}

// userAgent renders the user agent string of a browser version.
func userAgent(browser string, version int) string {
	const mac = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)"
	switch browser {
	case BrowserFirefox:
		return fmt.Sprintf("Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:%d.0) Gecko/20100101 Firefox/%d.0", version, version)
	case BrowserSafari:
		return mac + " AppleWebKit/605.1.15 (KHTML, like Gecko) Version/" + fmt.Sprint(version) + ".0 Safari/605.1.15"
	case BrowserEdge:
		return mac + " AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + fmt.Sprint(version) + ".0.0.0 Safari/537.36 Edg/" + fmt.Sprint(version) + ".0.0.0"
	default:
		return mac + " AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + fmt.Sprint(version) + ".0.0.0 Safari/537.36"
	}
}

// clientHints renders Sec-CH-UA for the browsers that send it.
func clientHints(browser string, version int) string {
	v := fmt.Sprint(version)
	brand := "Google Chrome"
	if browser == BrowserEdge {
		brand = "Microsoft Edge"
	}
	return fmt.Sprintf(`"Chromium";v=%q, %q;v=%q, "Not-A.Brand";v="99"`, v, brand, v)
}

// headers renders the ordered header set of a profile.
func headers(p Profile) []Header {
	accept := "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8"
	if p.Browser == BrowserFirefox {
		accept = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	}
	h := []Header{
		{"accept", accept},
		{"accept-language", p.AcceptLanguage},
	}
	if p.SecCHUA != "" {
		h = append(h,
			Header{"sec-ch-ua", p.SecCHUA},
			Header{"sec-ch-ua-mobile", "?0"},
			Header{"sec-ch-ua-platform", `"macOS"`},
		)
	}
	h = append(h,
		Header{"user-agent", p.UserAgent},
		Header{"sec-fetch-dest", "document"},
		Header{"sec-fetch-mode", "navigate"},
		Header{"sec-fetch-site", "none"},
		Header{"accept-encoding", "gzip, deflate, br, zstd"},
		Header{"priority", "u=0, i"},
	)
	return h
}

// Cache pins one profile per browser on disk for TTL.
type Cache struct {
	Path string
	Now  func() time.Time
}

// NewCache returns a cache rooted in the state directory.
func NewCache(stateDir string) *Cache {
	return &Cache{Path: filepath.Join(stateDir, "fingerprint.json"), Now: time.Now}
}

// Profile returns the pinned profile for a browser, generating one when the
// cache is missing, stale or for another browser.
func (c *Cache) Profile(browser string) (Profile, error) {
	if _, ok := table[browser]; !ok {
		return Profile{}, fmt.Errorf("unknown browser %q", browser)
	}
	now := c.now()
	if p, ok := c.read(); ok && p.Browser == browser && now.Sub(p.GeneratedAt) < TTL && slices.Contains(table[browser], p.Version) {
		return p, nil
	}
	profiles, err := Generate(browser, 1)
	if err != nil {
		return Profile{}, err
	}
	p := profiles[0]
	p.GeneratedAt = now
	if err := c.write(p); err != nil {
		return p, nil // an unwritable state dir only costs profile stability
	}
	return p, nil
}

// now reports the current time through the injected clock.
func (c *Cache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// read loads the cached profile, if any.
func (c *Cache) read() (Profile, bool) {
	b, err := os.ReadFile(c.Path)
	if err != nil {
		return Profile{}, false
	}
	var p Profile
	if err := json.Unmarshal(b, &p); err != nil {
		return Profile{}, false
	}
	if p.UserAgent == "" || len(p.Order) == 0 {
		return Profile{}, false
	}
	return p, true
}

// write stores the profile, creating the state directory when needed.
func (c *Cache) write(p Profile) error {
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return os.WriteFile(c.Path, b, 0o600)
}
