package pageref

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// tinyToken encodes an id the way Confluence does, so tests never hard-code an opaque token.
func tinyToken(t *testing.T, id uint64) string {
	t.Helper()
	var raw [8]byte
	binary.LittleEndian.PutUint64(raw[:], id)
	token := base64.StdEncoding.EncodeToString(raw[:])
	return strings.NewReplacer("+", "-", "/", "_").Replace(strings.TrimRight(token, "="))
}

func TestParseAccepts(t *testing.T) {
	tiny := tinyToken(t, 123456789)
	cases := []struct {
		name string
		arg  string
		want string
	}{
		{name: "numeric id", arg: "123456789", want: "123456789"},
		{
			name: "page url",
			arg:  "https://confluence.internal/wiki/spaces/DEV/pages/123456789/Runbook",
			want: "123456789",
		},
		{
			name: "page url without /wiki",
			arg:  "https://confluence.internal/spaces/DEV/pages/123456789/Runbook",
			want: "123456789",
		},
		{
			name: "page url with a context path",
			arg:  "https://confluence.internal/confluence/wiki/spaces/DEV/pages/123456789/Runbook",
			want: "123456789",
		},
		{
			name: "page url with a trailing slash",
			arg:  "https://confluence.internal/wiki/spaces/DEV/pages/123456789/Runbook/",
			want: "123456789",
		},
		{
			name: "page url without a title",
			arg:  "https://confluence.internal/wiki/spaces/DEV/pages/123456789",
			want: "123456789",
		},
		{
			name: "page url with a query string",
			arg:  "https://confluence.internal/wiki/spaces/DEV/pages/123456789/Runbook?src=email",
			want: "123456789",
		},
		{name: "bare path", arg: "/wiki/spaces/DEV/pages/123456789/Runbook", want: "123456789"},
		{
			name: "viewpage url",
			arg:  "https://confluence.internal/pages/viewpage.action?pageId=123456789",
			want: "123456789",
		},
		{
			name: "viewpage url under /wiki",
			arg:  "https://confluence.internal/wiki/pages/viewpage.action?pageId=123456789",
			want: "123456789",
		},
		{name: "tiny link", arg: "https://confluence.internal/wiki/x/" + tiny, want: "123456789"},
		{name: "bare tiny link", arg: "/x/" + tinyToken(t, 987654321), want: "987654321"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref, err := Parse(tc.arg)
			if err != nil {
				t.Fatalf("Parse(%q) = %v, want nil", tc.arg, err)
			}
			if ref.PageID != tc.want {
				t.Fatalf("PageID = %q, want %q", ref.PageID, tc.want)
			}
			if ref.SpaceKey != "" || ref.Title != "" {
				t.Fatalf("url forms carry no title pair: %+v", ref)
			}
		})
	}
}

func TestParseRejects(t *testing.T) {
	cases := []struct {
		name string
		arg  string
	}{
		{name: "jira key", arg: "DEV-123"},
		{name: "jira url", arg: "https://jira.internal/browse/DEV-123"},
		{name: "wiki alone", arg: "https://confluence.internal/wiki"},
		{name: "other host", arg: "https://github.com/org/repo/pull/1"},
		{name: "garbage", arg: "bad-ref"},
		{name: "unparseable url", arg: "https://confluence.internal/%zz/pages/1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref, err := Parse(tc.arg)
			if code := errs.CodeOf(err); code != errs.Usage {
				t.Fatalf("code = %d, want %d (%v)", code, errs.Usage, err)
			}
			if !ref.Empty() {
				t.Fatalf("rejected arg returned %+v, want a zero Ref", ref)
			}
		})
	}
}

func TestParseRejectsForgedTinyLink(t *testing.T) {
	token := tinyToken(t, 123456789)
	if len(token) != 11 {
		t.Fatalf("token = %q, want 11 chars", token)
	}
	// "B" has its low two bits set, so it cannot be the canonical last char.
	forged := token[:10] + "B"
	if _, err := Parse("/wiki/x/" + forged); errs.CodeOf(err) != errs.Usage {
		t.Fatalf("forged token accepted: %v", err)
	}
	if _, err := Parse("/wiki/x/" + token); errs.CodeOf(err) != errs.OK {
		t.Fatalf("canonical token rejected: %v", err)
	}
}

func TestParseRejectsOverlongTinyLink(t *testing.T) {
	if _, err := Parse("/wiki/x/" + tinyToken(t, 1) + "AAAA"); errs.CodeOf(err) != errs.Usage {
		t.Fatalf("overlong token accepted: %v", err)
	}
}

func TestParseEmptyArgLeavesTheTitleFormToTheCaller(t *testing.T) {
	ref, err := Parse("")
	if err != nil {
		t.Fatalf("Parse(\"\") = %v, want nil so --space/--title can supply the pair", err)
	}
	if !ref.Empty() {
		t.Fatalf("ref = %+v, want empty", ref)
	}
}

func TestRefEmpty(t *testing.T) {
	cases := []struct {
		ref  Ref
		want bool
	}{
		{Ref{}, true},
		{Ref{PageID: "1"}, false},
		{Ref{SpaceKey: "DEV", Title: "Runbook"}, false},
		{Ref{Title: "Runbook"}, false},
	}
	for _, tc := range cases {
		if got := tc.ref.Empty(); got != tc.want {
			t.Fatalf("%+v.Empty() = %v, want %v", tc.ref, got, tc.want)
		}
	}
}
