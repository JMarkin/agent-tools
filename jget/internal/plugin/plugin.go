package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/html"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// The extractor kinds plugins.toml knows.
const (
	TypeCSS    = "css"
	TypeBinary = "binary"
)

// Timeout bounds one binary extractor run.
var Timeout = 10 * time.Second

// Extractor is one [[extractor]] entry of plugins.toml.
type Extractor struct {
	Name    string   `toml:"name"`
	Match   string   `toml:"match"`
	Type    string   `toml:"type"`
	Command string   `toml:"command"`
	Content string   `toml:"content"`
	Title   string   `toml:"title"`
	Strip   []string `toml:"strip"`
}

// config is the plugins.toml document shape.
type config struct {
	Extractor []Extractor `toml:"extractor"`
}

// Load reads and validates the extractor entries of a plugins.toml file.
func Load(path string) ([]Extractor, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // the path is the operator's own plugins.toml
	if err != nil {
		return nil, errs.Wrap(errs.Usage, err, "read %s", path)
	}
	var cfg config
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return nil, errs.Wrap(errs.Usage, err, "parse %s", path)
	}
	for i, ex := range cfg.Extractor {
		if err := ex.validate(i); err != nil {
			return nil, err
		}
	}
	return cfg.Extractor, nil
}

// Matches reports whether the extractor's regular expression matches the URL.
func (e Extractor) Matches(u *url.URL) bool {
	re, err := regexp.Compile(e.Match)
	if err != nil {
		return false
	}
	return re.MatchString(u.String())
}

// validate rejects an entry the pipeline cannot run.
func (e Extractor) validate(index int) error {
	if e.Name == "" {
		return errs.New(errs.Usage, "extractor %d: missing name", index)
	}
	if _, err := regexp.Compile(e.Match); err != nil {
		return errs.Wrap(errs.Usage, err, "extractor %s: invalid match", e.Name)
	}
	switch e.Type {
	case TypeCSS:
		if e.Content == "" {
			return errs.New(errs.Usage, "extractor %s: css extractor needs content", e.Name)
		}
	case TypeBinary:
		if e.Command == "" {
			return errs.New(errs.Usage, "extractor %s: binary extractor needs command", e.Name)
		}
	default:
		return errs.New(errs.Usage, "extractor %s: unknown type %q", e.Name, e.Type)
	}
	return nil
}

// NewDocument extracts a page with the configured extractor. The caller falls
// back to the generic path when this returns an error.
func NewDocument(ex Extractor, u *url.URL, body []byte) (content.Document, error) {
	switch ex.Type {
	case TypeCSS:
		return cssDocument(ex, u, body)
	case TypeBinary:
		return binaryDocument(ex, u, body)
	default:
		return content.Document{}, errs.New(errs.Usage, "unknown extractor type %q", ex.Type)
	}
}

// cssDocument runs the selectors of a CSS extractor in process.
func cssDocument(ex Extractor, u *url.URL, body []byte) (content.Document, error) {
	if ex.Content == "" {
		return content.Document{}, errs.New(errs.Usage, "extractor %s: css extractor needs content", ex.Name)
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return content.Document{}, errs.Wrap(errs.Unreadable, err, "parse html")
	}
	root := doc.Find(ex.Content).First()
	if root.Length() == 0 {
		return content.Document{}, errs.New(errs.Unreadable, "selector %q matched nothing", ex.Content)
	}
	markup, err := root.Html()
	if err != nil {
		return content.Document{}, errs.Wrap(errs.Unreadable, err, "read html fragment")
	}
	converted, err := html.Convert([]byte("<html><body>"+markup+"</body></html>"), html.Options{BaseURL: u, Strip: ex.Strip})
	if err != nil {
		return content.Document{}, err
	}
	title := converted.Title
	if ex.Title != "" {
		title = strings.TrimSpace(doc.Find(ex.Title).First().Text())
	}
	return content.Document{
		Title:    title,
		Markdown: converted.Markdown,
		Links:    converted.Links,
		Provider: ex.Name,
	}, nil
}

// binaryOutput is the contract of an external extractor on stdout.
type binaryOutput struct {
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
}

// binaryDocument runs an external extractor: URL on stdin, body on fd 3.
func binaryDocument(ex Extractor, u *url.URL, body []byte) (content.Document, error) {
	if ex.Command == "" {
		return content.Document{}, errs.New(errs.Usage, "extractor %s: binary extractor needs command", ex.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	// shortcut: the command runs through sh -c, so a plugin may pass a whole
	// command line; add cmd /c when Windows support is required.
	cmd := exec.CommandContext(ctx, "sh", "-c", ex.Command) //nolint:gosec // the command is the user's own plugins.toml entry
	// A plugin that spawns children keeps the pipes open after the kill.
	cmd.WaitDelay = Timeout
	cmd.Stdin = strings.NewReader(u.String())
	f, err := bodyFile(body)
	if err != nil {
		return content.Document{}, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	cmd.ExtraFiles = []*os.File{f}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return content.Document{}, errs.New(errs.Failure, "extractor %s timed out after %s", ex.Name, Timeout)
		}
		failure := errs.Wrap(errs.Failure, err, "extractor %s failed", ex.Name)
		if message := strings.TrimSpace(stderr.String()); message != "" {
			failure = failure.WithHint("%s", message)
		}
		return content.Document{}, failure
	}
	var parsed binaryOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return content.Document{}, errs.Wrap(errs.Failure, err, "extractor %s printed invalid json", ex.Name)
	}
	if parsed.Title == "" && parsed.Markdown == "" {
		return content.Document{}, errs.New(errs.Failure, "extractor %s printed an empty result", ex.Name)
	}
	return content.Document{Title: parsed.Title, Markdown: parsed.Markdown, Provider: ex.Name}, nil
}

// bodyFile parks the body in a temporary file that becomes fd 3 of the child.
func bodyFile(body []byte) (*os.File, error) {
	f, err := os.CreateTemp("", "jget-plugin-body-*")
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "create body file")
	}
	if _, err := f.Write(body); err != nil {
		return nil, errors.Join(errs.Wrap(errs.Failure, err, "write body file"), f.Close(), os.Remove(f.Name()))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, errors.Join(errs.Wrap(errs.Failure, err, "rewind body file"), f.Close(), os.Remove(f.Name()))
	}
	return f, nil
}
