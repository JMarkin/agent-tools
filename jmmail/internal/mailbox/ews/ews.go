// Package ews reads mail over Exchange Web Services.
package ews

import (
	"context"
	"sync"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

// defaultAuthOrder tries NTLM before Basic; the config may override it.
var defaultAuthOrder = []string{"ntlm", "basic"}

// folderRef is one server folder: its EWS id and display name. Distinguished
// folders are addressed by the EWS id instead of a real FolderId.
type folderRef struct {
	ID            string
	Name          string
	Distinguished bool
}

// soapTransport is the seam tests answer fixtures through.
type soapTransport interface {
	call(ctx context.Context, body string) ([]byte, error)
	callXML(ctx context.Context, body string, out any) error
	probe(ctx context.Context) error
}

// Backend is the EWS implementation of mailbox.Backend plus the live queries.
type Backend struct {
	account   *config.Account
	password  string
	transport soapTransport
	login     string
	authType  string
	log       liblog.Logger

	mu      sync.Mutex
	folders map[string]folderRef
	markers map[string]mailbox.Marker
	// noConvID is sticky: a farm that rejected message:ConversationId once keeps
	// getting FindItem without it for the rest of the session.
	noConvID bool
}

// Open authenticates with the first working (login, auth) candidate.
func Open(cfg *config.Account, password string, log liblog.Logger) (mailbox.Backend, error) {
	if cfg.EWS == nil || cfg.EWS.URL == "" {
		return nil, errs.Config("account %q: ews.url is required (no default endpoint)", cfg.Name)
	}
	backend := &Backend{
		account:  cfg,
		password: password,
		log:      log,
		folders:  make(map[string]folderRef),
		markers:  make(map[string]mailbox.Marker),
	}
	if err := backend.authenticate(); err != nil {
		return nil, err
	}
	return backend, nil
}

// Auth reports the winning candidate so the caller can memoise it.
func (b *Backend) Auth() (login, authType string) { return b.login, b.authType }

// conversationID reports whether the item shape still asks for message:ConversationId.
func (b *Backend) conversationID() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.noConvID
}

// disableConversationID makes every later FindItem go out without the field.
func (b *Backend) disableConversationID() {
	b.mu.Lock()
	b.noConvID = true
	b.mu.Unlock()
}

// authenticate walks the configured logins and auth types, in order.
func (b *Backend) authenticate() error {
	errs.Register(b.password)
	order := b.account.EWS.Auth
	if len(order) == 0 {
		order = defaultAuthOrder
	}
	lastErr := errs.Auth("no usable login candidate for %s", b.account.Email)
	for _, login := range b.account.LoginCandidates() {
		for _, authType := range order {
			b.log.Debugf("ews auth: probing %s", authType)
			candidate := newTransport(b.account.EWS.URL, login, b.password, authType, b.account.EWS.TLSSkipVerify, b.log)
			// Open carries no deadline of its own; the per-call timeout still bounds the probe.
			if err := candidate.probe(context.Background()); err != nil {
				b.log.Debugf("ews auth: %s rejected: %T", authType, err)
				lastErr = err
				continue
			}
			b.transport, b.login, b.authType = candidate, login, authType
			b.log.Infof("ews auth: %s accepted", authType)
			return nil
		}
	}
	return lastErr
}

// Folders lists the server folders this account can read.
func (b *Backend) Folders(ctx context.Context) ([]mailbox.Folder, error) {
	if err := b.refreshFolders(ctx); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	names := make([]string, 0, len(b.folders))
	for name := range b.folders {
		names = append(names, name)
	}
	sortStrings(names)
	out := make([]mailbox.Folder, 0, len(names))
	for _, name := range names {
		out = append(out, mailbox.Folder{Name: name})
	}
	return out, nil
}

// Marker reports the position the last Sync reached for folder.
func (b *Backend) Marker(folder string) (mailbox.Marker, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	marker, ok := b.markers[folder]
	return marker, ok
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j-1] > values[j]; j-- {
			values[j-1], values[j] = values[j], values[j-1]
		}
	}
}
