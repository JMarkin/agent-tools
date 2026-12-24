package confluence

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/content/md"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

const (
	// expandPage is mandatory: a field not requested comes back as an _expandable stub.
	expandMeta = "version,space,history,ancestors,metadata.labels"
	expandPage = "body.storage," + expandMeta
	// expandChildren is all a child listing needs; ancestors are not requested there.
	expandChildren = "version,space"
	// expandTree asks for the chain the space listing derives Parent from.
	expandTree = "version,ancestors"
	// expandHistory fetches the stored body and the author of one version.
	expandHistory = "content.storage,by"
	// diffContext is how many unchanged lines each hunk shows around a change.
	diffContext = 3
	// maxDiffCells bounds the LCS table; a larger edit degrades to a whole-block replace.
	maxDiffCells = 4 << 20
	// copyAttachmentCap bounds one buffered copy: Server/DC has no server-side copy.
	copyAttachmentCap = 64 << 20
)

// Get reads one page with every field the CLI reports.
func (c *Client) Get(ctx context.Context, id string) (*Page, error) {
	return c.readCurrent(ctx, id, "", "", expandPage)
}

func (c *Client) Probe(ctx context.Context, id, space, title string) (*Page, error) {
	return c.readCurrent(ctx, id, space, title, expandMeta)
}

func (c *Client) readCurrent(ctx context.Context, id, space, title, expand string) (*Page, error) {
	var page Page
	var err error
	if id == "" {
		page, err = c.byTitle(ctx, space, title, expand)
	} else {
		page, err = fetchJSON[Page](ctx, c, "/content/"+id, url.Values{"expand": {expand}})
	}
	if err != nil {
		return nil, err
	}
	if !page.matches(id, space, title) {
		return nil, errs.New(errs.Upstream, "unexpected page identity or version")
	}
	if expand == expandPage && !page.hasStorage {
		return nil, errs.New(errs.Upstream, "missing page storage")
	}
	return &page, nil
}

func (p Page) matches(id, space, title string) bool {
	if p.ID == "" || p.Version <= 0 {
		return false
	}
	if id != "" {
		return p.ID == id
	}
	return p.Space == space && p.Title == title
}

// GetByTitle resolves a space+title pair; a title must identify exactly one page.
func (c *Client) GetByTitle(ctx context.Context, spaceKey, title string) (*Page, error) {
	return c.readCurrent(ctx, "", spaceKey, title, expandPage)
}

func (c *Client) byTitle(ctx context.Context, spaceKey, title, expand string) (Page, error) {
	query := url.Values{
		"spaceKey": {spaceKey},
		"title":    {title},
		"type":     {"page"},
		"status":   {"current"},
		"expand":   {expand},
	}
	found, err := fetchJSON[rawPage[Page]](ctx, c, "/content", query)
	if err != nil {
		return Page{}, err
	}
	switch len(found.Results) {
	case 1:
		return found.Results[0], nil
	case 0:
		return Page{}, errs.New(errs.NotFound, "no page titled %q in space %s", title, spaceKey)
	}
	return Page{}, errs.New(errs.Upstream, "%d pages titled %q in space %s", len(found.Results), title, spaceKey).
		WithHint("ambiguous title, address the page by id")
}

// Children lists the direct children of one page.
func (c *Client) Children(ctx context.Context, id string, limit int, all bool) (PageSlice[Page], error) {
	query := url.Values{"expand": {expandChildren}}
	return paginate[Page](ctx, c, "/content/"+id+"/child/page", query, limit, all)
}

// Tree lists the pages of one space; Parent is the top-level ancestor the tree groups by.
func (c *Client) Tree(ctx context.Context, spaceKey string, limit int, all bool) (PageSlice[Page], error) {
	query := url.Values{"type": {"page"}, "expand": {expandTree}}
	rows, err := paginate[treeRow](ctx, c, "/space/"+spaceKey+"/content", query, limit, all)
	if err != nil {
		return PageSlice[Page]{}, err
	}
	slice := PageSlice[Page]{
		Items:     make([]Page, len(rows.Items)),
		Start:     rows.Start,
		Limit:     rows.Limit,
		Size:      rows.Size,
		HasMore:   rows.HasMore,
		Next:      rows.Next,
		Truncated: rows.Truncated,
	}
	for i, row := range rows.Items {
		slice.Items[i] = row.page(spaceKey)
	}
	return slice, nil
}

