package imap

import (
	"context"
	"strconv"
	"time"

	imapv2 "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

// plan is the read one sync pass performs.
type plan struct {
	full         bool          // the marker is ignored and every UID is read
	changedSince uint64        // CONDSTORE delta, 0 when unused
	uids         imapv2.UIDSet // nil asks for the SINCE search in since
	since        time.Time
}

// Sync returns the headers this pass read. It never writes to the server.
func (b *Backend) Sync(ctx context.Context, folder string, marker mailbox.Marker) ([]mailbox.Summary, error) {
	b.muConn.Lock()
	defer b.muConn.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, unavailable("sync", err)
	}

	selected, err := b.examine(folder)
	if err != nil {
		return nil, err
	}
	step := planSync(selected, marker, b.client.Caps().Has(imapv2.CapCondStore))
	b.remember(folder, selected, step.full)
	b.log.Debugf("imap sync %s: full=%t changed_since=%d since=%s",
		folder, step.full, step.changedSince, step.since.Format(time.RFC3339))

	numSet := step.uids
	if numSet == nil {
		if numSet, err = b.searchSince(step.since); err != nil {
			return nil, err
		}
		if len(numSet) == 0 {
			return nil, nil
		}
	}

	messages, err := b.fetch(numSet, step.changedSince)
	if err != nil {
		return nil, err
	}
	b.log.Debugf("imap sync %s: %d message(s)", folder, len(messages))
	return summaries(folder, messages), nil
}

// FetchMIME returns one message as raw RFC822 bytes, without touching \Seen.
func (b *Backend) FetchMIME(ctx context.Context, folder, serverID string) ([]byte, error) {
	marker, _ := b.Marker(folder)
	return b.fetchMIME(ctx, folder, serverID, marker.UIDValidity)
}

func (b *Backend) FetchMIMEAt(ctx context.Context, folder, serverID string, epoch uint32) ([]byte, error) {
	if epoch == 0 {
		return nil, errs.NotFound("missing UIDVALIDITY; sync the folder first")
	}
	return b.fetchMIME(ctx, folder, serverID, epoch)
}

func (b *Backend) fetchMIME(ctx context.Context, folder, serverID string, epoch uint32) ([]byte, error) {
	b.muConn.Lock()
	defer b.muConn.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, unavailable("fetch body", err)
	}

	uid, err := strconv.ParseUint(serverID, 10, 32)
	if err != nil || uid == 0 {
		return nil, errs.NotFound("%s/%s: not an IMAP UID", folder, serverID)
	}
	selected, err := b.examine(folder)
	if err != nil {
		return nil, err
	}
	if epoch != 0 && epoch != selected.UIDValidity {
		return nil, errs.NotFound("UIDVALIDITY changed; sync the folder again")
	}

	messages, err := b.client.Fetch(imapv2.UIDSetNum(imapv2.UID(uid)), &imapv2.FetchOptions{
		// PEEK is the whole point: a plain BODY[] would set \Seen on the server.
		BodySection: []*imapv2.FetchItemBodySection{{Peek: true}},
	}).Collect()
	if err != nil {
		return nil, unavailable("fetch body", err)
	}
	if len(messages) == 0 || len(messages[0].BodySection) == 0 {
		return nil, errs.NotFound("%s/%s: no such message", folder, serverID)
	}
	return messages[0].BodySection[0].Bytes, nil
}

// TookFullSync reports whether the last Sync of folder ignored its marker.
//
// That happens on a first sync and when the server's UIDVALIDITY changed:
// cached server ids from an earlier pass are dead, so the caller drops them.
func (b *Backend) TookFullSync(folder string) bool {
	b.muState.Lock()
	defer b.muState.Unlock()
	return b.fullSync[folder]
}

// Marker is the position the last Sync of folder observed; zero when unknown.
func (b *Backend) Marker(folder string) (mailbox.Marker, bool) {
	b.muState.Lock()
	defer b.muState.Unlock()
	m, ok := b.markers[folder]
	return m, ok
}

