package confluence

import (
	"encoding/json"
	"strings"
	"time"
)

// Page is one wiki page. IDs stay strings: Confluence ids exceed 2^53.
type Page struct {
	hasStorage bool
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Space      string    `json:"space,omitempty"`
	Parent     string    `json:"parent,omitempty"`
	Version    int       `json:"version,omitempty"`
	Updated    time.Time `json:"updated,omitzero"`
	URL        string    `json:"url,omitempty"`
	Body       string    `json:"body,omitempty"`
	Markdown   string    `json:"markdown,omitempty"`
	Labels     []Label   `json:"labels,omitempty"`
}

// Comment is a footer or inline comment; a reply carries ParentID.
type Comment struct {
	ID         string    `json:"id"`
	PageID     string    `json:"page_id,omitempty"`
	Author     string    `json:"author,omitempty"`
	Created    time.Time `json:"created,omitzero"`
	Body       string    `json:"body,omitempty"`
	Markdown   string    `json:"markdown,omitempty"`
	ParentID   string    `json:"parent_id,omitempty"`
	Inline     bool      `json:"inline,omitempty"`
	Resolved   string    `json:"resolved,omitempty"`
	Anchor     string    `json:"anchor,omitempty"`
	MatchCount int       `json:"match_count,omitempty"`
	MatchIndex int       `json:"match_index,omitempty"`
	URL        string    `json:"url,omitempty"`
}

// Attachment is a file on a page; Version > 1 means the name already existed.
type Attachment struct {
	ID        string `json:"id"`
	PageID    string `json:"page_id,omitempty"`
	Name      string `json:"name"`
	MediaType string `json:"media_type,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Version   int    `json:"version,omitempty"`
	Download  string `json:"download,omitempty"`
}

// Label is one tag; Prefix is "global" for ordinary labels.
type Label struct {
	Name   string `json:"name"`
	Prefix string `json:"prefix,omitempty"`
}

// Section is one heading-delimited slice of a storage body (D17).
type Section struct {
	Heading string `json:"heading"`
	Level   int    `json:"level"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Body    string `json:"body,omitempty"`
}

