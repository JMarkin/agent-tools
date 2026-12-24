package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/lockfile"
)

var ErrAmbiguous = errors.New("ambiguous cached title; use a page ID")

type Snapshots struct {
	dir            *os.Root
	lock           *lockfile.Lock
	target, server string
}

type Snapshot struct {
	Page    confluence.Page
	Dropped []string
}

// A flat page does not use Page.UnmarshalJSON, which expects Confluence's REST envelope.
type flatPage confluence.Page
type metadata struct {
	Schema         int
	Target, Server string
	Page           flatPage
	Dropped        []string
	Fetched        time.Time
	Digest         string
}

func SnapshotBase(file string) (string, error) {
	dir := filepath.Dir(file)
	if filepath.Base(dir) != ".jconf" {
		var err error
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			base, err = os.UserHomeDir()
			if err != nil {
				return "", err
			}
			base = filepath.Join(base, ".config")
		}
		dir = filepath.Join(base, "jconf")
	}
	return filepath.Abs(dir)
}

func Server(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
		return "", errors.New("unsafe server URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("expected HTTP(S) server")
	}
	u.Host = strings.ToLower(u.Host)
	if u.Scheme == "https" {
		u.Host = strings.TrimSuffix(u.Host, ":443")
	} else {
		u.Host = strings.TrimSuffix(u.Host, ":80")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

func validTarget(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func validID(id string) bool {
	return id != "" && strings.Trim(id, "0123456789") == ""
}

func OpenSnapshots(base, target, server string, offline bool) (*Snapshots, error) {
	if !validTarget(target) {
		return nil, errors.New("unsafe snapshot target")
	}
	origin, err := Server(server)
	if err != nil {
		return nil, err
	}
	dir, err := openDirectory(base, target, offline)
	if err != nil {
		return nil, err
	}
	s := &Snapshots{dir: dir, target: target, server: origin}
	if err = s.bind(offline); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Snapshots) bind(offline bool) error {
	flags := os.O_RDWR
	if !offline {
		flags |= os.O_CREATE
	}
	f, err := privateFile(s.dir, ".lock", flags)
	if err != nil {
		return err
	}
	s.lock, err = lockfile.AcquireFile(f, s.dir.Name(), 5*time.Second)
	if err != nil {
		return err
	}
	b, err := readPrivate(s.dir, ".server")
	if errors.Is(err, fs.ErrNotExist) && !offline {
		return replace(s.dir, ".server", []byte(s.server))
	}
	if err != nil {
		return err
	}
	if string(b) != s.server {
		return errors.New("snapshot target belongs to another server")
	}
	return nil
}

func (s *Snapshots) Close() {
	if s.dir == nil {
		return
	}
	_ = s.lock.Unlock()
	_ = s.dir.Close()
	s.dir = nil
}

func (s *Snapshots) Path(id string) string { return filepath.Join(s.dir.Name(), id+".md") }

func (m metadata) digest(body []byte) string {
	m.Digest = ""
	h := sha256.New()
	_ = json.NewEncoder(h).Encode(m)
	_, _ = h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func (m metadata) matches(s *Snapshots, id string) bool {
	return m.Schema == 1 && m.Target == s.target && m.Server == s.server && m.Page.ID == id && m.Page.Version > 0
}

func (s *Snapshots) load(id string) (*Snapshot, error) {
	if !validID(id) {
		return nil, errors.New("invalid snapshot ID")
	}
	raw, err := readPrivate(s.dir, id+".meta.json")
	if err != nil {
		return nil, err
	}
	var m metadata
	if json.Unmarshal(raw, &m) != nil || !m.matches(s, id) {
		return nil, fs.ErrNotExist
	}
	body, err := readPrivate(s.dir, id+".md")
	if err != nil {
		return nil, err
	}
	if m.digest(body) != m.Digest {
		return nil, fs.ErrNotExist
	}
	m.Page.Markdown = string(body)
	return &Snapshot{Page: confluence.Page(m.Page), Dropped: m.Dropped}, nil
}

func (s *Snapshots) Lookup(id, space, title string) (*Snapshot, error) {
	if id != "" {
		return s.load(id)
	}
	return s.byTitle(space, title)
}

func (s *Snapshots) byTitle(space, title string) (*Snapshot, error) {
	entries, err := fs.Glob(s.dir.FS(), "*.meta.json")
	if err != nil {
		return nil, err
	}
	var match *Snapshot
	for _, entry := range entries {
		key := strings.TrimSuffix(entry, ".meta.json")
		if !validID(key) {
			continue
		}
		snap, err := s.load(key)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if snap.Page.Space != space || snap.Page.Title != title {
			continue
		}
		if match != nil {
			return nil, ErrAmbiguous
		}
		match = snap
	}
	if match == nil {
		return nil, fs.ErrNotExist
	}
	return match, nil
}

func (s *Snapshots) Save(p confluence.Page, dropped []string) error {
	_, err := s.SaveLatest(&Snapshot{Page: p, Dropped: dropped})
	return err
}

// SaveLatest returns the snapshot backing Path, including when a newer revision wins.
func (s *Snapshots) SaveLatest(snap *Snapshot) (*Snapshot, error) {
	p := snap.Page
	if !validID(p.ID) || p.Version < 1 {
		return nil, errors.New("invalid snapshot identity")
	}
	old, err := s.load(p.ID)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if old != nil && old.Page.Version > p.Version {
		return old, nil
	}
	if err := s.write(p, snap.Dropped); err != nil {
		return nil, err
	}
	return snap, nil
}

func (s *Snapshots) write(p confluence.Page, dropped []string) error {
	body := []byte(p.Markdown)
	p.Markdown = ""
	if u, err := url.Parse(p.URL); err == nil {
		u.User = nil
		u.RawQuery = ""
		u.Fragment = ""
		p.URL = u.String()
	} else {
		p.URL = ""
	}
	m := metadata{Schema: 1, Server: s.server, Target: s.target, Page: flatPage(p), Dropped: dropped, Fetched: time.Now().UTC()}
	m.Digest = m.digest(body)
	raw, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode snapshot: %w", err)
	}
	if err := replace(s.dir, p.ID+".md", body); err != nil {
		return err
	}
	return replace(s.dir, p.ID+".meta.json", raw)
}

func (s *Snapshots) Remove(id string) error {
	if !validID(id) {
		return errors.New("invalid snapshot ID")
	}
	for _, suffix := range []string{".meta.json", ".md"} {
		if err := s.dir.Remove(id + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