// planSync picks the cheapest complete read for marker.
func planSync(selected *imapv2.SelectData, marker mailbox.Marker, condStore bool) plan {
	firstPass := marker.UIDValidity == 0 && marker.UIDNext == 0 && marker.LastSync.IsZero()
	if firstPass || marker.UIDValidity != selected.UIDValidity {
		// UIDs restart on a UIDVALIDITY change, so nothing cached can be trusted.
		return plan{full: true, uids: allUIDs()}
	}
	if condStore && marker.ModSeq > 0 {
		return plan{changedSince: marker.ModSeq, uids: allUIDs()}
	}
	if !marker.LastSync.IsZero() {
		// No CONDSTORE: a SINCE window also catches flag changes on old messages.
		return plan{since: marker.LastSync}
	}
	return plan{uids: aboveUID(marker.UIDNext)}
}

// allUIDs is the "1:*" range: every message in the folder.
func allUIDs() imapv2.UIDSet { return imapv2.UIDSet{{Start: 1, Stop: 0}} }

// aboveUID returns "<uidnext>:*", or "1:*" when the server never sent UIDNEXT.
func aboveUID(uidNext uint32) imapv2.UIDSet {
	if uidNext == 0 {
		return allUIDs()
	}
	return imapv2.UIDSet{{Start: imapv2.UID(uidNext), Stop: 0}}
}

// remember records this pass for TookFullSync and Marker.
func (b *Backend) remember(folder string, selected *imapv2.SelectData, full bool) {
	b.muState.Lock()
	defer b.muState.Unlock()
	b.fullSync[folder] = full
	b.markers[folder] = mailbox.Marker{
		UIDValidity: selected.UIDValidity,
		UIDNext:     uint32(selected.UIDNext),
		ModSeq:      selected.HighestModSeq,
	}
}

// searchSince returns the UIDs inside the time window, empty when none match.
func (b *Backend) searchSince(since time.Time) (imapv2.UIDSet, error) {
	found, err := b.client.UIDSearch(&imapv2.SearchCriteria{Since: since}, nil).Wait()
	if err != nil {
		return nil, unavailable("search", err)
	}
	uids, _ := found.All.(imapv2.UIDSet)
	return uids, nil
}

// fetch reads envelopes and flags for numSet.
func (b *Backend) fetch(numSet imapv2.UIDSet, changedSince uint64) ([]*imapclient.FetchMessageBuffer, error) {
	options := &imapv2.FetchOptions{Envelope: true, Flags: true, RFC822Size: true}
	if changedSince > 0 {
		options.ModSeq = true
		options.ChangedSince = changedSince
	}
	messages, err := b.client.Fetch(numSet, options).Collect()
	if err != nil {
		return nil, unavailable("fetch", err)
	}
	return messages, nil
}

// summaries maps fetched data onto cache rows.
func summaries(folder string, messages []*imapclient.FetchMessageBuffer) []mailbox.Summary {
	rows := make([]mailbox.Summary, 0, len(messages))
	for _, message := range messages {
		row := mailbox.Summary{
			ServerID: strconv.FormatUint(uint64(message.UID), 10),
			Folder:   folder,
			Size:     int(message.RFC822Size),
		}
		if envelope := message.Envelope; envelope != nil {
			row.Subject = envelope.Subject
			row.Sender = senderOf(envelope)
			row.Recipients = addressesOf(envelope.To)
			row.Date = envelope.Date
			row.MessageID = envelope.MessageID
			if len(envelope.InReplyTo) > 0 {
				// Only the direct parent is a thread anchor; older references are history.
				// shortcut: go-imap exposes no References list, so a thread whose parent
				// was never captured falls back to its own anchor, upgrade when the client
				// grows a header fetch for it.
				row.InReplyTo = envelope.InReplyTo[0]
			}
		}
		for _, flag := range message.Flags {
			if flag == imapv2.FlagSeen {
				row.IsRead = true
			}
		}
		// shortcut: has_attachments stays false until BODYSTRUCTURE is fetched, add when read needs it
		rows = append(rows, row)
	}
	return rows
}

// senderOf renders the first From address as "Name <addr>" when it has a name.
func senderOf(envelope *imapv2.Envelope) string {
	if len(envelope.From) == 0 {
		return ""
	}
	from := envelope.From[0]
	if from.Name == "" {
		return from.Addr()
	}
	return from.Name + " <" + from.Addr() + ">"
}

// addressesOf keeps the resolvable addresses of a recipient list.
func addressesOf(list []imapv2.Address) []string {
	out := make([]string, 0, len(list))
	for _, address := range list {
		if addr := address.Addr(); addr != "" {
			out = append(out, addr)
		}
	}
	return out
}
