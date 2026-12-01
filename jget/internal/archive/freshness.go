package archive

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// Action is what a fetch must do with the network for one entry.
type Action string

// The actions the state machine produces.
const (
	ServeFresh   Action = "fresh"
	ServeStale   Action = "stale"
	Revalidate   Action = "revalidate"
	FullRequest  Action = "full"
	NoStoreFetch Action = "no_store"
	OfflineMiss  Action = "offline_miss"
	// OfflineStale marks an existing entry refused only because it is too old.
	OfflineStale Action = "offline_stale"
)

// Policy is the caller's stance on the cache for one fetch.
type Policy struct {
	CredFP   string
	Now      time.Time
	MaxStale time.Duration
	Offline  bool
	Refresh  bool
}

// Evaluate applies the freshness state machine from data-model.md.
func Evaluate(newest *Version, p Policy) Action {
	if newest == nil {
		return networkOrMiss(p.Offline, false, FullRequest)
	}
	if action, decided := specialCase(newest, p); decided {
		return action
	}
	if at, ok := expiresAt(newest.Meta); ok && !newest.Meta.FetchedAt.After(p.Now) && p.Now.Before(at) {
		return ServeFresh
	}
	if withinMaxStale(newest, p) {
		return ServeStale
	}
	return networkOrMiss(p.Offline, genuinelyOlder(newest, p.Now), revalidating(newest))
}

// genuinelyOlder reports whether a version is dated at or before the clock, so
// widening --max-stale could still serve it.
func genuinelyOlder(v *Version, now time.Time) bool {
	return !v.Meta.FetchedAt.After(now) && !v.Meta.ValidatedAt.After(now)
}

// withinMaxStale reports whether the entry is younger than the opt-in window.
// A version from the future never qualifies, so clock skew stays stale.
func withinMaxStale(v *Version, p Policy) bool {
	if p.MaxStale <= 0 {
		return false
	}
	at := v.Meta.ValidatedAt
	if at.IsZero() {
		at = v.Meta.FetchedAt
	}
	if at.After(p.Now) || v.Meta.FetchedAt.After(p.Now) {
		return false
	}
	return p.Now.Sub(at) <= p.MaxStale
}

// specialCase handles the directives that override freshness altogether: a
// refresh, no-store, and a private entry read by another identity.
func specialCase(v *Version, p Policy) (Action, bool) {
	switch {
	case p.Refresh && !p.Offline:
		return revalidating(v), true
	case v.Meta.Freshness.NoStore:
		return networkOrMiss(p.Offline, false, NoStoreFetch), true
	case v.Meta.Freshness.Private && v.Meta.Credentials != credOrDefault(p.CredFP):
		return networkOrMiss(p.Offline, false, FullRequest), true
	default:
		return "", false
	}
}

// revalidating picks a conditional request when validators exist.
func revalidating(v *Version) Action {
	if v.Meta.Validators.ETag != "" || v.Meta.Validators.LastModified != "" {
		return Revalidate
	}
	return FullRequest
}

// networkOrMiss turns a network action into an offline refusal, naming the
// cause only when the entry exists and age is what blocked it.
func networkOrMiss(offline, stale bool, action Action) Action {
	if !offline {
		return action
	}
	if stale {
		return OfflineStale
	}
	return OfflineMiss
}

// credOrDefault normalises an empty credential fingerprint.
func credOrDefault(credFP string) string {
	if credFP == "" {
		return anonCreds
	}
	return credFP
}

// expiresAt reports when a stored version stops being fresh. Cache-Control
// wins over Expires.
func expiresAt(m Meta) (time.Time, bool) {
	if maxAge, ok := maxAge(m.Freshness.CacheControl); ok {
		return m.FetchedAt.Add(maxAge), true
	}
	if m.Freshness.Expires != nil {
		return *m.Freshness.Expires, true
	}
	return time.Time{}, false
}

// maxAge parses the max-age directive of a Cache-Control header.
func maxAge(cacheControl string) (time.Duration, bool) {
	for _, directive := range strings.Split(cacheControl, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(directive), "=")
		if !ok || !strings.EqualFold(name, "max-age") {
			continue
		}
		seconds, err := strconv.Atoi(strings.Trim(value, `"`))
		if err != nil || seconds < 0 {
			return 0, false
		}
		return time.Duration(seconds) * time.Second, true
	}
	return 0, false
}

// ConditionalHeaders renders the validators of a stored version.
func ConditionalHeaders(m Meta) http.Header {
	h := make(http.Header, 2)
	if m.Validators.ETag != "" {
		h.Set("If-None-Match", m.Validators.ETag)
	}
	if m.Validators.LastModified != "" {
		h.Set("If-Modified-Since", m.Validators.LastModified)
	}
	return h
}

// Rank maps a resolved mode to its quality rank.
func Rank(mode string) int {
	switch mode {
	case output.ModeRaw:
		return 1
	case output.ModeStatic, output.ModeEmbedded, output.ModeMarkdown:
		return 2
	case output.ModeProvider:
		return 3
	case output.ModeBrowser:
		return 4
	default:
		return 1
	}
}

// Supersedes reports whether a fetch of newMode may be stored over a stored
// version. An equal or weaker result never replaces a stronger one.
func Supersedes(newMode string, stored *Version) bool {
	if stored == nil {
		return true
	}
	return Rank(newMode) >= stored.Meta.QualityRank
}
