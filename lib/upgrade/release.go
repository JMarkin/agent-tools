// Package upgrade updates standalone CLI installations from GitHub Releases.
package upgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/version"
	"io"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	latestURL   = "https://api.github.com/repos/JMarkin/agent-tools/releases?per_page=30"
	downloadURL = "https://github.com/JMarkin/agent-tools/releases/download/"
)

var stable = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)

func versioned(current string) bool {
	base, pre, hasPre := strings.Cut(current, "-")
	return stable.MatchString(base) && (!hasPre || pre != "")
}

func newer(tag, current string) bool {
	if !stable.MatchString(tag) {
		return false
	}
	base, _, hasPre := strings.Cut(current, "-")
	if !versioned(current) {
		return false
	}
	// Go's numeric version comparator handles arbitrarily large major.minor.patch components.
	cmp := version.Compare("go"+strings.TrimPrefix(tag, "v"), "go"+strings.TrimPrefix(base, "v"))
	return cmp > 0 || cmp == 0 && hasPre
}

func fetch(ctx context.Context, url string, w io.Writer, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	// Redirects to GitHub's asset host contain signed query parameters.
	if err != nil {
		return errors.New("GitHub request failed; check connectivity and retry")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("reading release: %w", err)
	}
	if n > limit {
		return errors.New("GitHub response exceeds size limit")
	}
	return nil
}

func latest(ctx context.Context) (string, error) {
	var buf bytes.Buffer
	if err := fetch(ctx, latestURL, &buf, 2<<20); err != nil {
		return "", err
	}
	var releases []struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
	}
	if json.Unmarshal(buf.Bytes(), &releases) != nil {
		return "", errors.New("invalid GitHub releases response")
	}
	// CI can publish test tags without the prerelease flag.
	for _, r := range releases {
		if !r.Draft && !r.Prerelease && stable.MatchString(r.Tag) {
			return r.Tag, nil
		}
	}
	return "", errors.New("no stable vMAJOR.MINOR.PATCH tag in the last 30 releases")
}

func asset(tool, tag, platform, arch string) string {
	ext := ".tar.gz"
	if platform == "windows" {
		ext = ".zip"
	}
	return tool + "-" + tag + "-" + platform + "-" + arch + ext
}

func download(ctx context.Context, tool, tag string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	name := asset(tool, tag, runtime.GOOS, runtime.GOARCH)
	base := downloadURL + tag + "/"
	want, err := checksum(ctx, base, name)
	if err != nil {
		return "", err
	}
	return verifiedArchive(ctx, base, name, want)
}

func checksum(ctx context.Context, base, name string) (string, error) {
	var sums bytes.Buffer
	if err := fetch(ctx, base+"checksums-sha256.txt", &sums, 64<<10); err != nil {
		return "", err
	}
	var want string
	for line := range strings.Lines(sums.String()) {
		sum, file, ok := strings.Cut(strings.TrimSpace(line), "  ")
		if ok && file == name {
			want = sum
			break
		}
	}
	if len(want) != 64 {
		return "", fmt.Errorf("no checksum for %s", name)
	}
	return want, nil
}

func verifiedArchive(ctx context.Context, base, name, want string) (string, error) {
	f, err := os.CreateTemp("", "upgrade-*-"+name)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	err = fetch(ctx, base+name, io.MultiWriter(f, h), 256<<20)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil && fmt.Sprintf("%x", h.Sum(nil)) != want {
		err = errors.New("release SHA-256 mismatch")
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
