package confluence

import (
	"context"
	"net/url"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

const (
	// searchPath is the documented CQL endpoint; older DC builds only serve searchPathFallback.
	searchPath = "/content/search"
	// searchPathFallback is the pre-CQL endpoint, answering the same cql parameter (contract 24).
	searchPathFallback = "/search"
	// expandSearch is what a search hit needs to be reported as a page.
	expandSearch = "space,version"
)

// Search runs one query: CQL verbatim, or plain words turned into a text clause (contract 23).
func (c *Client) Search(ctx context.Context, query string, cql bool, limit int, all bool) (PageSlice[Page], error) {
	clause := query
	if !cql {
		clause = textClause(query)
	}
	q := url.Values{"cql": {clause}, "expand": {expandSearch}}
	slice, err := paginate[Page](ctx, c, searchPath, q, limit, all)
	if err == nil || errs.CodeOf(err) != errs.NotFound {
		return slice, err
	}
	// A 404 means this build has no CQL endpoint, not that the query found nothing.
	return paginate[Page](ctx, c, searchPathFallback, q, limit, all)
}

// textClause quotes plain words as one CQL text match; quotes and backslashes are escaped.
func textClause(words string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(words)
	return `text ~ "` + escaped + `"`
}
