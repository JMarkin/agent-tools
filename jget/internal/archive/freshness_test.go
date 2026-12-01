package archive

import (
	"strings"
	"testing"
	"time"
)

// version builds a stored version with the given metadata.
func version(meta Meta) *Version {
	return &Version{Name: "v1", Meta: meta}
}

// metaAt builds metadata fetched at a fixed instant.
func metaAt(at time.Time, cacheControl string) Meta {
	return Meta{
		FetchedAt:   at,
		ValidatedAt: at,
		Credentials: "anon",
		Freshness:   Freshness{CacheControl: cacheControl},
		QualityRank: 2,
	}
}

func TestEvaluateAbsentEntry(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	if got := Evaluate(nil, Policy{Now: now}); got != FullRequest {
		t.Fatalf("action = %q, want full request", got)
	}
	if got := Evaluate(nil, Policy{Now: now, Offline: true}); got != OfflineMiss {
		t.Fatalf("offline action = %q, want a miss", got)
	}
}

func TestEvaluateFreshEntry(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		meta    Meta
		offline bool
		refresh bool
		want    Action
	}{
		{"max-age wins", metaAt(now.Add(-time.Minute), "public, max-age=300"), false, false, ServeFresh},
		{"max-age expired", metaAt(now.Add(-time.Hour), "max-age=60"), false, false, FullRequest},
		{"no cache headers", metaAt(now.Add(-time.Minute), ""), false, false, FullRequest},
		{"refresh forces revalidation", metaAt(now.Add(-time.Minute), "max-age=300"), false, true, FullRequest},
		{"offline hit", metaAt(now.Add(-time.Minute), "max-age=300"), true, false, ServeFresh},
		{"offline stale", metaAt(now.Add(-time.Hour), "max-age=60"), true, false, OfflineStale},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Evaluate(version(tc.meta), Policy{Now: now, Offline: tc.offline, Refresh: tc.refresh}); got != tc.want {
				t.Fatalf("action = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEvaluateValidators(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	stale := metaAt(now.Add(-time.Hour), "max-age=60")
	stale.Validators = Validators{ETag: `"abc"`}
	if got := Evaluate(version(stale), Policy{Now: now}); got != Revalidate {
		t.Fatalf("action = %q, want revalidate", got)
	}
	stale.Validators = Validators{}
	if got := Evaluate(version(stale), Policy{Now: now}); got != FullRequest {
		t.Fatalf("action = %q, want a full request", got)
	}
}

func TestEvaluateNoStoreAndPrivate(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	fresh := metaAt(now.Add(-time.Minute), "max-age=300")

	noStore := fresh
	noStore.Freshness.NoStore = true
	if got := Evaluate(version(noStore), Policy{Now: now}); got != NoStoreFetch {
		t.Fatalf("no-store action = %q", got)
	}

	private := fresh
	private.Freshness.Private = true
	offline := Policy{Now: now, Offline: true}
	if got := Evaluate(version(private), Policy{Now: now, CredFP: "other"}); got != FullRequest {
		t.Fatalf("private action for another credential = %q", got)
	}
	if got := Evaluate(version(private), Policy{Now: now, CredFP: "anon"}); got != ServeFresh {
		t.Fatalf("private action for the same credential = %q", got)
	}
	// Nothing is servable for this caller, so widening --max-stale helps nobody.
	offline.CredFP = "other"
	if got := Evaluate(version(noStore), offline); got != OfflineMiss {
		t.Fatalf("offline no-store action = %q", got)
	}
	if got := Evaluate(version(private), offline); got != OfflineMiss {
		t.Fatalf("offline private action for another credential = %q", got)
	}
}

func TestEvaluateClockSkew(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	future := metaAt(now.Add(time.Hour), "max-age=86400")
	if got := Evaluate(version(future), Policy{Now: now}); got != FullRequest {
		t.Fatalf("a version from the future was served as fresh: %q", got)
	}
	// --max-stale measures age, so a future-dated version never earns the stale refusal.
	if got := Evaluate(version(future), Policy{Now: now, Offline: true}); got != OfflineMiss {
		t.Fatalf("a future-dated version was refused as stale: %q", got)
	}
}

func TestEvaluateMaxStaleWindow(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	stale := metaAt(now.Add(-time.Hour), "max-age=0, private, must-revalidate")

	if got := Evaluate(version(stale), Policy{Now: now, MaxStale: 2 * time.Hour}); got != ServeStale {
		t.Fatalf("window ignored: %q", got)
	}
	if got := Evaluate(version(stale), Policy{Now: now, MaxStale: 30 * time.Minute}); got != FullRequest {
		t.Fatalf("window larger than the age served: %q", got)
	}
	if got := Evaluate(version(stale), Policy{Now: now}); got != FullRequest {
		t.Fatalf("no window changed the default: %q", got)
	}
	if got := Evaluate(version(stale), Policy{Now: now, MaxStale: 2 * time.Hour, Refresh: true}); got != FullRequest {
		t.Fatalf("refresh lost against the window: %q", got)
	}
	if got := Evaluate(version(stale), Policy{Now: now, MaxStale: 2 * time.Hour, Offline: true}); got != ServeStale {
		t.Fatalf("offline miss inside the window: %q", got)
	}
}

func TestMaxStaleWindowHonorsOverrides(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	window := Policy{Now: now, MaxStale: 2 * time.Hour}

	noStore := metaAt(now.Add(-time.Hour), "max-age=0")
	noStore.Freshness.NoStore = true
	if got := Evaluate(version(noStore), window); got != NoStoreFetch {
		t.Fatalf("a no-store entry was served inside the window: %q", got)
	}

	private := metaAt(now.Add(-time.Hour), "max-age=0")
	private.Freshness.Private = true
	other := window
	other.CredFP = "other"
	if got := Evaluate(version(private), other); got != FullRequest {
		t.Fatalf("another identity was served inside the window: %q", got)
	}
	if got := Evaluate(version(private), window); got != ServeStale {
		t.Fatalf("the owner was refused inside the window: %q", got)
	}
}

func TestMaxStaleWindowUsesValidationTime(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	m := metaAt(now.Add(-24*time.Hour), "max-age=0")
	m.ValidatedAt = now.Add(-time.Minute)
	if got := Evaluate(version(m), Policy{Now: now, MaxStale: time.Hour}); got != ServeStale {
		t.Fatalf("validated_at ignored by the window: %q", got)
	}
	never := m
	never.ValidatedAt = time.Time{}
	if got := Evaluate(version(never), Policy{Now: now, MaxStale: time.Hour}); got != FullRequest {
		t.Fatalf("fetched_at ignored by the window: %q", got)
	}
}

func TestMaxStaleWindowRejectsFutureEntries(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	future := metaAt(now.Add(time.Hour), "max-age=0")
	if got := Evaluate(version(future), Policy{Now: now, MaxStale: 2 * time.Hour}); got != FullRequest {
		t.Fatalf("a version from the future satisfied the window: %q", got)
	}
}

func TestExpiresHeader(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	expires := now.Add(time.Hour)
	m := metaAt(now.Add(-time.Minute), "")
	m.Freshness.Expires = &expires
	if got := Evaluate(version(m), Policy{Now: now}); got != ServeFresh {
		t.Fatalf("Expires not honored: %q", got)
	}
	m.Freshness.Expires = &now
	if got := Evaluate(version(m), Policy{Now: now}); got != FullRequest {
		t.Fatalf("expired version served: %q", got)
	}
}

func TestConditionalHeaders(t *testing.T) {
	t.Parallel()
	m := Meta{Validators: Validators{ETag: `"abc"`, LastModified: "Wed, 12 Nov 2026 10:00:00 GMT"}}
	h := ConditionalHeaders(m)
	if h.Get("If-None-Match") != `"abc"` || h.Get("If-Modified-Since") == "" {
		t.Fatalf("headers = %v", h)
	}
}

func TestQualityRankRule(t *testing.T) {
	t.Parallel()
	browser := version(Meta{QualityRank: Rank("browser")})
	if Supersedes("static", browser) {
		t.Fatal("a static result replaced a browser version")
	}
	if !Supersedes("browser", browser) {
		t.Fatal("an equal-rank result may append")
	}
	if !Supersedes("static", nil) {
		t.Fatal("the first version is always stored")
	}
	ranks := map[string]int{"raw": 1, "static": 2, "embedded": 2, "provider": 3, "browser": 4}
	for mode, want := range ranks {
		if got := Rank(mode); got != want {
			t.Fatalf("Rank(%q) = %d, want %d", mode, got, want)
		}
	}
}

func TestDiff(t *testing.T) {
	t.Parallel()
	if got := Diff("same\n", "same\n"); got != "" {
		t.Fatalf("identical bodies produced a diff: %q", got)
	}
	got := Diff("# Title\nold line\nshared\n", "# Title\nnew line\nshared\n")
	for _, want := range []string{"--- previous", "+++ current", "@@ ", "-old line", "+new line", " shared"} {
		if !strings.Contains(got, want) {
			t.Fatalf("diff misses %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "-shared") || strings.Contains(got, "+shared") {
		t.Fatalf("unchanged line marked as changed:\n%s", got)
	}
}
