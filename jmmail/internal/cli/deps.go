package cli

import (
	"strconv"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox/ews"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox/imap"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// connectHook is connectAccount; tests replace it so no test resolves a secret
// or dials a server.
var connectHook = connectAccount

// keychainLookup is the production keyring chain; tests swap it so no test reaches a real keyring.
var keychainLookup secret.Lookup = secret.Chain

// connectAccount resolves the password and opens the backend for the account's
// protocol. An untrusted config gets only the password written in the file.
func connectAccount(acc *config.Account, trusted bool) (mailbox.Backend, error) {
	password := accountPassword(acc, trusted)
	if password == "" {
		if !trusted {
			return nil, errs.Config("account %q: a config in the working directory gets no env or "+
				"keychain secret and has no password; set %s and pass --config, or put password in that file",
				acc.Name, acc.EnvPasswordName())
		}
		return nil, errs.Config("account %q: no password in %s, keychain %q or the config file",
			acc.Name, acc.EnvPasswordName(), acc.KeychainService)
	}
	return openBackend(acc, password)
}

// accountPassword resolves the keyring, the env, then the file. A config that
// arrived with a cloned repository must not receive the user's password.
func accountPassword(acc *config.Account, trusted bool) string {
	envName, service := acc.EnvPasswordName(), acc.KeychainService
	if !trusted {
		envName, service = "", ""
	}
	password := secret.Resolve(envName, service, acc.Email, acc.Password, keychainLookup)
	errs.Register(password)
	errs.Register(acc.Password)
	return password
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