// treeRow is one space listing row; the Page decoder keeps only the deepest ancestor.
type treeRow struct {
	ID        string      `json:"id"`
	Title     string      `json:"title"`
	Ancestors []wireRef   `json:"ancestors"`
	Version   wireVersion `json:"version"`
	Links     wireLinks   `json:"_links"`
}

// page flattens one row; the whole chain stays out of the model, so Parent is its root.
func (r treeRow) page(spaceKey string) Page {
	parent := ""
	if len(r.Ancestors) > 0 {
		parent = r.Ancestors[0].ID
	}
	return Page{
		ID:      r.ID,
		Title:   r.Title,
		Space:   spaceKey,
		Parent:  parent,
		Version: r.Version.Number,
		Updated: parseTime(r.Version.When),
		URL:     joinLink(r.Links.Base, r.Links.WebUI),
	}
}

// History reads one stored version, including its storage body.
func (c *Client) History(ctx context.Context, id string, version int) (*Page, error) {
	path := "/content/" + id + "/version/" + strconv.Itoa(version)
	row, err := fetchJSON[versionRow](ctx, c, path, url.Values{"expand": {expandHistory}})
	if err != nil {
		return nil, err
	}
	// content.body.storage is the v1 shape; the contract names content.storage.
	body := firstNonEmpty(row.Content.Body.Storage.Value, row.Content.Storage.Value)
	return &Page{
		ID:      firstNonEmpty(row.Content.ID, id),
		Title:   row.Content.Title,
		Version: row.Number,
		Updated: parseTime(row.When),
		URL:     joinLink(row.Links.Base, row.Links.WebUI),
		Body:    body,
	}, nil
}

// versionRow is one /version/{n} answer: the body and title sit under content.
type versionRow struct {
	Number  int    `json:"number"`
	When    string `json:"when"`
	Content struct {
		ID      string   `json:"id"`
		Title   string   `json:"title"`
		Body    wireBody `json:"body"`
		Storage struct {
			Value string `json:"value"`
		} `json:"storage"`
	} `json:"content"`
	Links wireLinks `json:"_links"`
}

// Diff renders a unified diff of the two storage bodies.
func (c *Client) Diff(ctx context.Context, id string, from, to int) (string, error) {
	before, err := c.History(ctx, id, from)
	if err != nil {
		return "", err
	}
	after, err := c.History(ctx, id, to)
	if err != nil {
		return "", err
	}
	return unifiedDiff(from, to, before.Body, after.Body), nil
}

// lineOp is one line of an edit script: ' ' kept, '-' removed, '+' added.
type lineOp struct {
	kind byte
	text string
}

// unifiedDiff renders the line diff between two bodies as a patch with version headers.
func unifiedDiff(from, to int, before, after string) string {
	ops := lineOps(splitLines(before), splitLines(after))
	first, last := changeWindow(ops)
	if first < 0 {
		return ""
	}
	start, end := max(first-diffContext, 0), min(last+1+diffContext, len(ops))
	oldAt, newAt := startLines(ops[:start])
	oldCount, newCount := sideCounts(ops[start:end])
	if oldCount == 0 {
		oldAt--
	}
	if newCount == 0 {
		newAt--
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- a/version/%d\n+++ b/version/%d\n", from, to)
	fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", oldAt, oldCount, newAt, newCount)
	for _, op := range ops[start:end] {
		out.WriteByte(op.kind)
		out.WriteString(op.text)
		out.WriteByte('\n')
	}
	return out.String()
}

// splitLines splits a body without inventing a line for an empty one.
func splitLines(body string) []string {
	if body == "" {
		return nil
	}
	return strings.Split(body, "\n")
}

// lineOps computes an LCS edit script, or a full replace when the table would be too big.
func lineOps(a, b []string) []lineOp {
	if len(a)*len(b) > maxDiffCells {
		return replaceOps(a, b)
	}
	table := lcsTable(a, b)
	width := len(b) + 1
	at := func(i, j int) int32 { return table[i*width+j] }
	ops := make([]lineOp, 0, len(a)+len(b))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			ops = append(ops, lineOp{' ', a[i]})
			i, j = i+1, j+1
		case at(i+1, j) >= at(i, j+1):
			ops = append(ops, lineOp{'-', a[i]})
			i++
		default:
			ops = append(ops, lineOp{'+', b[j]})
			j++
		}
	}
	for ; i < len(a); i++ {
		ops = append(ops, lineOp{'-', a[i]})
	}
	for ; j < len(b); j++ {
		ops = append(ops, lineOp{'+', b[j]})
	}
	return ops
}

