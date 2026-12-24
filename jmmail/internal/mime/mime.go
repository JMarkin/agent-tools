// Package mime turns RFC822 bytes into the header, body text and attachment list
// that both backends hand to the cache.
package mime

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/convert"
)

// Attachment is one part's metadata; the bytes stay in the cached MIME.
type Attachment struct {
	FileName    string
	ContentType string
	Size        int
}

// Message is a parsed mail message.
type Message struct {
	ServerID    string
	Subject     string
	Sender      string
	Recipients  []string
	Date        time.Time
	BodyText    string
	Converted   bool
	Attachments []Attachment
	Size        int
}

// Parse reads an RFC822 message. serverID comes from the backend, not from the message.
func Parse(serverID string, raw []byte) (*Message, error) {
	return htmlRenderer(convert.HTMLToText).parse(serverID, raw)
}

func ParseHeadings(serverID string, raw []byte) (*Message, error) {
	return htmlRenderer(convert.HTMLWithHeadings).parse(serverID, raw)
}

type htmlRenderer func(string) string

func (render htmlRenderer) parse(serverID string, raw []byte) (*Message, error) {
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(msg.Body)
	if err != nil {
		return nil, err
	}
	body = decodeTransferEncoding(msg.Header.Get("Content-Transfer-Encoding"), body)
	out := &Message{
		ServerID: serverID,
		Subject:  decodeHeader(msg.Header.Get("Subject")),
		Sender:   formatAddress(msg.Header.Get("From")),
		Size:     len(raw),
	}
	out.Recipients = splitAddresses(msg.Header.Get("To"))
	if stamp, err := msg.Header.Date(); err == nil {
		out.Date = stamp
	}
	contentType := msg.Header.Get("Content-Type")
	out.BodyText, out.Converted, out.Attachments = render.extract(
		contentType, msg.Header.Get("Content-Disposition"), body)
	return out, nil
}

// extract walks a body, returning text, whether HTML was converted, and attachments.
func (render htmlRenderer) extract(contentType, disposition string, body []byte) (text string, converted bool, files []Attachment) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return string(body), false, nil
	}
	// Disposition decides before media type: a disposed multipart is an attachment too.
	if isAttachment(disposition) {
		return "", false, []Attachment{{ContentType: mediaType, Size: len(body)}}
	}
	if strings.HasPrefix(mediaType, "multipart/") {
		return render.extractMultipart(params["boundary"], body)
	}
	return render.part(mediaType, body)
}

func isAttachment(disposition string) bool {
	kind, _, err := mime.ParseMediaType(disposition)
	return err == nil && strings.EqualFold(kind, "attachment")
}

func (render htmlRenderer) extractMultipart(boundary string, body []byte) (text string, converted bool, files []Attachment) {
	reader := multipart.NewReader(strings.NewReader(string(body)), boundary)
	for {
		next, err := reader.NextPart()
		if err != nil {
			break
		}
		header := next.Header
		partText, partConverted, partFiles := render.extractWithName(
			header.Get("Content-Type"), header.Get("Content-Disposition"),
			readPart(header, next), fileName(header))
		files = append(files, partFiles...)
		if partText != "" && !converted {
			text, converted = partText, partConverted
		}
	}
	return text, converted, files
}

func (render htmlRenderer) extractWithName(contentType, disposition string, body []byte, name string) (text string, converted bool, files []Attachment) {
	text, converted, files = render.extract(contentType, disposition, body)
	if len(files) > 0 {
		files[0].FileName = name
	}
	return text, converted, files
}

// fileName reads the file name a part declares, never inventing one.
func fileName(header textproto.MIMEHeader) string {
	if disposition, params, err := mime.ParseMediaType(header.Get("Content-Disposition")); err == nil &&
		disposition == "attachment" {
		if params["filename"] != "" {
			return decodeHeader(params["filename"])
		}
	}
	if _, params, err := mime.ParseMediaType(header.Get("Content-Type")); err == nil {
		return decodeHeader(params["name"])
	}
	return ""
}

func readPart(header textproto.MIMEHeader, part io.Reader) []byte {
	data, err := io.ReadAll(part)
	if err != nil {
		return nil
	}
	return decodeTransferEncoding(header.Get("Content-Transfer-Encoding"), data)
}

// decodeTransferEncoding unwraps base64 and quoted-printable parts; any other
// encoding, or a payload the decoder rejects, stays raw.
func decodeTransferEncoding(encoding string, data []byte) []byte {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(data)), ""))
		if err != nil {
			return data
		}
		return decoded
	case "quoted-printable":
		decoded, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(data)))
		if err != nil {
			return data
		}
		return decoded
	default:
		return data
	}
}

func (render htmlRenderer) part(mediaType string, body []byte) (text string, converted bool, files []Attachment) {
	switch {
	case mediaType == "text/html":
		return render(string(body)), true, nil
	case strings.HasPrefix(mediaType, "text/"):
		return string(body), false, nil
	default:
		return "", false, []Attachment{{ContentType: mediaType, Size: len(body)}}
	}
}

func decodeHeader(value string) string {
	decoded, err := new(mime.WordDecoder).DecodeHeader(value)
	if err != nil {
		return value
	}
	return decoded
}

func formatAddress(value string) string {
	if value == "" {
		return ""
	}
	addr, err := mail.ParseAddress(value)
	if err != nil {
		return value
	}
	if addr.Name == "" {
		return addr.Address
	}
	return addr.Name + " <" + addr.Address + ">"
}

func splitAddresses(value string) []string {
	if value == "" {
		return nil
	}
	parsed, err := mail.ParseAddressList(value)
	if err != nil {
		return []string{value}
	}
	out := make([]string, 0, len(parsed))
	for _, addr := range parsed {
		out = append(out, formatAddress(addr.String()))
	}
	return out
}
