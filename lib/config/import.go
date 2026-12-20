package config

import (
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// ErrImport distinguishes failed imports from optional standalone settings.
var ErrImport = errors.New("invalid config import")

// ReadFile preserves the original bytes for standalone files.
func ReadFile(loc Location) ([]byte, error) {
	raw, err := os.ReadFile(loc.Path) //nolint:gosec // The caller resolved the root config.
	if err != nil {
		return nil, err
	}
	doc := map[string]any{}
	if toml.Unmarshal(raw, &doc) != nil {
		return nil, errs.New(errs.Config, "parse config %s: invalid TOML", loc.Path)
	}
	if _, ok := doc["import"]; !ok {
		return raw, nil
	}
	merged, err := MergeImports(loc, doc)
	if err != nil {
		return nil, errs.Wrap(errs.Config, ErrImport, "%v", err)
	}
	return toml.Marshal(merged)
}

// ReadMerged is the effective document. Writers must use ReadDocument instead.
func ReadMerged(loc Location) (map[string]any, error) {
	doc, err := ReadDocument(loc.Path)
	if err != nil {
		return nil, err
	}
	return MergeImports(loc, doc)
}

// MergeImports checks a proposed document without changing the root being written.
func MergeImports(loc Location, doc map[string]any) (map[string]any, error) {
	value, ok := doc["import"]
	if !ok {
		return doc, nil
	}
	paths, ok := value.([]any)
	if !ok {
		return nil, errs.New(errs.Config, "%s: import must be an array of paths", loc.Path)
	}
	result := map[string]any{}
	for i, item := range paths {
		name, ok := item.(string)
		if !ok || name == "" {
			return nil, errs.New(errs.Config, "%s: invalid import[%d] path", loc.Path, i)
		}
		part, err := readImport(loc, name)
		if err != nil {
			return nil, err
		}
		if err := merge(result, part, name); err != nil {
			return nil, err
		}
	}
	if err := merge(result, doc, loc.Path); err != nil {
		return nil, err
	}
	delete(result, "import")
	return result, nil
}

func openImport(loc Location, name string) (*os.File, error) {
	dir := filepath.Dir(loc.Path)
	if !loc.Trusted {
		if !filepath.IsLocal(name) || strings.HasPrefix(name, "~/") {
			return nil, errors.New("path outside project config directory")
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		return root.OpenFile(name, os.O_RDONLY|nonblock, 0)
	}
	if strings.HasPrefix(name, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		name = filepath.Join(home, name[2:])
	} else if !filepath.IsAbs(name) {
		name = filepath.Join(dir, name)
	}
	return os.OpenFile(name, os.O_RDONLY|nonblock, 0) //nolint:gosec // Trusted configs may use external paths.
}

func readImport(loc Location, name string) (map[string]any, error) {
	f, err := openImport(loc, name)
	// Missing imports must not trigger the optional root config fallback.
	if err != nil {
		return nil, errs.New(errs.Config, "open import %q: %v", name, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errs.New(errs.Config, "import %q must be a regular file", name)
	}
	// A writable endpoint can redirect credentials even without containing any.
	if loc.Trusted && !trustedImport(info) {
		return nil, errs.New(errs.Config, "unsafe import %q: require current owner and no group or other write access", name)
	}
	return decodeImport(f, info, name)
}

func decodeImport(f io.Reader, info os.FileInfo, name string) (map[string]any, error) {
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, errs.New(errs.Config, "cannot read import %q", name)
	}
	doc := map[string]any{}
	if toml.Unmarshal(raw, &doc) != nil {
		return nil, errs.New(errs.Config, "import %q: invalid TOML", name)
	}
	if _, ok := doc["import"]; ok {
		return nil, errs.New(errs.Config, "import %q: nested imports are not allowed", name)
	}
	if !privateImport(info) && hasSecret("", doc) {
		return nil, errs.New(errs.Config, "import %q contains credentials: require current owner and mode 0400 or 0600", name)
	}
	return doc, nil
}

func merge(dst, src map[string]any, file string) error {
	for k, v := range src {
		prev, ok := dst[k]
		if !ok {
			dst[k] = v
			continue
		}
		if reflect.TypeOf(prev) != reflect.TypeOf(v) {
			return errs.New(errs.Config, "%s: incompatible types for %q", file, k)
		}
		switch x := v.(type) {
		case map[string]any:
			if err := merge(prev.(map[string]any), x, file); err != nil {
				return err
			}
		case []any:
			dst[k] = append(prev.([]any), x...)
		default:
			dst[k] = v
		}
	}
	return nil
}

var secretKey = regexp.MustCompile(`(?i)(password|token|secret|passwd|pwd|api_key|credential|auth)`)
var userinfo = regexp.MustCompile(`://[^/@\s]+@`)

// Sensitive is the fallback for values not classified by a tool's schema.
func Sensitive(key string, value any) bool {
	s, _ := value.(string)
	if secretKey.MatchString(key) || userinfo.MatchString(s) {
		return true
	}
	_, query, ok := strings.Cut(s, "?")
	if !ok {
		return false
	}
	query, _, _ = strings.Cut(query, "#")
	for pair := range strings.SplitSeq(query, "&") {
		raw, _, _ := strings.Cut(pair, "=")
		name, err := url.QueryUnescape(raw)
		if err != nil || secretKey.MatchString(name) {
			return true
		}
	}
	return false
}

func mailAuthMethod(key string, value any) bool {
	return strings.HasPrefix(key, "accounts.") && strings.HasSuffix(key, ".ews.auth") && (value == "ntlm" || value == "basic")
}

func hasSecret(key string, v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if hasSecret(joinPath(key, k), child) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(x, func(child any) bool {
			return !mailAuthMethod(key, child) && hasSecret(key, child)
		})
	case string:
		return x != "" && Sensitive(key, x)
	}
	return false
}
