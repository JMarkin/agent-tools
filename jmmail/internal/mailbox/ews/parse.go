package ews

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

type folderEnvelope struct {
	XMLName  xml.Name `xml:"Envelope"`
	Response struct {
		Messages struct {
			Message []struct {
				ResponseCode string `xml:"ResponseCode"`
				RootFolder   struct {
					Folders          []rawFolder `xml:"Folders>Folder"`
					TotalItemsInView int         `xml:"TotalItemsInView"`
				} `xml:"RootFolder"`
			} `xml:"FindFolderResponseMessage"`
		} `xml:"ResponseMessages"`
	} `xml:"Body>FindFolderResponse"`
}

type rawFolder struct {
	FolderID struct {
		ID string `xml:"Id,attr"`
	} `xml:"FolderId"`
	ParentID struct {
		ID string `xml:"Id,attr"`
	} `xml:"ParentFolderId"`
	DisplayName string `xml:"DisplayName"`
	TotalCount  int    `xml:"TotalCount"`
	UnreadCount int    `xml:"UnreadCount"`
}

type itemEnvelope struct {
	XMLName  xml.Name `xml:"Envelope"`
	Response struct {
		Messages struct {
			Message []struct {
				ResponseCode string `xml:"ResponseCode"`
				RootFolder   struct {
					Items            []rawItem `xml:"Items>Message"`
					CalendarItems    []rawItem `xml:"Items>CalendarItem"`
					TaskItems        []rawItem `xml:"Items>Task"`
					ContactItems     []rawItem `xml:"Items>Contact"`
					TotalItemsInView int       `xml:"TotalItemsInView"`
				} `xml:"RootFolder"`
			} `xml:"FindItemResponseMessage"`
		} `xml:"ResponseMessages"`
	} `xml:"Body>FindItemResponse"`
}

type rawItem struct {
	ItemID struct {
		ID string `xml:"Id,attr"`
	} `xml:"ItemId"`
	Subject          string `xml:"Subject"`
	DateTimeReceived string `xml:"DateTimeReceived"`
	ConversationID   string `xml:"ConversationId"`
	InternetID       string `xml:"InternetMessageId"`
	IsRead           bool   `xml:"IsRead"`
	Size             int    `xml:"Size"`
	HasAttachments   bool   `xml:"HasAttachments"`
	From             struct {
		Mailbox rawMailbox `xml:"Mailbox"`
	} `xml:"From"`
	ToRecipients []rawMailbox `xml:"ToRecipients>Mailbox"`
	DisplayName  string       `xml:"DisplayName"`
	Emails       []rawEntry   `xml:"EmailAddresses>Entry"`
	Start        string       `xml:"Start"`
	End          string       `xml:"End"`
	DueDate      string       `xml:"DueDate"`
	Status       string       `xml:"Status"`
	Location     struct {
		DisplayName string `xml:"DisplayName"`
	} `xml:"Location"`
}

type rawEntry struct {
	Value string `xml:"Value"`
}

type rawMailbox struct {
	Name         string `xml:"Name"`
	EmailAddress string `xml:"EmailAddress"`
}

type personaEnvelope struct {
	XMLName  xml.Name `xml:"Envelope"`
	Response struct {
		Messages struct {
			Message []struct {
				ResponseCode string `xml:"ResponseCode"`
				People       []struct {
					DisplayName string     `xml:"DisplayName"`
					Emails      []rawEntry `xml:"EmailAddresses>Entry"`
				} `xml:"FindPeopleResult>Personas>Persona"`
			} `xml:"FindPeopleResponseMessage"`
		} `xml:"ResponseMessages"`
	} `xml:"Body>FindPeopleResponse"`
}

type getItemEnvelopeResponse struct {
	XMLName  xml.Name `xml:"Envelope"`
	Response struct {
		Messages struct {
			Message []struct {
				ResponseCode string `xml:"ResponseCode"`
				Items        []struct {
					MimeContent struct {
						Value string `xml:",chardata"`
					} `xml:"MimeContent"`
				} `xml:"Items>Message"`
			} `xml:"GetItemResponseMessage"`
		} `xml:"ResponseMessages"`
	} `xml:"Body>GetItemResponse"`
}

// refreshFolders discovers the folder tree and translates configured names.
func (b *Backend) refreshFolders(ctx context.Context) error {
	paths := make(map[string]folderRef)
	names := make(map[string]string)
	for offset := 0; offset >= 0; {
		var answer folderEnvelope
		if err := b.transport.callXML(ctx, findFolderEnvelope("msgfolderroot", offset, pageSize), &answer); err != nil {
			return err
		}
		pages, err := parseFolderPages(answer)
		if err != nil {
			return err
		}
		for _, folder := range pages.folders {
			names[folder.FolderID.ID] = folder.DisplayName
		}
		for _, folder := range pages.folders {
			paths[folderPath(folder, names)] = folderRef{ID: folder.FolderID.ID, Name: folder.DisplayName}
		}
		if pages.done {
			break
		}
		offset += len(pages.folders)
	}
	b.mu.Lock()
	b.folders = paths
	for name, id := range wellKnownFolder {
		if _, ok := b.folders[name]; !ok {
			b.folders[name] = folderRef{ID: id, Name: name, Distinguished: true}
		}
	}
	b.mu.Unlock()
	return nil
}

type folderPage struct {
	folders []rawFolder
	done    bool
}

func parseFolderPages(answer folderEnvelope) (folderPage, error) {
	if len(answer.Response.Messages.Message) == 0 {
		return folderPage{}, errs.Unreachable("ews returned no folder page")
	}
	message := answer.Response.Messages.Message[0]
	if err := responseCode(message.ResponseCode); err != nil {
		return folderPage{}, errs.Unreachable("%v", err)
	}
	root := message.RootFolder
	done := len(root.Folders) == 0 || len(root.Folders) < pageSize
	return folderPage{folders: root.Folders, done: done}, nil
}

// folderPath builds "Inbox/Sub" from the parent chain EWS reports.
func folderPath(folder rawFolder, names map[string]string) string {
	parent := names[folder.ParentID.ID]
	if parent == "" || parent == folder.DisplayName {
		return folder.DisplayName
	}
	return parent + "/" + folder.DisplayName
}

// decodeMIME unwraps the base64 payload of IncludeMimeContent.
func decodeMIME(value string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return nil, errs.Unreachable("ews mime content is not base64: %v", err)
	}
	return raw, nil
}

func parseStamp(raw string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
		if stamp, err := time.Parse(layout, raw); err == nil {
			return stamp.UTC()
		}
	}
	return time.Time{}
}
