package fetch

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestHostFor covers the registry: only a kind this build implements is a
// repository host, and Parse claims a link only for a declared entry.
func TestHostFor(t *testing.T) {
	t.Parallel()

	f := &Fetcher{}
	for _, kind := range Kinds {
		if _, ok := f.HostFor(kind); !ok {
			t.Fatalf("%s kind is not registered", kind)
		}
	}

	h, _ := f.HostFor(KindGitHub)
	if got := h.Kind(); got != KindGitHub {
		t.Fatalf("kind = %q, want github", got)
	}
	if header, value := h.Scheme(""); header != "" || value != "" {
		t.Fatalf("anonymous scheme = %q %q, want both empty", header, value)
	}
	if header, value := h.Scheme("t0ken"); header != "Authorization" || value != "Bearer t0ken" {
		t.Fatalf("scheme = %q %q, want Authorization Bearer", header, value)
	}
}

// TestResetTimeQuotaHeaders covers the reset moment of a spent quota, which every
// kind spells with its own header, and the order the read prefers them in.
func TestResetTimeQuotaHeaders(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		header map[string]string
		want   time.Time
	}{
		{
			name:   "the gitlab rate limit reset carries unix seconds",
			header: map[string]string{"RateLimit-Reset": "1700000000"},
			want:   time.Unix(1700000000, 0).UTC(),
		},
		{
			name:   "the gitlab header wins over the github one",
			header: map[string]string{"RateLimit-Reset": "1700000000", "X-RateLimit-Reset": "1700000001"},
			want:   time.Unix(1700000000, 0).UTC(),
		},
		{
			name: "retry-after wins over both epoch headers",
			header: map[string]string{
				"Retry-After": "Tue, 14 Nov 2023 22:13:30 GMT", "RateLimit-Reset": "1700000000",
				"X-RateLimit-Reset": "1700000001",
			},
			want: time.Date(2023, 11, 14, 22, 13, 30, 0, time.UTC),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{}
			for name, value := range tc.header {
				header.Set(name, value)
			}
			if got := resetTime(header); !got.Equal(tc.want) {
				t.Fatalf("reset = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRefusalCredentialWording covers the contract's words: a host that demanded
// a credential says required, one that turned a credential down says rejected.
func TestRefusalCredentialWording(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		kind   Kind
		source string
		want   string
	}{
		{name: "anonymous 401 is a requirement", kind: KindGitLab, source: anonymousSource, want: "gitlab credential required by"},
		{name: "token 401 is a rejection", kind: KindForgejo, source: "env:JGET_FORGEJO_TOKEN", want: "forgejo credential rejected by"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			refusal := &Refusal{
				Class: RefusalCredential, Status: http.StatusUnauthorized,
				Kind: tc.kind, Endpoint: "git.example.com/api/...", Source: tc.source,
			}
			message := refusal.Error()
			if !strings.Contains(message, tc.want) {
				t.Fatalf("message = %q, want %q", message, tc.want)
			}
			if !strings.Contains(message, "(source: "+tc.source+")") {
				t.Fatalf("message = %q, want the source label", message)
			}
			other := "rejected"
			if tc.source != anonymousSource {
				other = "required"
			}
			if strings.Contains(message, other) {
				t.Fatalf("message = %q, want no %q", message, other)
			}
		})
	}
}

// TestParse covers dispatch: the entry that claims the URL comes back with it,
// and an undeclared host is not a link.
func TestParse(t *testing.T) {
	t.Parallel()

	entry := Entry{Kind: KindGitHub, Base: "https://github.com"}
	link, _ := url.Parse("https://github.com/jmarkin/agent-tools/blob/main/jget/go.mod")

	got, l, ok := Parse(link, []Entry{entry})
	if !ok {
		t.Fatal("github link not recognized")
	}
	if got.Kind != KindGitHub || l.Project != "jmarkin/agent-tools" || l.Shape != ShapeFile {
		t.Fatalf("entry %v link %v, want the github file link", got, l)
	}
	if string(l.Shape) != "file" {
		t.Fatalf("shape = %q, want the file shape spelled file", l.Shape)
	}
	if _, _, ok := Parse(link, []Entry{{Kind: KindGitLab, Base: "https://gitlab.example.com"}}); ok {
		t.Fatal("gitlab entry claimed a github link")
	}
	if _, _, ok := Parse(link, nil); ok {
		t.Fatal("no entry claimed anything, so the link is not repository content")
	}
	if !Applies(link, entry) {
		t.Fatal("github entry does not apply to its own link")
	}
	if Applies(link, Entry{Kind: KindGitHub, Base: "https://ghe.example.com"}) {
		t.Fatal("a second github deployment applied to github.com")
	}
}
