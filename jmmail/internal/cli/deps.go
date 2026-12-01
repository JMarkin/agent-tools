package cli

import (
	"strconv"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox/ews"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox/imap"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/secret"
)

// connectHook is connectAccount; tests replace it so no test resolves a secret
// or dials a server.
var connectHook = connectAccount

// connectAccount resolves the password from env, keychain or config and opens
// the backend for the account's protocol.
func connectAccount(acc *config.Account) (mailbox.Backend, error) {
	password := secret.Resolve(acc.EnvPasswordName(), acc.KeychainService,
		acc.Email, acc.Password, secret.Keychain)
	errs.Register(password)
	errs.Register(acc.Password)
	if password == "" {
		return nil, errs.Config("account %q: no password in %s, keychain %q or the config file",
			acc.Name, acc.EnvPasswordName(), acc.KeychainService)
	}
	return openBackend(acc, password)
}

// openBackend picks the protocol from the account, never from a default.
func openBackend(acc *config.Account, password string) (mailbox.Backend, error) {
	switch acc.Protocol {
	case "ews":
		return ews.Open(acc, password)
	case "imap":
		return imap.Open(acc, password)
	default:
		return nil, errs.Config("account %q: unknown protocol %q", acc.Name, acc.Protocol)
	}
}

// endpoint is the human address of the account's server, for stderr notes.
func endpoint(acc *config.Account) string {
	switch acc.Protocol {
	case "ews":
		if acc.EWS == nil {
			return ""
		}
		return acc.EWS.URL
	case "imap":
		if acc.IMAP == nil {
			return ""
		}
		return acc.IMAP.Host + ":" + strconv.Itoa(acc.IMAP.Port)
	default:
		return acc.Protocol
	}
}
