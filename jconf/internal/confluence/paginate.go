package confluence

import (
	"context"
	"net/url"
	"strconv"
)

const (
	// paginationCap is the hard stop for --all (D8); reaching it is reported, not an error.
	paginationCap = 1000
)

// DefaultLimit mirrors the documented --limit default.
const DefaultLimit = 25

// rawPage is the wire shape of every v1 list response.
type rawPage[T any] struct {
	Results []T `json:"results"`
	Start   int `json:"start"`
	Limit   int `json:"limit"`
	Size    int `json:"size"`
	Links   struct {
		Next string `json:"next"`
	} `json:"_links"`
}

// paginate walks one list endpoint; with all false it sends exactly one request.
func paginate[T any](ctx context.Context, c *Client, path string, q url.Values, limit int, all bool) (PageSlice[T], error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	query := cloneQuery(q)
	query.Set("limit", strconv.Itoa(limit))
	slice := PageSlice[T]{Limit: limit}
	start := 0
	for {
		query.Set("start", strconv.Itoa(start))
		page, err := fetchJSON[rawPage[T]](ctx, c, path, query)
		if err != nil {
			return PageSlice[T]{}, err
		}
		if len(slice.Items) == 0 {
			slice.Start = page.Start
		}
		slice.Size, slice.Next = page.Size, page.Links.Next
		slice.Items = append(slice.Items, page.Results...)
		slice.HasMore = page.Links.Next != ""
		if stopWalk(len(slice.Items), len(page.Results), all, page.Links.Next) {
			if len(slice.Items) > paginationCap || (len(slice.Items) == paginationCap && slice.HasMore) {
				slice.Items = slice.Items[:paginationCap]
				slice.Truncated = true
			}
			return slice, nil
		}
		start = nextStart(page.Links.Next, page.Start+len(page.Results))
	}
}

// stopWalk reports the end of a walk: one page only, no next link, an empty page, or the cap.
func stopWalk(got, batch int, all bool, next string) bool {
	return !all || next == "" || batch == 0 || got >= paginationCap
}

// nextStart reads the offset the server put in its next link, so --all follows its steps.
func nextStart(next string, fallback int) int {
	link, err := url.Parse(next)
	if err != nil {
		return fallback
	}
	value, err := strconv.Atoi(link.Query().Get("start"))
	if err != nil || value < 0 {
		return fallback
	}
	return value
}

// cloneQuery copies the caller's values so pagination does not mutate the caller's params.
func cloneQuery(q url.Values) url.Values {
	out := make(url.Values, len(q)+2)
	for key, values := range q {
		out[key] = append([]string(nil), values...)
	}
	return out
}
