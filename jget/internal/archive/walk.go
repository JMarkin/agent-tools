package archive

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// urlFile holds the canonical URL of an entry.
const urlFile = "url"

// Walk visits every entry that carries a readable version, in path order.
func (a *Archive) Walk(fn func(Entry, []Version) error) error {
	entries, err := a.entries()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		versions, err := a.Versions(entry)
		if err != nil {
			return err
		}
		if len(versions) == 0 {
			continue
		}
		if err := fn(entry, versions); err != nil {
			return err
		}
	}
	return nil
}

// entries lists the entry directories below the root.
func (a *Archive) entries() ([]Entry, error) {
	out := make([]Entry, 0, 16)
	err := filepath.WalkDir(a.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() || path == a.Root {
			return nil
		}
		raw, err := os.ReadFile(filepath.Join(path, urlFile)) //nolint:gosec // archive tree
		if err != nil {
			return nil
		}
		out = append(out, Entry{Dir: path, URL: strings.TrimSpace(string(raw))})
		return nil
	})
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "walk %s", a.Root)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].URL < out[j].URL })
	return out, nil
}

// Stats summarizes the archive.
type Stats struct {
	Entries  int
	Versions int
	Bytes    int64
	Oldest   int64
	Newest   int64
}

// Stats walks the archive and counts what it holds.
func (a *Archive) Stats() (Stats, error) {
	var stats Stats
	err := a.Walk(func(entry Entry, versions []Version) error {
		stats.Entries++
		stats.Versions += len(versions)
		size, err := dirSize(entry.Dir)
		if err != nil {
			return err
		}
		stats.Bytes += size
		for _, v := range versions {
			at := v.Meta.FetchedAt.UnixMilli()
			if stats.Oldest == 0 || at < stats.Oldest {
				stats.Oldest = at
			}
			if at > stats.Newest {
				stats.Newest = at
			}
		}
		return nil
	})
	return stats, err
}

// dirSize sums the file sizes below a directory.
func dirSize(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, errs.Wrap(errs.Failure, err, "size %s", dir)
	}
	return total, nil
}

// EntrySize reports the bytes stored for one entry.
func EntrySize(entry Entry) int64 {
	size, err := dirSize(entry.Dir)
	if err != nil {
		return 0
	}
	return size
}

// Forget removes every entry holding the URL, whatever credential scope it
// was stored under.
func (a *Archive) Forget(rawURL string) ([]string, error) {
	target, err := NormalizeURL(rawURL)
	if err != nil {
		return nil, err
	}
	entries, err := a.entries()
	if err != nil {
		return nil, err
	}
	removed := make([]string, 0, 1)
	for _, entry := range entries {
		if entry.URL != target {
			continue
		}
		if err := os.RemoveAll(entry.Dir); err != nil {
			return removed, errs.Wrap(errs.Failure, err, "remove %s", entry.Dir)
		}
		removed = append(removed, entry.Dir)
	}
	return removed, nil
}

// ForgetAll removes the whole archive tree.
func (a *Archive) ForgetAll() ([]string, error) {
	entries, err := a.entries()
	if err != nil {
		return nil, err
	}
	removed := make([]string, 0, len(entries))
	for _, entry := range entries {
		if err := os.RemoveAll(entry.Dir); err != nil {
			return removed, errs.Wrap(errs.Failure, err, "remove %s", entry.Dir)
		}
		removed = append(removed, entry.Dir)
	}
	return removed, nil
}
