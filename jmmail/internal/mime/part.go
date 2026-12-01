package mime

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
)

// errPartNotFound is the answer for a name the message does not carry.
var errPartNotFound = errors.New("attachment not found")

// Part returns the bytes and content type of one attachment by file name.
func Part(raw []byte, name string) (payload []byte, contentType string, err error) {
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		return nil, "", err
	}
	body, err := io.ReadAll(msg.Body)
	if err != nil {
		return nil, "", err
	}
	return findPart(msg.Header.Get("Content-Type"), body, name)
}

func findPart(contentType string, body []byte, name string) (payload []byte, kind string, err error) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, "", err
	}
	if !strings.HasPrefix(mediaType, "multipart/") {
		return nil, "", errPartNotFound
	}
	reader := multipart.NewReader(strings.NewReader(string(body)), params["boundary"])
	for {
		next, err := reader.NextPart()
		if err != nil {
			break
		}
		header := next.Header
		payload := readPart(header, next)
		if fileName(header) == name {
			return payload, mediaTypeOf(header.Get("Content-Type")), nil
		}
		if inner, innerType, err := findPart(header.Get("Content-Type"), payload, name); err == nil {
			return inner, innerType, nil
		}
	}
	return nil, "", errPartNotFound
}

func mediaTypeOf(contentType string) string {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return contentType
	}
	return mediaType
}