// lcsTable fills suffix LCS lengths: cell (i,j) is the LCS of a[i:] and b[j:].
func lcsTable(a, b []string) []int32 {
	width := len(b) + 1
	table := make([]int32, (len(a)+1)*width)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			cell := i*width + j
			switch {
			case a[i] == b[j]:
				table[cell] = table[(i+1)*width+j+1] + 1
			case table[(i+1)*width+j] >= table[i*width+j+1]:
				table[cell] = table[(i+1)*width+j]
			default:
				table[cell] = table[i*width+j+1]
			}
		}
	}
	return table
}

// replaceOps is the degraded script for a body pair too large for the LCS table.
func replaceOps(a, b []string) []lineOp {
	ops := make([]lineOp, 0, len(a)+len(b))
	for _, line := range a {
		ops = append(ops, lineOp{'-', line})
	}
	for _, line := range b {
		ops = append(ops, lineOp{'+', line})
	}
	return ops
}

// changeWindow returns the bounds of the changed ops, or -1 when nothing changed.
func changeWindow(ops []lineOp) (first, last int) {
	first, last = -1, -1
	for i, op := range ops {
		if op.kind == ' ' {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	return first, last
}

// startLines returns the 1-based line numbers the ops after this prefix start at.
func startLines(ops []lineOp) (old, fresh int) {
	old, fresh = 1, 1
	for _, op := range ops {
		if op.kind != '+' {
			old++
		}
		if op.kind != '-' {
			fresh++
		}
	}
	return old, fresh
}

// sideCounts reports how many old and new lines one op range covers.
func sideCounts(ops []lineOp) (old, fresh int) {
	for _, op := range ops {
		if op.kind != '+' {
			old++
		}
		if op.kind != '-' {
			fresh++
		}
	}
	return old, fresh
}

// CreateSpec is one page to create; Body is storage XHTML, already converted.
type CreateSpec struct {
	Space  string
	Title  string
	Parent string
	Body   string
}

// UpdateSpec is one page to update; an empty Title or Parent keeps the current value.
type UpdateSpec struct {
	ID             string
	Title          string
	Body           string
	ExpectVersion  int
	Minor          bool
	VersionComment string
	Parent         string
	// BodyIsStorage skips the Markdown conversion UpdateSection does by default.
	BodyIsStorage bool
	Patch         *md.Patch
}

// spaceRef is the {key} shape writes carry.
type spaceRef struct {
	Key string `json:"key"`
}

// storageBody is the write half of wireBody: writes must name their representation.
type storageBody struct {
	Storage struct {
		Value          string `json:"value"`
		Representation string `json:"representation"`
	} `json:"storage"`
}

// newStorageBody wraps storage XHTML for a write request.
func newStorageBody(value string) storageBody {
	var body storageBody
	body.Storage.Value = value
	body.Storage.Representation = "storage"
	return body
}

// createRequest is the POST /content body shared by create, copy and their dry runs.
type createRequest struct {
	Type      string      `json:"type"`
	Title     string      `json:"title"`
	Space     spaceRef    `json:"space"`
	Ancestors []wireRef   `json:"ancestors,omitempty"`
	Body      storageBody `json:"body"`
}

// createBody builds a create request; ancestors appear only when a parent is given.
func createBody(space, title, parent, body string) createRequest {
	req := createRequest{
		Type:  "page",
		Title: title,
		Space: spaceRef{Key: space},
		Body:  newStorageBody(body),
	}
	if parent != "" {
		req.Ancestors = []wireRef{{ID: parent}}
	}
	return req
}

// updateRequest is the PUT /content/{id} body shared by update, section update and move.
type updateRequest struct {
	ID        string      `json:"id"`
	Type      string      `json:"type"`
	Title     string      `json:"title"`
	Space     spaceRef    `json:"space"`
	Ancestors []wireRef   `json:"ancestors,omitempty"`
	Body      storageBody `json:"body"`
	Version   versionRef  `json:"version"`
}

// versionRef bumps the version and carries the optional edit note.
type versionRef struct {
	Number    int    `json:"number"`
	MinorEdit bool   `json:"minorEdit,omitempty"`
	Message   string `json:"message,omitempty"`
}

// updateBody builds the PUT request from the page's current state plus the requested changes.
func updateBody(page *Page, spec UpdateSpec, body string) updateRequest {
	req := updateRequest{
		ID:      spec.ID,
		Type:    "page",
		Title:   firstNonEmpty(spec.Title, page.Title),
		Space:   spaceRef{Key: page.Space},
		Body:    newStorageBody(body),
		Version: versionRef{Number: page.Version + 1, MinorEdit: spec.Minor, Message: spec.VersionComment},
	}
	if spec.Parent != "" && spec.Parent != page.Parent {
		req.Ancestors = []wireRef{{ID: spec.Parent}}
	}
	return req
}

// decodePage flattens one content response; an empty body leaves the zero page.
func decodePage(raw []byte) (*Page, error) {
	page := Page{}
	if len(raw) == 0 {
		return &page, nil
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, errs.Wrap(errs.Upstream, err, "decode page")
	}
	return &page, nil
}

// Create makes one page from storage XHTML.
func (c *Client) Create(ctx context.Context, spec CreateSpec) (*Page, error) {
	raw, err := c.Do(ctx, http.MethodPost, "/content", nil, createBody(spec.Space, spec.Title, spec.Parent, spec.Body))
	if err != nil {
		return nil, err
	}
	return decodePage(raw)
}

// CreateDry previews the create request without sending it.
func (c *Client) CreateDry(ctx context.Context, spec CreateSpec) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.Create(ctx, spec)
		return nil, err
	}
	return c.DoDry(ctx, http.MethodPost, "/content", nil, createBody(spec.Space, spec.Title, spec.Parent, spec.Body))
}

