package ews

import (
	"context"
	"errors"
	"time"

	ewsclient "github.com/mhewedy/ews"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

// itemPage is one parsed FindItem answer.
type itemPage struct {
	items  []rawItem
	done   bool
	newest time.Time
}

// Sync reads the headers newer than marker, paging until a short page.
func (b *Backend) Sync(ctx context.Context, folder string, marker mailbox.Marker) ([]mailbox.Summary, error) {
	target, err := b.folderRef(ctx, folder)
	if err != nil {
		return nil, err
	}
	restriction := receivedAfter(marker.LastSync)
	var summaries []mailbox.Summary
	newest := marker.LastSync
	for offset := 0; ; {
		answer, err := b.findItemPage(ctx, target, restriction, offset)
		if err != nil {
			return nil, err
		}
		page, err := parseItems(answer)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, summarize(page.items, folder)...)
		if page.newest.After(newest) {
			newest = page.newest
		}
		if page.done {
			break
		}
		offset += len(page.items)
	}
	b.mu.Lock()
	b.markers[folder] = mailbox.Marker{LastSync: newest}
	b.mu.Unlock()
	return summaries, nil
}

// findItemPage runs one FindItem page. A farm that rejects message:ConversationId
// gets one retry without it; the sticky flag then covers the rest of the session.
func (b *Backend) findItemPage(ctx context.Context, target folderRef, restriction string, offset int) (itemEnvelope, error) {
	var answer itemEnvelope
	err := b.transport.callXML(ctx, findItemEnvelope(target, restriction, offset, pageSize, b.conversationID()), &answer)
	if err == nil || !b.conversationID() {
		return answer, err
	}
	var soapErr *ewsclient.SoapError
	if !errors.As(err, &soapErr) {
		return itemEnvelope{}, err
	}
	b.disableConversationID()
	b.log.Warnf("ews farm rejected message:ConversationId; retrying without it (in_reply_to conversation fallback)")
	answer = itemEnvelope{}
	err = b.transport.callXML(ctx, findItemEnvelope(target, restriction, offset, pageSize, false), &answer)
	return answer, err
}

// FetchMIME returns one message as raw RFC822 bytes.
func (b *Backend) FetchMIME(ctx context.Context, folder, serverID string) ([]byte, error) {
	if _, err := b.folderRef(ctx, folder); err != nil {
		return nil, err
	}
	var answer getItemEnvelopeResponse
	if err := b.transport.callXML(ctx, getMIMEnvelope(serverID), &answer); err != nil {
		return nil, err
	}
	if len(answer.Response.Messages.Message) == 0 {
		return nil, errs.NotFound("message %s: empty answer", serverID)
	}
	message := answer.Response.Messages.Message[0]
	if err := responseCode(message.ResponseCode); err != nil {
		return nil, errs.NotFound("message %s: %v", serverID, err)
	}
	if len(message.Items) == 0 || message.Items[0].MimeContent.Value == "" {
		return nil, errs.NotFound("message %s has no mime content", serverID)
	}
	return decodeMIME(message.Items[0].MimeContent.Value)
}

// folderRef resolves a configured path to a folder the server knows.
func (b *Backend) folderRef(ctx context.Context, path string) (folderRef, error) {
	b.mu.Lock()
	ref, ok := b.folders[path]
	b.mu.Unlock()
	if ok {
		return ref, nil
	}
	if err := b.refreshFolders(ctx); err != nil {
		return folderRef{}, err
	}
	b.mu.Lock()
	ref, ok = b.folders[path]
	b.mu.Unlock()
	if !ok {
		return folderRef{}, errs.NotFound("folder %q is not on the server", path)
	}
	return ref, nil
}

func parseItems(answer itemEnvelope) (itemPage, error) {
	if len(answer.Response.Messages.Message) == 0 {
		return itemPage{}, errs.Unreachable("ews returned no item page")
	}
	message := answer.Response.Messages.Message[0]
	if err := responseCode(message.ResponseCode); err != nil {
		return itemPage{}, errs.Unreachable("%v", err)
	}
	root := message.RootFolder
	items := append(append(root.Items, root.CalendarItems...), append(root.TaskItems, root.ContactItems...)...)
	done := len(items) == 0 || len(items) < pageSize
	page := itemPage{items: items, done: done}
	for _, item := range items {
		if stamp := parseStamp(item.DateTimeReceived); stamp.After(page.newest) {
			page.newest = stamp
		}
	}
	return page, nil
}

// summarize maps an EWS item to the protocol-agnostic header shape.
func summarize(items []rawItem, folder string) []mailbox.Summary {
	out := make([]mailbox.Summary, 0, len(items))
	for _, item := range items {
		out = append(out, mailbox.Summary{
			ServerID:       item.ItemID.ID,
			Folder:         folder,
			Subject:        item.Subject,
			Sender:         mailboxName(item.From.Mailbox),
			Recipients:     mailboxNames(item.ToRecipients),
			Date:           parseStamp(item.DateTimeReceived),
			IsRead:         item.IsRead,
			Size:           item.Size,
			HasAttachments: item.HasAttachments,
			ConversationID: item.ConversationID,
			MessageID:      item.InternetID,
		})
	}
	return out
}

func mailboxName(address rawMailbox) string {
	if address.Name == "" {
		return address.EmailAddress
	}
	return address.Name + " <" + address.EmailAddress + ">"
}

func mailboxNames(addresses []rawMailbox) []string {
	out := make([]string, 0, len(addresses))
	for _, address := range addresses {
		out = append(out, mailboxName(address))
	}
	return out
}
