// Package output renders the envelope, the token estimate and diagnostics.
package output

import "time"

// Schema is bumped whenever an envelope field changes name or meaning.
const Schema = 1

// Resolved modes reported in the envelope.
const (
	ModeMarkdown = "markdown"
	ModeStatic   = "static"
	ModeEmbedded = "embedded"
	ModeProvider = "provider"
	ModeBrowser  = "browser"
	ModeRaw      = "raw"
)

// Cache states reported in the envelope.
const (
	CacheMiss        = "miss"
	CacheFresh       = "fresh"
	CacheStale       = "stale"
	CacheRevalidated = "revalidated"
	CacheBypass      = "bypass"
	CacheOffline     = "offline"
)

// Finding is one guard hit.
type Finding struct {
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	Excerpt  string `json:"excerpt"`
	Offset   int    `json:"offset"`
}

// GuardReport lists what the two guards found in one body.
type GuardReport struct {
	Ingest []Finding `json:"ingest"`
	Yara   []Finding `json:"yara"`
}

// Empty reports whether both guards found nothing.
func (g GuardReport) Empty() bool { return len(g.Ingest) == 0 && len(g.Yara) == 0 }

// Envelope is the machine-readable result of one fetch.
type Envelope struct {
	Git              map[string]string `json:"git,omitempty"`
	Schema           int               `json:"schema"`
	URL              string            `json:"url"`
	FinalURL         string            `json:"final_url,omitempty"`
	Status           int               `json:"status,omitempty"`
	ContentType      string            `json:"content_type,omitempty"`
	ResolvedMode     string            `json:"resolved_mode,omitempty"`
	Provider         string            `json:"provider,omitempty"`
	Classification   string            `json:"classification,omitempty"`
	Title            string            `json:"title,omitempty"`
	Byline           *string           `json:"byline"`
	Markdown         string            `json:"markdown,omitempty"`
	Tokens           int               `json:"tokens"`
	Truncated        bool              `json:"truncated"`
	Cache            string            `json:"cache,omitempty"`
	CredentialSource string            `json:"credential_source,omitempty"`
	Warnings         []string          `json:"warnings,omitempty"`
	Guard            *GuardReport      `json:"guard,omitempty"`
	FetchedAt        time.Time         `json:"fetched_at,omitzero"`
	ElapsedMS        int64             `json:"elapsed_ms,omitempty"`
}

// ErrorEnvelope is what a failing task emits in a batch.
type ErrorEnvelope struct {
	Schema int    `json:"schema"`
	URL    string `json:"url"`
	Error  string `json:"error"`
	Code   int    `json:"code"`
}
