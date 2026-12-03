package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
)

// maxConversationMembers is the hard cap of one answer; the default stays at 20.
const maxConversationMembers = 100

// conversationView is one answer: the members printed plus the counts that say
// what the cap cut and whether grouping had any identity to work with.
type conversationView struct {
	members  []cache.Thread
	omitted  int
	fallback bool
	resync   bool
}

func newConversationCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "conversation ID",
		Short: "Show every cached message of a conversation by short id or unique prefix",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := openApp(cmd, false)
			if err != nil {
				return err
			}
			defer a.close()
			return a.conversation(cmd.Context(), args[0], limit)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", defaultLimit, "maximum members")
	addOutputFlags(cmd)
	return cmd
}

// conversation answers from the cache alone: the thread is local state, so no
// provider call, no flag change and no read-state side effect happens here.
func (a *app) conversation(ctx context.Context, id string, limit int) error {
	target, err := a.resolveMessage(ctx, id)
	if err != nil {
		return err
	}
	threads, err := a.store.Threads(ctx)
	if err != nil {
		return err
	}
	members := conversationMembers(target, threads)
	upgraded, err := a.store.Meta(cache.MetaUpgraded)
	if err != nil {
		return err
	}
	// Fallback describes the conversation, not the page: a limit hiding a linked
	// member must not report the request as an unlinked single message.
	fallback := target.ConversationID == "" && target.InReplyTo == "" && len(members) == 1
	limit = conversationLimit(limit)
	omitted := max(len(members)-limit, 0)
	if len(members) > limit {
		members = members[:limit]
	}
	return a.renderConversation(conversationView{
		members:  members,
		omitted:  omitted,
		fallback: fallback,
		resync:   upgraded != "" && anyUnlinked(members),
	})
}

// conversationLimit applies the listing contract: 0 means the default, and the
// hard cap keeps one answer inside an agent's context whatever it asks for.
func conversationLimit(limit int) int {
	switch {
	case limit <= 0:
		return defaultLimit
	case limit > maxConversationMembers:
		return maxConversationMembers
	default:
		return limit
	}
}

// conversationMembers groups by connectivity, never by a per-message key: a
// reply chain A <- B <- C answers the same from every one of its messages.
func conversationMembers(target cache.Message, threads []cache.Thread) []cache.Thread {
	if target.ConversationID != "" {
		return withConversationID(threads, target.ConversationID)
	}
	byMessageID := indexByMessageID(threads)
	anchor := anchorOf(threadOf(target), byMessageID)
	members := make([]cache.Thread, 0, len(threads))
	for _, thread := range threads {
		if anchorOf(thread, byMessageID) == anchor {
			members = append(members, thread)
		}
	}
	return members
}

func withConversationID(threads []cache.Thread, conversationID string) []cache.Thread {
	members := make([]cache.Thread, 0, len(threads))
	for _, thread := range threads {
		if thread.ConversationID == conversationID {
			members = append(members, thread)
		}
	}
	return members
}

// indexByMessageID maps one node per message identity: copies of a message in
// several folders must meet at the same anchor, so the walk needs a single parent.
// The lowest non-empty in_reply_to wins, so the choice ignores row order.
func indexByMessageID(threads []cache.Thread) map[string]cache.Thread {
	byMessageID := make(map[string]cache.Thread, len(threads))
	for _, thread := range threads {
		if thread.MessageID == "" {
			continue
		}
		current, exists := byMessageID[thread.MessageID]
		if !exists || prefersParent(thread.InReplyTo, current.InReplyTo) {
			byMessageID[thread.MessageID] = thread
		}
	}
	return byMessageID
}

// prefersParent reports whether a candidate parent id beats the current one: any
// parent beats none, then the lowest id keeps copies deterministic.
func prefersParent(candidate, current string) bool {
	if candidate == "" {
		return false
	}
	return current == "" || candidate < current
}

// canonicalNode folds one copy of a message into the node its identity owns.
func canonicalNode(thread cache.Thread, byMessageID map[string]cache.Thread) cache.Thread {
	if canonical, ok := byMessageID[thread.MessageID]; ok {
		return canonical
	}
	return thread
}

// anchorOf names the root a message's in_reply_to chain reaches: itself when it
// has no parent, the first id that is not cached, or a cycle's smallest handle.
// The walk starts from the canonical node, so every copy of a message agrees.
// The walk ends by itself: every step enters a cached id it has not visited, and
// the cache is finite, so a long chain stays whole and a cycle still stops.
func anchorOf(start cache.Thread, byMessageID map[string]cache.Thread) string {
	start = canonicalNode(start, byMessageID)
	path := []cache.Thread{start}
	seen := map[string]int{anchorKey(start): 0}
	for {
		current := path[len(path)-1]
		if current.InReplyTo == "" {
			return "self:" + anchorKey(current)
		}
		parent, ok := byMessageID[current.InReplyTo]
		if !ok {
			return "reply:" + current.InReplyTo
		}
		if index, visited := seen[anchorKey(parent)]; visited {
			return "cycle:" + lowestAnchorKey(path[index:])
		}
		seen[anchorKey(parent)] = len(path)
		path = append(path, parent)
	}
}

