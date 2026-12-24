package cli

import (
	"errors"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/safeoutput"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/content/md"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/pageref"
	"github.com/spf13/cobra"
)

type pageView struct {
	*cache.Snapshot
	tags []string
	path string
}

func checkPageOrigin(raw, server string) error {
	raw = strings.TrimSpace(raw)
	if raw != "" && strings.Trim(raw, "0123456789") == "" {
		return nil
	}
	bad := errs.New(errs.Usage, "expected a page URL on the configured server")
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" {
		return bad
	}
	if !safePagePath(u) {
		return bad
	}
	return matchOrigin(u, server)
}

func safePagePath(u *url.URL) bool {
	return u.Path != "" && !strings.ContainsAny(u.Path, "\\%") && !strings.Contains(strings.ToLower(u.RawPath), "%2f") && path.Clean(u.Path) == strings.TrimSuffix(u.Path, "/")
}

func matchOrigin(u *url.URL, server string) error {
	bad := errs.New(errs.Usage, "page URL outside configured server")
	if u.Host == "" && u.Scheme == "" && strings.HasPrefix(u.Path, "/") {
		base, err := url.Parse(server)
		if err != nil {
			return bad
		}
		u.Host, u.Scheme = base.Host, base.Scheme
	}
	u.RawQuery, u.Fragment, u.RawFragment, u.RawPath = "", "", "", ""
	base, err := cache.Server(server)
	if err != nil {
		return bad
	}
	full, err := cache.Server(u.String())
	if err != nil || full != base && !strings.HasPrefix(full, base+"/") {
		return bad
	}
	return nil
}

func cacheError(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return errs.New(errs.NotFound, "no cached page")
	}
	if errors.Is(err, cache.ErrAmbiguous) {
		return errs.New(errs.Usage, "ambiguous cached title; use a page ID")
	}
	return errs.Wrap(errs.Failure, err, "page cache")
}

type pageDestination struct {
	path string
	dir  *os.Root
}

func (d *pageDestination) prepare(base string) error {
	if d.path == "" {
		return nil
	}
	dir, err := safeoutput.Parent(d.path, filepath.Join(base, "cache"))
	if errors.Is(err, safeoutput.ErrUnsafe) {
		return errs.New(errs.Usage, "unsafe page output path")
	}
	if err != nil {
		return errs.Wrap(errs.Failure, err, "resolve output directory")
	}
	d.dir = dir
	info, err := dir.Lstat(filepath.Base(d.path))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !regularOutput(info) {
		return errs.New(errs.Usage, "output must not alias managed cache files")
	}
	return nil
}

func regularOutput(info os.FileInfo) bool {
	return info.Mode().IsRegular() && info.Sys().(*syscall.Stat_t).Nlink == 1
}

func (d *pageDestination) close() {
	if d.dir != nil {
		_ = d.dir.Close()
	}
}

func pageForRead(cmd *cobra.Command, args []string, ref pageref.Ref, dest *pageDestination) (*pageView, error) {
	loc, err := locateFor(cmd)
	if err != nil {
		return nil, err
	}
	target, err := configuredTarget(cmd, loc)
	if err != nil {
		return nil, err
	}
	if !config.CheckURL(target.URL) {
		return nil, errs.New(errs.Config, "target url must be an http(s) URL")
	}
	if len(args) > 0 {
		if err := checkPageOrigin(args[0], target.URL); err != nil {
			return nil, err
		}
	}
	base, err := cache.SnapshotBase(loc.Path)
	if err != nil {
		return nil, cacheError(err)
	}
	if err := dest.prepare(base); err != nil {
		return nil, err
	}
	return readScoped(cmd, ref, loc, target, base)
}

func readScoped(cmd *cobra.Command, ref pageref.Ref, loc config.Location, target *config.Target, base string) (*pageView, error) {
	var err error
	offline, _ := cmd.Flags().GetBool("offline")
	bypass, _ := cmd.Flags().GetBool("no-cache")
	var store *cache.Snapshots
	var old *cache.Snapshot
	if !bypass {
		store, err = cache.OpenSnapshots(base, target.Name, target.URL, offline)
		if err != nil {
			return nil, cacheError(err)
		}
		defer store.Close()
		old, err = store.Lookup(ref.PageID, ref.SpaceKey, ref.Title)
		if offline {
			return offlinePage(store, old, err)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, cache.ErrAmbiguous) {
			return nil, cacheError(err)
		}
	}
	target, err = authorizedTarget(cmd, loc, target)
	if err != nil {
		return nil, err
	}
	client, err := clientFor(cmd, target, false)
	if err != nil {
		return nil, err
	}
	return onlinePage(cmd, ref, client, store, old)
}

func offlinePage(store *cache.Snapshots, snap *cache.Snapshot, err error) (*pageView, error) {
	if err != nil {
		return nil, cacheError(err)
	}
	return &pageView{snap, []string{":offline"}, store.Path(snap.Page.ID)}, nil
}

func remoteTag(err error) string {
	if status := confluence.HTTPStatus(err); status != 0 {
		return strconv.Itoa(status)
	}
	var ne net.Error
	if errors.As(err, &ne) {
		if ne.Timeout() {
			return "timeout"
		}
		return "network"
	}
	return "upstream"
}

