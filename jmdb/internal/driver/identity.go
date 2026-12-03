package driver

import (
	"net/url"
	"os"
	"strings"
)

// appName is the client identity servers record: jmdb~<host>, so connections from
// one machine are tellable apart in pg_stat_activity and system.query_log.
func appName() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "jmdb"
	}
	return "jmdb~" + host
}

// withApplicationName forces application_name and leaves the authority alone:
// re-encoding the whole DSN would rewrite the credentials.
func withApplicationName(rawURL, name string) string {
	base, query, _ := strings.Cut(rawURL, "?")
	kept := make([]string, 0, 4)
	for _, param := range strings.Split(query, "&") {
		if key, _, _ := strings.Cut(param, "="); key == "application_name" {
			continue
		}
		if param != "" {
			kept = append(kept, param)
		}
	}
	kept = append(kept, "application_name="+url.QueryEscape(name))
	return base + "?" + strings.Join(kept, "&")
}
