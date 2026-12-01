package imap

import (
	"context"
	"errors"
	"strings"

	imapv2 "github.com/emersion/go-imap/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

// Folders lists the selectable mailboxes with their counters.
func (b *Backend) Folders(ctx context.Context) ([]mailbox.Folder, error) {
	b.muConn.Lock()
	defer b.muConn.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, unavailable("folders", err)
	}

	listed, err := b.client.List("", "*", nil).Collect()
	if err != nil {
		return nil, unavailable("list", err)
	}

	folders := make([]mailbox.Folder, 0, len(listed))
	for _, data := range listed {
		if notSelectable(data) {
			continue
		}
		// STATUS takes the raw server name; only the reported name is normalised.
		counters, err := b.client.Status(data.Mailbox, &imapv2.StatusOptions{
			NumMessages: true,
			NumUnseen:   true,
		}).Wait()
		if err != nil {
			return nil, folderErr(data.Mailbox, err)
		}
		folders = append(folders, folderOf(data, counters))
	}
	return folders, nil
}

// serverName canonicalises the one case-insensitive mailbox: RFC 3501 INBOX.
func serverName(folder string) string {
	if strings.EqualFold(folder, "Inbox") {
		return "INBOX"
	}
	if head, rest, nested := strings.Cut(folder, "/"); nested && strings.EqualFold(head, "Inbox") {
		return "INBOX/" + rest
	}
	return folder
}

// examine opens folder read-only: EXAMINE goes on the wire, never SELECT.
func (b *Backend) examine(folder string) (*imapv2.SelectData, error) {
	selected, err := b.client.Select(serverName(folder), &imapv2.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return nil, folderErr(folder, err)
	}
	return selected, nil
}

// notSelectable reports mailboxes a read-only client cannot examine.
func notSelectable(data *imapv2.ListData) bool {
	for _, attr := range data.Attrs {
		if attr == imapv2.MailboxAttrNoSelect || attr == imapv2.MailboxAttrNonExistent {
			return true
		}
	}
	return false
}

// folderOf maps one LIST row plus its STATUS counters onto the cache folder.
func folderOf(data *imapv2.ListData, counters *imapv2.StatusData) mailbox.Folder {
	folder := mailbox.Folder{Name: normalizeName(data.Mailbox, data.Delim)}
	if counters.NumMessages != nil {
		folder.Total = int(*counters.NumMessages)
	}
	if counters.NumUnseen != nil {
		folder.Unread = int(*counters.NumUnseen)
	}
	return folder
}

// normalizeName maps a server folder name onto the cache convention "Inbox/Sub".
func normalizeName(name string, delim rune) string {
	if delim != 0 && delim != '/' {
		name = strings.ReplaceAll(name, string(delim), "/")
	}
	head, rest, nested := strings.Cut(name, "/")
	if !strings.EqualFold(head, "Inbox") {
		return name
	}
	if !nested {
		return "Inbox"
	}
	return "Inbox/" + rest
}

// folderErr keeps a server rejection (NO) apart from a broken connection.
func folderErr(folder string, err error) error {
	var refused *imapv2.Error
	if errors.As(err, &refused) && refused.Type == imapv2.StatusResponseTypeNo {
		return errs.NotFound("folder %q: %v", folder, err)
	}
	return unavailable(folder, err)
}

// unavailable reports a command that cannot complete on this connection.
func unavailable(what string, err error) error {
	return errs.Unreachable("imap %s: %v", what, err)
}
