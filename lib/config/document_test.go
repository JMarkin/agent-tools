package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// copyDoc snapshots a document through TOML, independent of the code under test.
func copyDoc(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	body, err := toml.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	out := map[string]any{}
	if err := toml.Unmarshal(body, &out); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	return out
}

func TestReadDocument(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		body    string
		missing bool
		want    map[string]any
	}{
		{
			name:    "a missing file is an empty document",
			missing: true,
			want:    map[string]any{},
		},
		{
			name: "an empty file is an empty document",
			body: "",
			want: map[string]any{},
		},
		{
			name: "tables, quoted names and arrays of tables",
			body: "title = \"x\"\nn = 3\n[targets.\"team.prod\"]\ntoken = \"t\"\n" +
				"[[hosts]]\nname = \"a\"\n[[hosts]]\nname = \"b\"\n",
			want: map[string]any{
				"title":   "x",
				"n":       int64(3),
				"targets": map[string]any{"team.prod": map[string]any{"token": "t"}},
				"hosts": []any{
					map[string]any{"name": "a"},
					map[string]any{"name": "b"},
				},
			},
		},
	}
	for _, tc := range cases {
		path := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "-")+".toml")
		if !tc.missing {
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got, err := ReadDocument(path)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: doc = %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

func TestReadDocumentRejectsUnparsable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.toml")
	if err := os.WriteFile(path, []byte("key = [\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	doc, err := ReadDocument(path)
	if err == nil {
		t.Fatal("an unparsable file must be an error")
	}
	if errs.CodeOf(err) != errs.Config {
		t.Errorf("code = %v, want Config", errs.CodeOf(err))
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error must name %s: %v", path, err)
	}
	if doc != nil {
		t.Errorf("doc = %#v, want nil", doc)
	}
}

func TestSetValues(t *testing.T) {
	cases := []struct {
		name  string
		start map[string]any
		set   []string
		want  map[string]any
	}{
		{
			name:  "scalars keep their TOML type",
			start: map[string]any{},
			set:   []string{"port=8080", "ratio=1.5", "on=true", `label="a b"`},
			want: map[string]any{
				"port":  int64(8080),
				"ratio": 1.5,
				"on":    true,
				"label": "a b",
			},
		},
		{
			name:  "a value TOML cannot parse stays a literal string",
			start: map[string]any{},
			set:   []string{"token=s3cr3t", "url=http://example.test/x", "empty="},
			want:  map[string]any{"token": "s3cr3t", "url": "http://example.test/x", "empty": ""},
		},
		{
			name:  "a quoted segment keeps its dot",
			start: map[string]any{"targets": map[string]any{"prod": map[string]any{"token": "old"}}},
			set:   []string{`targets."team.prod".token=new`},
			want: map[string]any{"targets": map[string]any{
				"prod":      map[string]any{"token": "old"},
				"team.prod": map[string]any{"token": "new"},
			}},
		},
		{
			name:  "missing tables are created and unknown keys survive",
			start: map[string]any{"keep": "me", "a": map[string]any{"b": "x"}},
			set:   []string{"a.c.d=1", "top.sub=2"},
			want: map[string]any{
				"keep": "me",
				"a":    map[string]any{"b": "x", "c": map[string]any{"d": int64(1)}},
				"top":  map[string]any{"sub": int64(2)},
			},
		},
		{
			name:  "a repeated assignment keeps the last value",
			start: map[string]any{},
			set:   []string{"a=1", "a=2"},
			want:  map[string]any{"a": int64(2)},
		},
		{
			name: "an array of tables element keeps its siblings",
			start: map[string]any{"hosts": []any{
				map[string]any{"name": "a", "token": "old"},
				map[string]any{"name": "b"},
			}},
			set: []string{"hosts[0].token=new"},
			want: map[string]any{"hosts": []any{
				map[string]any{"name": "a", "token": "new"},
				map[string]any{"name": "b"},
			}},
		},
		{
			name:  "a scalar array element is replaced",
			start: map[string]any{"folders": []any{"inbox", "sent"}},
			set:   []string{"folders[1]=archive"},
			want:  map[string]any{"folders": []any{"inbox", "archive"}},
		},
	}
	for _, tc := range cases {
		if err := SetValues(tc.start, tc.set); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !reflect.DeepEqual(tc.start, tc.want) {
			t.Errorf("%s: doc = %#v, want %#v", tc.name, tc.start, tc.want)
		}
	}
}

func TestSetValuesRefusesBadAssignments(t *testing.T) {
	cases := []struct {
		name  string
		start map[string]any
		set   []string
	}{
		{
			name:  "traversal through a scalar",
			start: map[string]any{"a": "scalar"},
			set:   []string{"a.b=1"},
		},
		{
			name:  "an out-of-range index",
			start: map[string]any{"hosts": []any{map[string]any{}}},
			set:   []string{"hosts[3].token=x"},
		},
		{
			name:  "an index into a table",
			start: map[string]any{"a": map[string]any{}},
			set:   []string{"a[0]=1"},
		},
		{
			name:  "an array is never created implicitly",
			start: map[string]any{},
			set:   []string{"hosts[0].name=a"},
		},
		{
			name:  "an empty key",
			start: map[string]any{},
			set:   []string{"=1"},
		},
		{
			name:  "an assignment without a value",
			start: map[string]any{},
			set:   []string{"key"},
		},
		{
			name:  "an empty segment",
			start: map[string]any{},
			set:   []string{"a..b=1"},
		},
		{
			name:  "a trailing dot",
			start: map[string]any{},
			set:   []string{"a.=1"},
		},
		{
			name:  "an unterminated quote",
			start: map[string]any{},
			set:   []string{`a."b=1`},
		},
		{
			name:  "a negative index",
			start: map[string]any{"f": []any{"x"}},
			set:   []string{"f[-1]=y"},
		},
		{
			name:  "a non-numeric index",
			start: map[string]any{"f": []any{"x"}},
			set:   []string{"f[x]=y"},
		},
		{
			name:  "a batch is refused as a whole",
			start: map[string]any{"a": "scalar"},
			set:   []string{"b=1", "a.c=2"},
		},
	}
	for _, tc := range cases {
		before := copyDoc(t, tc.start)
		err := SetValues(tc.start, tc.set)
		if err == nil {
			t.Fatalf("%s: %q must be refused", tc.name, tc.set)
		}
		if got := errs.CodeOf(err); got != errs.Usage {
			t.Errorf("%s: code = %v, want Usage", tc.name, got)
		}
		if !reflect.DeepEqual(tc.start, before) {
			t.Errorf("%s: refused batch changed the document: %#v", tc.name, tc.start)
		}
	}
}

func TestUnsetValue(t *testing.T) {
	cases := []struct {
		name  string
		start map[string]any
		key   string
		want  map[string]any
		found bool
	}{
		{
			name:  "a nested key keeps its siblings",
			start: map[string]any{"targets": map[string]any{"prod": map[string]any{"token": "t", "url": "u"}}},
			key:   "targets.prod.token",
			want:  map[string]any{"targets": map[string]any{"prod": map[string]any{"url": "u"}}},
			found: true,
		},
		{
			name:  "an absent key reports false",
			start: map[string]any{"targets": map[string]any{}},
			key:   "targets.dev.token",
			want:  map[string]any{"targets": map[string]any{}},
		},
		{
			name:  "an emptied parent table survives",
			start: map[string]any{"a": map[string]any{"b": int64(1)}},
			key:   "a.b",
			want:  map[string]any{"a": map[string]any{}},
			found: true,
		},
		{
			name:  "a whole table can go",
			start: map[string]any{"a": map[string]any{"b": int64(1)}, "keep": true},
			key:   "a",
			want:  map[string]any{"keep": true},
			found: true,
		},
		{
			name: "an array of tables element keeps its siblings",
			start: map[string]any{"hosts": []any{
				map[string]any{"name": "a", "token": "t"},
			}},
			key:   "hosts[0].token",
			want:  map[string]any{"hosts": []any{map[string]any{"name": "a"}}},
			found: true,
		},
		{
			name:  "an array element is dropped, not blanked",
			start: map[string]any{"folders": []any{"inbox", "sent", "drafts"}},
			key:   "folders[1]",
			want:  map[string]any{"folders": []any{"inbox", "drafts"}},
			found: true,
		},
	}
	for _, tc := range cases {
		found, err := UnsetValue(tc.start, tc.key)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if found != tc.found {
			t.Errorf("%s: found = %v, want %v", tc.name, found, tc.found)
		}
		if !reflect.DeepEqual(tc.start, tc.want) {
			t.Errorf("%s: doc = %#v, want %#v", tc.name, tc.start, tc.want)
		}
	}
}

func TestUnsetValueRefusesBadKeys(t *testing.T) {
	cases := []struct {
		name  string
		start map[string]any
		key   string
	}{
		{
			name:  "traversal through a scalar",
			start: map[string]any{"a": "scalar"},
			key:   "a.b",
		},
		{
			name:  "an out-of-range index",
			start: map[string]any{"hosts": []any{map[string]any{}}},
			key:   "hosts[2].token",
		},
		{
			name:  "an index into a table",
			start: map[string]any{"a": map[string]any{}},
			key:   "a[0]",
		},
		{
			name:  "a malformed key",
			start: map[string]any{},
			key:   "a..b",
		},
	}
	for _, tc := range cases {
		before := copyDoc(t, tc.start)
		if _, err := UnsetValue(tc.start, tc.key); err == nil {
			t.Fatalf("%s: %q must be refused", tc.name, tc.key)
		} else if got := errs.CodeOf(err); got != errs.Usage {
			t.Errorf("%s: code = %v, want Usage", tc.name, got)
		}
		if !reflect.DeepEqual(tc.start, before) {
			t.Errorf("%s: refused unset changed the document: %#v", tc.name, tc.start)
		}
	}
}