func fallback(store *cache.Snapshots, old *cache.Snapshot, err error) (*pageView, error) {
	if old == nil {
		return nil, err
	}
	return &pageView{old, []string{":stale", ":error:" + remoteTag(err)}, store.Path(old.Page.ID)}, nil
}

func onlinePage(cmd *cobra.Command, ref pageref.Ref, c *confluence.Client, store *cache.Snapshots, old *cache.Snapshot) (*pageView, error) {
	if old == nil {
		return loadFresh(cmd, ref, c, store, nil, nil)
	}
	meta, err := c.Probe(cmd.Context(), ref.PageID, ref.SpaceKey, ref.Title)
	if err != nil {
		return fallback(store, old, err)
	}
	if meta.ID != old.Page.ID {
		old, err = store.Lookup(meta.ID, "", "")
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, cacheError(err)
		}
	} else if meta.Version == old.Page.Version {
		meta.Body, meta.Markdown = old.Page.Body, old.Page.Markdown
		old.Page = *meta
		return &pageView{old, []string{":hit"}, store.Path(meta.ID)}, nil
	}
	if old != nil && meta.Version < old.Page.Version {
		return fallback(store, old, errs.New(errs.Upstream, "version regression"))
	}
	return loadFresh(cmd, ref, c, store, old, meta)
}

func loadFresh(cmd *cobra.Command, ref pageref.Ref, c *confluence.Client, store *cache.Snapshots, old *cache.Snapshot, probe *confluence.Page) (*pageView, error) {
	tag := ":miss"
	if probe != nil {
		tag = ":refreshed"
	}
	p, err := fetchRef(cmd, c, ref)
	if err != nil {
		return fallback(store, old, err)
	}
	if probe != nil && (p.ID != probe.ID || p.Version < probe.Version) {
		return fallback(store, old, errs.New(errs.Upstream, "page changed during reload"))
	}
	snap, err := convertSnapshot(p)
	if err != nil {
		return nil, err
	}
	if store == nil {
		return &pageView{snap, []string{":no-cache"}, ""}, nil
	}
	current, err := store.SaveLatest(snap)
	if err != nil {
		return nil, cacheError(err)
	}
	if current.Page.Version > p.Version {
		return fallback(store, current, errs.New(errs.Upstream, "version regression"))
	}
	return &pageView{current, []string{tag}, store.Path(p.ID)}, nil
}

func convertSnapshot(p *confluence.Page) (*cache.Snapshot, error) {
	result, err := md.ConvertStorage([]byte(p.Body), md.Options{})
	if err != nil {
		return nil, err
	}
	page := *p
	page.Markdown = result.Markdown
	return &cache.Snapshot{Page: page, Dropped: result.Dropped}, nil
}

func liveStore(cmd *cobra.Command, c *confluence.Client) (*cache.Snapshots, error) {
	loc, err := locateFor(cmd)
	if err != nil {
		return nil, err
	}
	base, err := cache.SnapshotBase(loc.Path)
	if err != nil {
		return nil, err
	}
	name, server := c.Instance()
	return cache.OpenSnapshots(base, name, server, false)
}

func saveCurrent(s *cache.Snapshots, page *confluence.Page) error {
	snap, err := convertSnapshot(page)
	if err != nil {
		return err
	}
	return s.Save(snap.Page, snap.Dropped)
}

func incidentalPage(cmd *cobra.Command, c *confluence.Client, ref pageref.Ref) (*confluence.Page, error) {
	store, err := liveStore(cmd, c)
	if err != nil {
		report(cmd.ErrOrStderr(), "cache: unavailable")
		return fetchRef(cmd, c, ref)
	}
	defer store.Close()
	p, err := fetchRef(cmd, c, ref)
	if err == nil && saveCurrent(store, p) != nil {
		report(cmd.ErrOrStderr(), "cache: could not save page")
	}
	return p, err
}

func forgetPage(cmd *cobra.Command, c *confluence.Client, id string) {
	store, err := liveStore(cmd, c)
	if err == nil {
		defer store.Close()
		err = store.Remove(id)
	}
	if err != nil {
		report(cmd.ErrOrStderr(), "cache: could not remove deleted page")
	}
}

func published(cmd *cobra.Command, c *confluence.Client, p *confluence.Page) error {
	store, err := liveStore(cmd, c)
	if err != nil {
		report(cmd.ErrOrStderr(), "cache: page published; refresh and invalidation unavailable")
	} else {
		refreshPublished(cmd, c, store, p)
		store.Close()
	}
	return emit(cmd, writePayload(p), optionsOf(cmd))
}

func refreshPublished(cmd *cobra.Command, c *confluence.Client, s *cache.Snapshots, p *confluence.Page) {
	current, err := c.Get(cmd.Context(), p.ID)
	if err == nil && current.Version >= p.Version && saveCurrent(s, current) == nil {
		return
	}
	// Response excerpts can contain private page contents; report only the failure category.
	report(cmd.ErrOrStderr(), "cache: page published but refresh failed")
	old, err := s.Lookup(p.ID, "", "")
	if errors.Is(err, os.ErrNotExist) || err == nil && old.Page.Version >= p.Version {
		return
	}
	if err != nil || s.Remove(p.ID) != nil {
		report(cmd.ErrOrStderr(), "cache: previous snapshot could not be invalidated")
	}
}