// anchorKey is the identity the walk groups on: the message id, so copies of one
// message in two folders meet at the same anchor, and the short id when the
// provider gave none.
func anchorKey(thread cache.Thread) string {
	if thread.MessageID != "" {
		return "id:" + thread.MessageID
	}
	return "short:" + thread.ShortID
}

// lowestAnchorKey gives a cycle one name whatever message the walk entered from.
func lowestAnchorKey(path []cache.Thread) string {
	lowest := anchorKey(path[0])
	for _, thread := range path[1:] {
		if key := anchorKey(thread); key < lowest {
			lowest = key
		}
	}
	return lowest
}

// anyUnlinked reports a member the upgrade could not group: a resync fills these
// columns for mail that was cached before this binary.
func anyUnlinked(members []cache.Thread) bool {
	for _, member := range members {
		if member.ConversationID == "" && member.MessageID == "" && member.InReplyTo == "" {
			return true
		}
	}
	return false
}

func threadOf(msg cache.Message) cache.Thread {
	return cache.Thread{
		ShortID:        msg.ShortID,
		Folder:         msg.Folder,
		Subject:        msg.Subject,
		Sender:         msg.Sender,
		Date:           msg.Date,
		ConversationID: msg.ConversationID,
		MessageID:      msg.MessageID,
		InReplyTo:      msg.InReplyTo,
	}
}

func (a *app) renderConversation(view conversationView) error {
	switch a.format {
	case formatJSON:
		return a.printJSON(view.document())
	case formatJSONL:
		return a.printJSONL(append([]map[string]any{view.summary()}, view.items()...))
	default:
		maxBytes, err := budget()
		if err != nil {
			return err
		}
		text, cut := view.text(maxBytes)
		a.print(text + "\n")
		if cut {
			a.note("members cut (budget)")
		}
		return nil
	}
}

// summaryLine is the always-printed contract line, including for one member.
func (v conversationView) summaryLine() string {
	return fmt.Sprintf("conversation %d members, omitted:%d, fallback:%t, resync_required:%t",
		len(v.members), v.omitted, v.fallback, v.resync)
}

func (v conversationView) summary() map[string]any {
	return map[string]any{
		"members":         len(v.members),
		"omitted":         v.omitted,
		"fallback":        v.fallback,
		"resync_required": v.resync,
	}
}

func (v conversationView) document() map[string]any {
	document := v.summary()
	document["messages"] = v.items()
	return document
}

func (v conversationView) items() []map[string]any {
	items := make([]map[string]any, 0, len(v.members))
	for _, member := range v.members {
		items = append(items, map[string]any{
			"id":      member.ShortID,
			"folder":  member.Folder,
			"subject": member.Subject,
			"sender":  member.Sender,
			"date":    member.Date.Format(cache.DateLayout),
		})
	}
	return items
}

// text renders the summary plus the member lines that fit the budget. Dropping a
// line grows omitted, which lengthens the summary, so the drop repeats until the
// whole answer fits; a remainder that fits no line prints the summary alone.
// shortcut: a budget below the summary length cannot be met, the summary stays.
func (v conversationView) text(maxBytes int) (string, bool) {
	lines := v.memberLines()
	kept := len(lines)
	for kept > 0 {
		fitted := v.withinBudget(len(lines) - kept)
		if maxBytes <= 0 || fitted.size(lines[:kept]) <= maxBytes {
			break
		}
		kept--
	}
	view := v.withinBudget(len(lines) - kept)
	return view.render(lines[:kept]), kept < len(lines)
}

// withinBudget returns the answer the budget leaves: the dropped lines join
// omitted, so the summary counts what the reader lost.
func (v conversationView) withinBudget(dropped int) conversationView {
	v.members = v.members[:len(v.members)-dropped]
	v.omitted += dropped
	return v
}

// size counts the bytes of the answer carrying the given member lines.
func (v conversationView) size(lines []string) int {
	size := len(v.summaryLine())
	for _, line := range lines {
		size += 1 + len(line)
	}
	return size
}

// memberLines renders one contract line per member, in member order.
func (v conversationView) memberLines() []string {
	lines := make([]string, 0, len(v.members))
	for _, member := range v.members {
		lines = append(lines, strings.Join([]string{member.ShortID, member.Folder, member.Subject,
			member.Sender, member.Date.Format(cache.DateLayout)}, "  "))
	}
	return lines
}

// render joins the summary and the kept member lines.
func (v conversationView) render(lines []string) string {
	var b strings.Builder
	b.WriteString(v.summaryLine())
	for _, line := range lines {
		b.WriteByte('\n')
		b.WriteString(line)
	}
	return b.String()
}