// Update rewrites one page with a bumped version.
func (c *Client) Update(ctx context.Context, spec UpdateSpec) (*Page, error) {
	req, err := c.prepareUpdate(ctx, spec)
	if err != nil {
		return nil, err
	}
	raw, err := c.Do(ctx, http.MethodPut, "/content/"+spec.ID, nil, req)
	if err != nil {
		return nil, err
	}
	page, err := decodePage(raw)
	if err == nil && spec.Patch != nil && !page.matches(spec.ID, "", "") {
		return nil, errs.New(errs.Upstream, "unexpected published page identity or version")
	}
	return page, err
}

// UpdateDry previews the PUT; the read stays, because the body carries version+1.
func (c *Client) UpdateDry(ctx context.Context, spec UpdateSpec) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.Update(ctx, spec)
		return nil, err
	}
	req, err := c.prepareUpdate(ctx, spec)
	if err != nil {
		return nil, err
	}
	return c.DoDry(ctx, http.MethodPut, "/content/"+spec.ID, nil, req)
}

func (c *Client) prepareUpdate(ctx context.Context, spec UpdateSpec) (updateRequest, error) {
	if spec.Patch != nil && (spec.ID == "" || spec.ExpectVersion <= 0) {
		return updateRequest{}, errs.New(errs.Usage, "patch requires a page id and a positive version")
	}
	page, err := c.readForWrite(ctx, spec)
	if err != nil {
		return updateRequest{}, err
	}
	if spec.Patch != nil {
		spec.Body, err = spec.Patch.Apply(page.Body)
		if err != nil {
			return updateRequest{}, err
		}
	}
	return updateBody(page, spec, spec.Body), nil
}

// readForWrite reads the current page and enforces the caller's version pin.
func (c *Client) readForWrite(ctx context.Context, spec UpdateSpec) (*Page, error) {
	page, err := c.Get(ctx, spec.ID)
	if err != nil {
		return nil, err
	}
	if spec.ExpectVersion != 0 && spec.ExpectVersion != page.Version {
		return nil, errs.New(errs.Conflict, "version conflict: pinned %d, server has %d",
			spec.ExpectVersion, page.Version)
	}
	return page, nil
}

// UpdateSection replaces exactly one heading section; every other byte round-trips.
func (c *Client) UpdateSection(ctx context.Context, spec UpdateSpec, heading string) (*Page, error) {
	page, body, err := c.sectionBody(ctx, spec, heading)
	if err != nil {
		return nil, err
	}
	raw, err := c.Do(ctx, http.MethodPut, "/content/"+spec.ID, nil, updateBody(page, spec, body))
	if err != nil {
		return nil, err
	}
	return decodePage(raw)
}

