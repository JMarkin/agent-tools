package confluence

import (
	"context"
	"encoding/json"
	"net/http"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// labelPath is the label collection of one page (contracts 21-22).
func labelPath(pageID string) string { return "/content/" + pageID + "/label" }

// Labels lists a page's labels; a page without any answers results: [].
func (c *Client) Labels(ctx context.Context, pageID string) ([]Label, error) {
	raw, err := c.Do(ctx, http.MethodGet, labelPath(pageID), nil, nil)
	if err != nil {
		return nil, err
	}
	return labelsOf(raw)
}

// AddLabel adds one global label and returns the full list the page now holds.
func (c *Client) AddLabel(ctx context.Context, pageID, name string) ([]Label, error) {
	raw, err := c.Do(ctx, http.MethodPost, labelPath(pageID), nil, globalLabel(name))
	if err != nil {
		return nil, err
	}
	return labelsOf(raw)
}

// AddLabelDry previews the label POST without sending it.
func (c *Client) AddLabelDry(ctx context.Context, pageID, name string) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.AddLabel(ctx, pageID, name)
		return nil, err
	}
	return c.DoDry(ctx, http.MethodPost, labelPath(pageID), nil, globalLabel(name))
}

// globalLabel is the one-element POST body; a page label is always the global prefix.
func globalLabel(name string) []Label {
	return []Label{{Prefix: "global", Name: name}}
}

// labelsOf decodes a v1 label list; an absent list means "no labels", not an error.
func labelsOf(raw []byte) ([]Label, error) {
	if len(raw) == 0 {
		return []Label{}, nil
	}
	var found rawPage[Label]
	if err := json.Unmarshal(raw, &found); err != nil {
		return nil, errs.Wrap(errs.Upstream, err, "decode labels")
	}
	if found.Results == nil {
		return []Label{}, nil
	}
	return found.Results, nil
}
