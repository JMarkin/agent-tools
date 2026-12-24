package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// Meta is the commit record of one stored version.
type Meta struct {
	Session        string             `json:"session,omitempty"`
	SelectionProof string             `json:"selection_proof,omitempty"`
	Git            map[string]string  `json:"git,omitempty"`
	Schema         int                `json:"schema"`
	URL            string             `json:"url"`
	FinalURL       string             `json:"final_url"`
	FetchedAt      time.Time          `json:"fetched_at"`
	ValidatedAt    time.Time          `json:"validated_at"`
	Status         int                `json:"status"`
	ContentType    string             `json:"content_type"`
	ResolvedMode   string             `json:"resolved_mode"`
	Provider       string             `json:"provider"`
	Title          string             `json:"title,omitempty"`
	Classification string             `json:"classification"`
	QualityRank    int                `json:"quality_rank"`
	Credentials    string             `json:"credentials"`
	Validators     Validators         `json:"validators"`
	Freshness      Freshness          `json:"freshness"`
	Vary           []string           `json:"vary"`
	BodySHA256     string             `json:"body_sha256"`
	HasRawBody     bool               `json:"has_raw_body"`
	MarkdownBytes  int                `json:"markdown_bytes"`
	Tokens         int                `json:"tokens"`
	Truncated      bool               `json:"truncated"`
	Guard          output.GuardReport `json:"guard"`
	Warnings       []string           `json:"warnings"`
	ElapsedMS      int64              `json:"elapsed_ms"`
}

// Validators are the server validators a revalidation can use.
type Validators struct {
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
}

// Freshness is the cache policy the server declared.
type Freshness struct {
	CacheControl string     `json:"cache_control,omitempty"`
	Expires      *time.Time `json:"expires,omitempty"`
	NoStore      bool       `json:"no_store"`
	Private      bool       `json:"private"`
}

// Fetch is what a caller stores: the commit record and the payloads.
type Fetch struct {
	Meta     Meta
	Markdown []byte
	Raw      []byte
}

// Version is one stored version on disk.
type Version struct {
	Name string
	Meta Meta
}

// Archive is a root directory holding one tree per entry.
type Archive struct {
	Root string
	Now  func() time.Time
}

// New returns an archive rooted at root.
func New(root string) *Archive {
	return &Archive{Root: root, Now: time.Now}
}

// timestamp renders a version name: millisecond UTC, sortable.
func timestamp(t time.Time) string {
	return t.UTC().Format("20060102T150405.000Z")
}

// Append writes one version. Body, then markdown, then fsync, then meta.json:
// a reader only sees a version once its metadata file exists.
func (a *Archive) Append(entry Entry, f Fetch) (Version, error) {
	dir := filepath.Join(entry.Dir, "v")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Version{}, errs.Wrap(errs.Failure, err, "create %s", dir)
	}
	if err := ensureURLFile(entry); err != nil {
		return Version{}, err
	}
	base := timestamp(a.now())
	for attempt := 0; attempt < 100; attempt++ {
		name := base
		if attempt > 0 {
			name = base + "-" + strconv.Itoa(attempt)
		}
		ok, err := a.writeVersion(dir, name, f)
		if err != nil {
			return Version{}, err
		}
		if ok {
			return Version{Name: name, Meta: f.Meta}, nil
		}
	}
	return Version{}, errs.New(errs.Failure, "could not find a free version name in %s", dir)
}

// writeVersion writes one version; a name collision returns false.
func (a *Archive) writeVersion(dir, name string, f Fetch) (bool, error) {
	created := make([]string, 0, 3)
	cleanup := func() {
		for _, p := range created {
			_ = os.Remove(p)
		}
	}
	if f.Raw != nil {
		ok, err := writeZstd(filepath.Join(dir, name+".body.zst"), f.Raw)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
		created = append(created, filepath.Join(dir, name+".body.zst"))
	}
	mdPath := filepath.Join(dir, name+".md")
	ok, err := writeSynced(mdPath, f.Markdown)
	if err != nil {
		cleanup()
		return false, err
	}
	if !ok {
		cleanup()
		return false, nil
	}
	created = append(created, mdPath)
	meta, err := json.Marshal(f.Meta)
	if err != nil {
		cleanup()
		return false, errs.Wrap(errs.Failure, err, "encode metadata for %s", entryURL(f.Meta))
	}
	metaPath := filepath.Join(dir, name+".json")
	ok, err = writeSynced(metaPath, meta)
	if err != nil {
		cleanup()
		return false, err
	}
	if !ok {
		cleanup()
		return false, nil
	}
	return true, nil
}

// entryURL reports the URL of a record for error messages.
func entryURL(m Meta) string {
	if m.URL != "" {
		return m.URL
	}
	return "an entry"
}

