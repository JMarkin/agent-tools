package driver

import "strings"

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
