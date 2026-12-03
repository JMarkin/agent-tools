package driver

import (
	neturl "net/url"
	"strings"
)

// SQLitePath turns a sqlite URL or a plain path into a filename modernc/sqlite accepts.
// Windows drive letters stay platform independent so the conversion is testable everywhere.
func SQLitePath(url string) string {
	path := strings.TrimPrefix(url, "sqlite://")
	// A Windows URL such as sqlite:///C:/dir/db arrives here as /C:/dir/db; the drive must come first.
	if len(path) > 1 && path[0] == '/' && isDrivePath(path[1:]) {
		return path[1:]
	}
	return path
}

func isDrivePath(path string) bool {
	if len(path) < 2 || path[1] != ':' {
		return false
	}
	letter := path[0]
	ascii := 'a' <= letter && letter <= 'z' || 'A' <= letter && letter <= 'Z'
	return ascii && (len(path) == 2 || path[2] == '/' || path[2] == '\\')
}

// SQLiteReadOnlyDSN opens the file SQLitePath names with mode=ro, a file-open flag no
// statement can lift; query_only alone was bypassed by PRAGMA query_only=OFF.
// The path is URI-escaped because a space, '?' or '#' would otherwise end it early.
func SQLiteReadOnlyDSN(raw string) string {
	path, query := SQLitePath(raw), ""
	// Only a sqlite:// URL carries driver parameters; in a bare path '?' names a file.
	if rest, params, ok := strings.Cut(path, "?"); ok && strings.HasPrefix(raw, "sqlite://") {
		path, query = rest, params
	}
	// ParseQuery keeps a parameter such as _pragma; a malformed one is dropped.
	params, _ := neturl.ParseQuery(query)
	params.Set("mode", "ro")
	return "file:" + (&neturl.URL{Path: path}).EscapedPath() + "?" + params.Encode()
}
