package confluence

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/content/md"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

const (
	// expandComment is mandatory: extensions carries the inline anchor and the resolution.
	expandComment = "body.storage,history,version,extensions"
	// commentPath is the POST target every comment flavor shares (contracts 14-16).
	commentPath = "/content"
)

// Comments lists footer and inline comments; inline filtering stays with the caller (D20).
func (c *Client) Comments(ctx context.Context, pageID string, limit int, all bool) ([]Comment, error) {
	query := url.Values{"expand": {expandComment}, "depth": {"all"}}
	slice, err := paginate[Comment](ctx, c, "/content/"+pageID+"/child/comment", query, limit, all)
	if err != nil {
		return nil, err
	}
	if slice.Items == nil {
		return []Comment{}, nil
	}
	return slice.Items, nil
}

// Add posts a footer comment on the page.
func (c *Client) Add(ctx context.Context, pageID, markdown string) (*Comment, error) {
	req, err := addRequest(pageID, markdown)
	if err != nil {
		return nil, err
	}
	return c.postComment(ctx, req)
}

// AddDry previews the comment POST without sending it.
func (c *Client) AddDry(ctx context.Context, pageID, markdown string) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.Add(ctx, pageID, markdown)
		return nil, err
	}
	req, err := addRequest(pageID, markdown)
	if err != nil {
		return nil, err
	}
	return c.DoDry(ctx, http.MethodPost, commentPath, nil, req)
}

// Reply answers an existing comment; no container and no location, the server derives both.
func (c *Client) Reply(ctx context.Context, parentID, markdown string) (*Comment, error) {
	req, err := replyRequest(parentID, markdown)
	if err != nil {
		return nil, err
	}
	return c.postComment(ctx, req)
}

// ReplyDry previews the reply POST without sending it.
func (c *Client) ReplyDry(ctx context.Context, parentID, markdown string) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.Reply(ctx, parentID, markdown)
		return nil, err
	}
	req, err := replyRequest(parentID, markdown)
	if err != nil {
		return nil, err
	}
	return c.DoDry(ctx, http.MethodPost, commentPath, nil, req)
}

// addRequest builds a footer-comment POST body.
func addRequest(pageID, markdown string) (commentRequest, error) {
	body, err := commentBody(markdown)
	if err != nil {
		return commentRequest{}, err
	}
	return commentRequest{Type: "comment", Container: &wireRef{ID: pageID, Type: "page"}, Body: body}, nil
}

// replyRequest builds a reply POST body: the parent alone decides the page and the location.
func replyRequest(parentID, markdown string) (commentRequest, error) {
	body, err := commentBody(markdown)
	if err != nil {
		return commentRequest{}, err
	}
	return commentRequest{Type: "comment", Ancestors: []wireRef{{ID: parentID, Type: "comment"}}, Body: body}, nil
}

// AddInline anchors a comment on anchor text; the match count is derived, never supplied (D20).
func (c *Client) AddInline(ctx context.Context, pageID, markdown, anchor string, matchIndex int) (*Comment, error) {
	req, err := c.inlineRequest(ctx, pageID, markdown, anchor, matchIndex)
	if err != nil {
		return nil, err
	}
	return c.postComment(ctx, req)
}

// AddInlineDry previews the inline POST; the page read stays, because the count needs the body.
func (c *Client) AddInlineDry(ctx context.Context, pageID, markdown, anchor string, matchIndex int) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.AddInline(ctx, pageID, markdown, anchor, matchIndex)
		return nil, err
	}
	req, err := c.inlineRequest(ctx, pageID, markdown, anchor, matchIndex)
	if err != nil {
		return nil, err
	}
	return c.DoDry(ctx, http.MethodPost, commentPath, nil, req)
}

// inlineRequest derives the anchor count from the page the comment is attached to.
func (c *Client) inlineRequest(ctx context.Context, pageID, markdown, anchor string, matchIndex int) (commentRequest, error) {
	page, err := c.Get(ctx, pageID)
	if err != nil {
		return commentRequest{}, err
	}
	count, err := anchorMatch(page.Body, anchor, matchIndex)
	if err != nil {
		return commentRequest{}, err
	}
	req, err := addRequest(pageID, markdown)
	if err != nil {
		return commentRequest{}, err
	}
	req.Extensions = &commentAnchor{
		Location: "inline",
		InlineProperties: inlineProperties{
			OriginalSelection: anchor,
			MatchCount:        count,
			MatchIndex:        matchIndex,
		},
	}
	return req, nil
}

// anchorMatch counts the anchor in the rendered text and checks the caller's index.
func anchorMatch(storage, anchor string, matchIndex int) (int, error) {
	if anchor == "" {
		return 0, errs.New(errs.Usage, "an inline comment needs anchor text")
	}
	rendered, err := md.ConvertStorage([]byte(storage), md.Options{})
	if err != nil {
		return 0, err
	}
	count := strings.Count(rendered.Markdown, anchor)
	if count == 0 {
		return 0, errs.New(errs.Usage, "anchor %q is not in the page text", anchor).
			WithHint("re-fetch the page and quote the text as it renders")
	}
	if matchIndex < 0 || matchIndex >= count {
		return 0, errs.New(errs.Usage, "match index %d is out of range 0..%d", matchIndex, count-1)
	}
	return count, nil
}

// postComment sends one comment POST and flattens the answer.
func (c *Client) postComment(ctx context.Context, req commentRequest) (*Comment, error) {
	raw, err := c.Do(ctx, http.MethodPost, commentPath, nil, req)
	if err != nil {
		return nil, err
	}
	return decodeComment(raw)
}

// commentRequest is the POST /content body for every comment flavor.
type commentRequest struct {
	Type       string         `json:"type"`
	Container  *wireRef       `json:"container,omitempty"`
	Ancestors  []wireRef      `json:"ancestors,omitempty"`
	Body       storageBody    `json:"body"`
	Extensions *commentAnchor `json:"extensions,omitempty"`
}

// commentAnchor is the inline location; a reply never carries it.
type commentAnchor struct {
	Location         string           `json:"location"`
	InlineProperties inlineProperties `json:"inlineProperties"`
}

// inlineProperties anchors by match count and index, not by a character offset (D20).
type inlineProperties struct {
	OriginalSelection string `json:"originalSelection"`
	MatchCount        int    `json:"matchCount"`
	MatchIndex        int    `json:"matchIndex"`
}

// commentBody converts Markdown the way a page body is converted, so stored XHTML matches.
func commentBody(markdown string) (storageBody, error) {
	storage, err := md.MarkdownToStorage([]byte(markdown))
	if err != nil {
		return storageBody{}, err
	}
	return newStorageBody(string(storage)), nil
}

// decodeComment flattens one comment response; an empty body leaves the zero comment.
func decodeComment(raw []byte) (*Comment, error) {
	comment := Comment{}
	if len(raw) == 0 {
		return &comment, nil
	}
	if err := json.Unmarshal(raw, &comment); err != nil {
		return nil, errs.Wrap(errs.Upstream, err, "decode comment")
	}
	return &comment, nil
}