// PageSlice is one paginated read. Size is this response's item count, not a total (D8).
type PageSlice[T any] struct {
	Items     []T    `json:"items"`
	Start     int    `json:"start"`
	Limit     int    `json:"limit"`
	Size      int    `json:"size"`
	HasMore   bool   `json:"has_more,omitempty"`
	Next      string `json:"next,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// DryRun is a write request that was built but never sent; it never holds a header or token.
type DryRun struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   []byte `json:"body,omitempty"`
}

// wireRef is the {id, type} shape used by containers and ancestors.
type wireRef struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// wireBody carries storage XHTML; expand=body.storage is mandatory to see it.
type wireBody struct {
	Storage struct {
		Value string `json:"value"`
	} `json:"storage"`
}

// wireLinks are site-root-relative, so they join against the target origin (_links.base).
type wireLinks struct {
	Base     string `json:"base"`
	WebUI    string `json:"webui"`
	Download string `json:"download"`
}

type wireVersion struct {
	Number int    `json:"number"`
	When   string `json:"when"`
	By     struct {
		DisplayName string `json:"displayName"`
	} `json:"by"`
}

type pageWire struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Space struct {
		Key string `json:"key"`
	} `json:"space"`
	Ancestors []wireRef   `json:"ancestors"`
	Version   wireVersion `json:"version"`
	History   struct {
		LastUpdated struct {
			When string `json:"when"`
		} `json:"lastUpdated"`
	} `json:"history"`
	Body struct {
		Storage struct {
			Value *string `json:"value"`
		} `json:"storage"`
	} `json:"body"`
	Metadata struct {
		Labels struct {
			Results []Label `json:"results"`
		} `json:"labels"`
	} `json:"metadata"`
	Links wireLinks `json:"_links"`
}

// UnmarshalJSON flattens the nested wire page into the CLI-facing shape.
func (p *Page) UnmarshalJSON(raw []byte) error {
	var w pageWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return err
	}
	*p = Page{
		ID:         w.ID,
		Title:      w.Title,
		Space:      w.Space.Key,
		Parent:     parentOf(w.Ancestors),
		Version:    w.Version.Number,
		Updated:    parseTime(w.History.LastUpdated.When, w.Version.When),
		URL:        joinLink(w.Links.Base, w.Links.WebUI),
		hasStorage: w.Body.Storage.Value != nil,
		Labels:     w.Metadata.Labels.Results,
	}
	if p.hasStorage {
		p.Body = *w.Body.Storage.Value
	}
	return nil
}

type commentWire struct {
	ID        string    `json:"id"`
	Container wireRef   `json:"container"`
	Ancestors []wireRef `json:"ancestors"`
	History   struct {
		CreatedBy struct {
			DisplayName string `json:"displayName"`
		} `json:"createdBy"`
		CreatedDate string `json:"createdDate"`
	} `json:"history"`
	Version    wireVersion `json:"version"`
	Body       wireBody    `json:"body"`
	Extensions struct {
		Location   string `json:"location"`
		Resolution struct {
			Status string `json:"status"`
		} `json:"resolution"`
		InlineProperties struct {
			OriginalSelection string `json:"originalSelection"`
			MatchCount        int    `json:"matchCount"`
			MatchIndex        int    `json:"matchIndex"`
		} `json:"inlineProperties"`
	} `json:"extensions"`
	Links wireLinks `json:"_links"`
}

// UnmarshalJSON flattens the nested wire comment; inline metadata decides Inline and Anchor.
func (c *Comment) UnmarshalJSON(raw []byte) error {
	var w commentWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return err
	}
	*c = Comment{
		ID:         w.ID,
		PageID:     w.Container.ID,
		Author:     firstNonEmpty(w.History.CreatedBy.DisplayName, w.Version.By.DisplayName),
		Created:    parseTime(w.History.CreatedDate),
		Body:       w.Body.Storage.Value,
		ParentID:   commentParent(w.Ancestors),
		Inline:     w.Extensions.Location == "inline",
		Resolved:   w.Extensions.Resolution.Status,
		Anchor:     w.Extensions.InlineProperties.OriginalSelection,
		MatchCount: w.Extensions.InlineProperties.MatchCount,
		MatchIndex: w.Extensions.InlineProperties.MatchIndex,
		URL:        joinLink(w.Links.Base, w.Links.WebUI),
	}
	return nil
}

type attachmentWire struct {
	ID         string  `json:"id"`
	Container  wireRef `json:"container"`
	Title      string  `json:"title"`
	Extensions struct {
		FileSize  int64  `json:"fileSize"`
		MediaType string `json:"mediaType"`
	} `json:"extensions"`
	Metadata struct {
		MediaType string `json:"mediaType"`
	} `json:"metadata"`
	Version wireVersion `json:"version"`
	Links   wireLinks   `json:"_links"`
}

// UnmarshalJSON maps the server filename (title) and the extension metadata onto the model.
func (a *Attachment) UnmarshalJSON(raw []byte) error {
	var w attachmentWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return err
	}
	*a = Attachment{
		ID:        w.ID,
		PageID:    w.Container.ID,
		Name:      w.Title,
		MediaType: firstNonEmpty(w.Extensions.MediaType, w.Metadata.MediaType),
		Size:      w.Extensions.FileSize,
		Version:   w.Version.Number,
		Download:  w.Links.Download,
	}
	return nil
}

// parentOf returns the direct parent: the deepest ancestor.
func parentOf(ancestors []wireRef) string {
	if len(ancestors) == 0 {
		return ""
	}
	return ancestors[len(ancestors)-1].ID
}

// commentParent keeps only a comment ancestor, so a page container is not a reply target.
func commentParent(ancestors []wireRef) string {
	if len(ancestors) == 0 || ancestors[0].Type != "comment" {
		return ""
	}
	return ancestors[0].ID
}

// joinLink builds an absolute URL from _links.base and a webui path.
func joinLink(base, webui string) string {
	if base == "" || webui == "" || strings.HasPrefix(webui, "http") {
		return firstNonEmpty(webui, base)
	}
	return strings.TrimSuffix(base, "/") + "/" + strings.TrimPrefix(webui, "/")
}

// parseTime reads the first RFC 3339 timestamp; an absent or odd one leaves the zero time.
func parseTime(values ...string) time.Time {
	for _, value := range values {
		if value == "" {
			continue
		}
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

// firstNonEmpty returns the first non-blank candidate.
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