// writeSynced writes bytes and fsyncs them. A file that already exists returns
// false and is never overwritten.
func writeSynced(path string, data []byte) (bool, error) {
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // path is derived from the archive root
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return false, nil
		}
		return false, errs.Wrap(errs.Failure, err, "create %s", path)
	}
	defer fh.Close()
	if _, err := fh.Write(data); err != nil {
		return false, errs.Wrap(errs.Failure, err, "write %s", path)
	}
	if err := fh.Sync(); err != nil {
		return false, errs.Wrap(errs.Failure, err, "fsync %s", path)
	}
	return true, nil
}

// writeZstd compresses a raw body and writes it under the same collision rule.
func writeZstd(path string, data []byte) (bool, error) {
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf)
	if err != nil {
		return false, errs.Wrap(errs.Failure, err, "compress %s", path)
	}
	if _, err := zw.Write(data); err != nil {
		return false, errs.Wrap(errs.Failure, err, "compress %s", path)
	}
	if err := zw.Close(); err != nil {
		return false, errs.Wrap(errs.Failure, err, "compress %s", path)
	}
	return writeSynced(path, buf.Bytes())
}

// Versions lists the readable versions of an entry, oldest first. A version
// without its metadata file is invisible.
func (a *Archive) Versions(entry Entry) ([]Version, error) {
	dir := filepath.Join(entry.Dir, "v")
	names, err := versionNames(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0, len(names))
	for _, name := range names {
		meta, err := readMeta(filepath.Join(dir, name+".json"))
		if err != nil {
			continue
		}
		meta.ValidatedAt = lastValidated(filepath.Join(dir, name+validatedSuffix), meta.ValidatedAt)
		out = append(out, Version{Name: name, Meta: meta})
	}
	return out, nil
}

// versionNames lists version names without their suffixes.
func versionNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, errs.Wrap(errs.Failure, err, "read %s", dir)
	}
	seen := make(map[string]bool, len(entries))
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if e.IsDir() || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// readMeta parses one metadata file.
func readMeta(path string) (Meta, error) {
	b, err := os.ReadFile(path) //nolint:gosec // path is derived from the archive root
	if err != nil {
		return Meta{}, err
	}
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		return Meta{}, err
	}
	return m, nil
}

// Markdown reads the delivered markdown of a version.
func (a *Archive) Markdown(entry Entry, version string) ([]byte, error) {
	path := filepath.Join(entry.Dir, "v", version+".md")
	b, err := os.ReadFile(path) //nolint:gosec // path is derived from the archive root
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "read %s", path)
	}
	return b, nil
}

// Raw reads the stored raw body of a version, if any.
func (a *Archive) Raw(entry Entry, version string) ([]byte, error) {
	path := filepath.Join(entry.Dir, "v", version+".body.zst")
	compressed, err := os.ReadFile(path) //nolint:gosec // path is derived from the archive root
	if err != nil {
		return nil, nil // an entry stored with --no-raw has no body
	}
	zr, err := zstd.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "open %s", path)
	}
	defer zr.Close()
	out, err := zr.DecodeAll(compressed, nil)
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "decode %s", path)
	}
	return out, nil
}

// validatedSuffix names the marker file holding the last validation time of a
// version, so a revalidation needs no new version.
const validatedSuffix = ".validated"

// Touch records a validation of a stored version at at. The payloads stay put,
// so a revalidation never appends a version.
func (a *Archive) Touch(entry Entry, from Version, at time.Time) error {
	path := filepath.Join(entry.Dir, "v", from.Name+validatedSuffix)
	if err := os.WriteFile(path, []byte(at.UTC().Format(time.RFC3339Nano)+"\n"), 0o600); err != nil {
		return errs.Wrap(errs.Failure, err, "write %s", path)
	}
	return nil
}

// lastValidated reads a validation marker, falling back to the stored value.
func lastValidated(path string, fallback time.Time) time.Time {
	b, err := os.ReadFile(path) //nolint:gosec // path is derived from the archive root
	if err != nil {
		return fallback
	}
	at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
	if err != nil {
		return fallback
	}
	return at
}

// Newest returns the latest version, or nil when there is none.
func Newest(versions []Version) *Version {
	if len(versions) == 0 {
		return nil
	}
	return &versions[len(versions)-1]
}

// ensureURLFile writes the canonical URL of an entry once.
func ensureURLFile(entry Entry) error {
	path := filepath.Join(entry.Dir, urlFile)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.WriteFile(path, []byte(entry.URL+"\n"), 0o600); err != nil {
		return errs.Wrap(errs.Failure, err, "write %s", path)
	}
	return nil
}

// now reports the clock.
func (a *Archive) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}
