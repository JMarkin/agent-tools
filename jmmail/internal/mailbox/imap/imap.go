// Package imap reads mail over IMAP in read-only mode (EXAMINE, BODY.PEEK).
package imap

import (
	"crypto/tls"
	"errors"
	"net"
	"strconv"
	"sync"

	imapv2 "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

// TLS modes accepted by imap.tls.
const (
	tlsImplicit = "implicit"
	tlsStartTLS = "starttls"
	tlsNone     = "none"
)

// Backend is the read-only IMAP implementation of mailbox.Backend.
type Backend struct {
	client *imapclient.Client
	log    liblog.Logger

	// muConn serializes commands: one session, one folder under EXAMINE at a time.
	muConn sync.Mutex

	// muState guards the maps below, which TookFullSync and Marker read.
	muState  sync.Mutex
	fullSync map[string]bool
	markers  map[string]mailbox.Marker
}

// Open authenticates against the account's IMAP endpoint and returns a
// read-only backend.
func Open(cfg *config.Account, password string, log liblog.Logger) (mailbox.Backend, error) {
	if cfg == nil || cfg.IMAP == nil {
		return nil, errs.Config("account has no imap section")
	}
	settings := cfg.IMAP
	if settings.Host == "" || settings.Port <= 0 {
		return nil, errs.Config("imap.host and imap.port are required")
	}
	if settings.Username == "" {
		return nil, errs.Config("imap.username is required")
	}
	if password == "" {
		return nil, errs.Config("account %q: no password resolved", cfg.Name)
	}
	// Register first so scrubbing masks the secret in every later report.
	errs.Register(password)

	client, err := dial(settings, log)
	if err != nil {
		return nil, err
	}
	log.Debugf("imap login %s@%s", settings.Username, settings.Host)
	if err := client.Login(settings.Username, password).Wait(); err != nil {
		_ = client.Close()
		return nil, loginErr(settings, err)
	}
	return &Backend{
		client:   client,
		log:      log,
		fullSync: make(map[string]bool),
		markers:  make(map[string]mailbox.Marker),
	}, nil
}

// Close drops the session.
func (b *Backend) Close() error {
	b.muConn.Lock()
	defer b.muConn.Unlock()
	return b.client.Close()
}

// dial opens the socket with the account's TLS mode; no default endpoint.
func dial(settings *config.IMAP, log liblog.Logger) (*imapclient.Client, error) {
	addr := net.JoinHostPort(settings.Host, strconv.Itoa(settings.Port))
	log.Debugf("imap dial %s (%s, skip_tls_verify=%t)", addr, settings.TLS, settings.TLSSkipVerify)
	options := &imapclient.Options{TLSConfig: &tls.Config{
		ServerName: settings.Host,
		MinVersion: tls.VersionTLS12,
		// The account opts out on purpose for servers with a private CA.
		InsecureSkipVerify: settings.TLSSkipVerify, //nolint:gosec // G402: config-level opt-out
	}}

	var (
		client *imapclient.Client
		err    error
	)
	switch settings.TLS {
	case tlsImplicit:
		client, err = imapclient.DialTLS(addr, options)
	case tlsStartTLS:
		client, err = imapclient.DialStartTLS(addr, options)
	case tlsNone:
		client, err = imapclient.DialInsecure(addr, options)
	default:
		return nil, errs.Config("imap.tls: unknown mode %q", settings.TLS)
	}
	if err != nil {
		return nil, errs.Unreachable("imap %s: %v", addr, err)
	}
	return client, nil
}

// loginErr separates rejected credentials from a connection that never came up.
func loginErr(settings *config.IMAP, err error) error {
	var refused *imapv2.Error
	if errors.As(err, &refused) && refused.Type == imapv2.StatusResponseTypeNo {
		return errs.Auth("imap login %s@%s rejected: %v", settings.Username, settings.Host, err)
	}
	return errs.Unreachable("imap login %s: %v", settings.Host, err)
}
