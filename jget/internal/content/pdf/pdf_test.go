package pdf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

func TestGoldenText(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("testdata", "hello.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	text, err := Text(data)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "hello.golden.txt"))
	if err != nil {
		t.Fatalf("missing golden file: %v", err)
	}
	if strings.TrimSpace(text) != strings.TrimSpace(string(want)) {
		t.Fatalf("text differs:\n--- got ---\n%s\n--- want ---\n%s", text, want)
	}
}

func TestExtractorInterface(t *testing.T) {
	t.Parallel()
	var ex Extractor = pureGo{}
	if _, err := ex.Text([]byte("not a pdf")); err == nil {
		t.Fatal("garbage accepted as a pdf")
	}
}

func TestUnreadablePDF(t *testing.T) {
	t.Parallel()
	_, err := Text([]byte("%PDF-1.4\nbroken"))
	if err == nil {
		t.Fatal("broken pdf accepted")
	}
	if code := errs.CodeOf(err); code != errs.Unreadable {
		t.Fatalf("code = %d, want unreadable", code)
	}
}
