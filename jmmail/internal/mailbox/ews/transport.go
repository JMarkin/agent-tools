package ews

import (
	"context"
	"encoding/xml"
	"errors"
	"os"
	"strings"
	"time"

	ewsclient "github.com/mhewedy/ews"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

// callTimeout bounds one SOAP round trip, so a half-open socket cannot hang the CLI.
const callTimeout = 30 * time.Second

// transport is one authenticated EWS connection; a probe decides whether it works.
type transport struct {
	client  ewsClient
	timeout time.Duration // zero means callTimeout; tests shorten it
}

// ewsClient is the package's own seam, so tests can answer with fixtures.
type ewsClient interface {
	SendAndReceive(body []byte) ([]byte, error)
}

func newTransport(url, login, password, authType string, skipTLS bool) *transport {
	return &transport{client: ewsclient.NewClient(url, login, password, &ewsclient.Config{
		NTLM:    authType == "ntlm",
		SkipTLS: skipTLS,
		Dump:    os.Getenv("JMMMAIL_DEBUG") != "",
	})}
}

// probe asks for the mailbox root: cheap, read-only, and it settles the auth.
func (t *transport) probe(ctx context.Context) error {
	_, err := t.call(ctx, findFolderEnvelope("msgfolderroot", 0, 1))
	return err
}

// call sends one SOAP body under a deadline and maps failures.
func (t *transport) call(ctx context.Context, body string) ([]byte, error) {
	timeout := t.timeout
	if timeout <= 0 {
		timeout = callTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, lostContext(err, timeout)
	}
	// shortcut: a stalled send holds this goroutine until the socket dies (no ctx in the library)
	answer := make(chan soapAnswer, 1)
	go func() {
		response, err := t.client.SendAndReceive([]byte(body))
		answer <- soapAnswer{response: response, err: err}
	}()
	select {
	case <-ctx.Done():
		return nil, lostContext(ctx.Err(), timeout)
	case got := <-answer:
		if got.err != nil {
			return nil, classify(got.err)
		}
		return got.response, nil
	}
}

// soapAnswer carries one library response across the goroutine boundary.
type soapAnswer struct {
	response []byte
	err      error
}

// lostContext reports a spent context as unreachable: the mailbox never answered.
func lostContext(err error, timeout time.Duration) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errs.Unreachable("ews did not answer within %s", timeout)
	}
	return errs.Unreachable("ews call canceled: %v", err)
}

// callXML sends a body and decodes the answer into out.
func (t *transport) callXML(ctx context.Context, body string, out any) error {
	response, err := t.call(ctx, body)
	if err != nil {
		return err
	}
	if err := xml.Unmarshal(response, out); err != nil {
		return errs.Unreachable("unreadable ews response: %v", err)
	}
	return nil
}

// classify turns a library or network failure into a documented exit code.
func classify(err error) error {
	var httpErr *ewsclient.HTTPError
	if errors.As(err, &httpErr) {
		switch httpErr.StatusCode {
		case 401, 403:
			return errs.Auth("ews rejected the credentials (http %d)", httpErr.StatusCode)
		case 404:
			return errs.Config("ews endpoint not found (http 404): check ews.url")
		default:
			return errs.Unreachable("ews answered http %d", httpErr.StatusCode)
		}
	}
	var soapErr *ewsclient.SoapError
	if errors.As(err, &soapErr) {
		fault := soapErr.Fault.Faultstring
		if strings.Contains(strings.ToLower(fault), "credential") ||
			strings.Contains(strings.ToLower(fault), "access") {
			return errs.Auth("ews rejected the credentials: %s", fault)
		}
		return errs.NotFound("ews fault: %s", fault)
	}
	var unknownAuth unknownAuthError
	if errors.As(err, &unknownAuth) {
		return errs.Config("%v", err)
	}
	return errs.Unreachable("ews unreachable: %v", err)
}

// unknownAuthError is a configuration mistake, not a server answer.
type unknownAuthError struct{ value string }

func (e unknownAuthError) Error() string { return "unknown ews auth type " + e.value }
