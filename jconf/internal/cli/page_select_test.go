package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPageSelection(t *testing.T) {
	body := "<h1>Deploy</h1><p>start</p><h2>Next</h2><p>世界</p><h1>Other</h1>"
	c := newCanned(t, fixture(map[string]string{"/content/1": pageFixture("1", "Runbook", body)}))
	out := getPage(t, "1", "--toc")
	wantContains(t, "outline", out, "tags=:miss :partial", "1:8 # Deploy", "5:8 ## Next", "9:9 # Other", "total_lines=9")
	var got struct {
		Body  string
		First int `json:"line_start"`
		Last  int `json:"line_end"`
		Total int `json:"total_lines"`
	}
	out = getPage(t, "1", "--section", "Deploy", "--offline", "--format", "json")
	if json.Unmarshal([]byte(out), &got) != nil || got.First != 1 || got.Last != 8 || got.Total != 9 || !strings.Contains(got.Body, "世界") || strings.Contains(got.Body, "Other") {
		t.Fatal(out)
	}
	file := filepath.Join(t.TempDir(), "out")
	out = getPage(t, "1", "--lines", "5:8", "--offline", "-o", file, "--max-bytes", "100")
	wantContains(t, "selection", out, ":offline :partial :truncated")
	saved, err := os.ReadFile(file)
	if err != nil || string(saved) != "## Next\n\n世界\n\n" {
		t.Fatalf("saved %q: %v", saved, err)
	}
	if len(c.requests()) != 1 {
		t.Fatal("offline selector made a request")
	}
}

func TestPageSelectionValidation(t *testing.T) {
	c := newCanned(t, fixture(map[string]string{"/content/1": pageFixture("1", "Runbook", "<h1>A</h1><h1>A</h1>")}))
	for _, args := range [][]string{{"--lines="}, {"--section=A", "--section=B"}, {"--lines=0"}, {"--section="}, {"--toc", "--section", "x"}, {"--toc", "--toc"}, {"--lines=1", "--lines=2"}, {"--path", "--toc"}, {"--lines=1", "--body-format", "storage"}} {
		if code, out, _ := run(t, append([]string{"page", "get", "1"}, args...)...); code != 2 || out != "" {
			t.Fatalf("%v: %d", args, code)
		}
	}
	if len(c.requests()) != 0 {
		t.Fatal("invalid selector fetched data")
	}
	dest := filepath.Join(t.TempDir(), "existing")
	if err := os.WriteFile(dest, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"--section=A", "--section=missing", "--lines=999"} {
		if code, out, _ := run(t, "page", "get", "1", arg, "-o", dest); code != 2 || out != "" {
			t.Fatalf("%s: %d %q", arg, code, out)
		}
		if b, err := os.ReadFile(dest); err != nil || string(b) != "original" {
			t.Fatal("destination changed")
		}
	}
}

func TestPageLateSelection(t *testing.T) {
	largePage(t)
	out := getPage(t, "123", "--lines", "5")
	wantContains(t, "last", out, "Last line", "lines=5:5", ":partial")
	wantMissing(t, "last", out, ":truncated", "xxxx")
}

func TestOutlineIgnoresCode(t *testing.T) {
	body := `<h1>Real</h1><ac:structured-macro ac:name="code"><ac:plain-text-body><![CDATA[# Hidden]]></ac:plain-text-body></ac:structured-macro>`
	newCanned(t, fixture(map[string]string{"/content/1": pageFixture("1", "Runbook", body)}))
	out := getPage(t, "1", "--toc")
	wantContains(t, "outline", out, "Real")
	wantMissing(t, "outline", out, "Hidden")
}