// UpdateSectionDry previews the spliced PUT; the read and the splice stay, the send does not.
func (c *Client) UpdateSectionDry(ctx context.Context, spec UpdateSpec, heading string) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.UpdateSection(ctx, spec, heading)
		return nil, err
	}
	page, body, err := c.sectionBody(ctx, spec, heading)
	if err != nil {
		return nil, err
	}
	return c.DoDry(ctx, http.MethodPut, "/content/"+spec.ID, nil, updateBody(page, spec, body))
}

// sectionBody reads the page and returns it with the body one section replaced.
func (c *Client) sectionBody(ctx context.Context, spec UpdateSpec, heading string) (*Page, string, error) {
	page, err := c.readForWrite(ctx, spec)
	if err != nil {
		return nil, "", err
	}
	body, err := spliceSection(page, spec, heading)
	if err != nil {
		return nil, "", err
	}
	return page, body, nil
}

// spliceSection returns the page body with only the target section's content replaced.
func spliceSection(page *Page, spec UpdateSpec, heading string) (string, error) {
	if heading == "" {
		return "", errs.New(errs.Usage, "section heading is empty")
	}
	if heading == page.Title {
		return "", errs.New(errs.Usage, "page title %q is not a section", heading)
	}
	sections, err := md.Split([]byte(page.Body))
	if err != nil {
		return "", err
	}
	index, err := sectionIndex(sections, heading)
	if err != nil {
		return "", err
	}
	newBody := spec.Body
	if !spec.BodyIsStorage {
		storage, err := md.MarkdownToStorage([]byte(spec.Body))
		if err != nil {
			return "", err
		}
		newBody = string(storage)
	}
	target := sections[index]
	// Section.Body is body[contentAt:End], so its start follows from the length.
	contentAt := target.End - len(target.Body)
	return page.Body[:contentAt] + newBody + page.Body[target.End:], nil
}

// sectionIndex finds the single section with this exact heading.
func sectionIndex(sections []md.Section, heading string) (int, error) {
	index, count := -1, 0
	for i, section := range sections {
		if section.Heading == heading {
			index = i
			count++
		}
	}
	switch {
	case count == 1:
		return index, nil
	case count > 1:
		return -1, errs.New(errs.Usage, "%d sections are titled %q, address the body directly", count, heading)
	case len(sections) == 0:
		return -1, errs.New(errs.Usage, "no section %q: the page has no headings", heading)
	}
	return -1, errs.New(errs.Usage, "no section %q, available: %s", heading, headingList(sections))
}

// headingList names the sections a caller may target.
func headingList(sections []md.Section) string {
	names := make([]string, len(sections))
	for i, section := range sections {
		names[i] = section.Heading
	}
	return strings.Join(names, ", ")
}

// Delete removes one page; the status filter is what Server/DC accepts.
func (c *Client) Delete(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodDelete, "/content/"+id, url.Values{"status": {"current"}}, nil)
	return err
}

// DeleteDry previews the delete without sending it.
func (c *Client) DeleteDry(ctx context.Context, id string) (*DryRun, error) {
	if !c.DryRunEnabled() {
		return nil, c.Delete(ctx, id)
	}
	return c.DoDry(ctx, http.MethodDelete, "/content/"+id, url.Values{"status": {"current"}}, nil)
}

// Move re-parents one page, optionally into another space.
func (c *Client) Move(ctx context.Context, id, parent, space string) (*Page, error) {
	page, err := c.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	raw, err := c.Do(ctx, http.MethodPut, "/content/"+id, nil, moveBody(page, parent, space))
	if err != nil {
		return nil, err
	}
	return decodePage(raw)
}

// MoveDry previews the move; the read stays, because the body carries version+1.
func (c *Client) MoveDry(ctx context.Context, id, parent, space string) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.Move(ctx, id, parent, space)
		return nil, err
	}
	page, err := c.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return c.DoDry(ctx, http.MethodPut, "/content/"+id, nil, moveBody(page, parent, space))
}

// moveBody resends the page with a new parent and, across spaces, a new space key.
func moveBody(page *Page, parent, space string) updateRequest {
	req := updateBody(page, UpdateSpec{ID: page.ID}, page.Body)
	if parent != "" {
		req.Ancestors = []wireRef{{ID: parent}}
	}
	if space != "" {
		req.Space = spaceRef{Key: space}
	}
	return req
}

// Copy clones one page; attachment bytes are copied one file at a time.
func (c *Client) Copy(ctx context.Context, id, space, title, parent string, withAttachments bool) (*Page, error) {
	source, err := c.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	raw, err := c.Do(ctx, http.MethodPost, "/content", nil, createBody(space, title, parent, source.Body))
	if err != nil {
		return nil, err
	}
	created, err := decodePage(raw)
	if err != nil {
		return nil, err
	}
	if withAttachments {
		if err := c.copyAttachments(ctx, source, created.ID); err != nil {
			return nil, err
		}
	}
	return created, nil
}

// CopyDry previews only the create: attachment uploads need the new page id.
func (c *Client) CopyDry(ctx context.Context, id, space, title, parent string, withAttachments bool) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.Copy(ctx, id, space, title, parent, withAttachments)
		return nil, err
	}
	source, err := c.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return c.DoDry(ctx, http.MethodPost, "/content", nil, createBody(space, title, parent, source.Body))
}

// copyAttachments re-uploads every source file onto the new page, one request each.
func (c *Client) copyAttachments(ctx context.Context, source *Page, targetID string) error {
	if targetID == "" {
		return errs.New(errs.Upstream, "copy %s: the new page has no id", source.ID)
	}
	query := url.Values{"expand": {"version,metadata,extensions"}}
	listed, err := paginate[Attachment](ctx, c, "/content/"+source.ID+"/child/attachment", query, 0, true)
	if err != nil {
		return err
	}
	for _, file := range listed.Items {
		if err := c.copyAttachment(ctx, file, targetID); err != nil {
			return err
		}
	}
	return nil
}

// copyAttachment downloads one file and uploads it again through the one upload path.
// shortcut: the file is buffered and capped, stream it once attachment.go owns uploads.
func (c *Client) copyAttachment(ctx context.Context, file Attachment, targetID string) error {
	data, err := c.readLink(ctx, file.Download, file.Name)
	if err != nil {
		return err
	}
	_, err = c.postUpload(ctx, targetID, uploadForm{Name: file.Name, Data: data})
	return err
}

// readLink reads a site link; the target must stay on the site or the token leaves it (D3).
func (c *Client) readLink(ctx context.Context, link, name string) ([]byte, error) {
	target, err := c.downloadTarget(link)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "build download %s", name)
	}
	req.Header.Set("Authorization", c.authHeader())
	req.Header.Set("User-Agent", c.opts.UserAgent)
	return c.transfer(req, http.MethodGet, link)
}

// downloadTarget resolves a _links.download against the site and refuses another host, so a
// hostile or rewritten link cannot carry the bearer token off site (D3).
func (c *Client) downloadTarget(link string) (string, error) {
	trimmed := strings.TrimSpace(link)
	if trimmed == "" {
		return "", errs.New(errs.Upstream, "attachment download link is empty")
	}
	target, err := c.site.Parse(trimmed)
	if err != nil {
		return "", errs.Wrap(errs.Upstream, err, "download link %q", link)
	}
	if target.Host != c.site.Host {
		return "", errs.New(errs.Upstream, "download link host %s differs from site host %s",
			target.Host, c.site.Host)
	}
	return target.String(), nil
}

// transfer runs one non-JSON request: Do validates JSON, which file bytes never are.
func (c *Client) transfer(req *http.Request, method, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(req.Context(), c.opts.Timeout)
	defer cancel()
	resp, err := c.http.Do(req.WithContext(ctx))
	if err != nil {
		return nil, errs.Wrap(errs.Upstream, err, "%s %s", method, path)
	}
	defer resp.Body.Close()
	failed := resp.StatusCode < 200 || resp.StatusCode > 299
	limit := int64(copyAttachmentCap)
	if failed {
		limit = maxResponse
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, errs.Wrap(errs.Upstream, err, "read %s %s", method, path)
	}
	if failed {
		return nil, statusError(method, resp, raw)
	}
	if int64(len(raw)) > limit {
		return nil, errs.New(errs.Upstream, "%s %s: response over the %d byte cap", method, path, limit)
	}
	return raw, nil
}
