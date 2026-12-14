package cli

import (
	"errors"
	"strconv"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox/ews"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox/imap"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// connectHook is connectAccount; tests replace it so no test resolves a secret
// or dials a server.
var connectHook = connectAccount

// keychainLookup is the production keyring chain; tests swap it so no test reaches a real keyring.
var keychainLookup secret.Lookup = secret.Chain

// connectAccount resolves the password and opens the backend for the account's
// protocol. An untrusted config gets only the password written in the file.
func connectAccount(acc *config.Account, vault config.VaultConfig, trusted bool, log liblog.Logger) (mailbox.Backend, error) {
	log.Infof("credential resolution started")
	log.Debugf("credential policy: trusted=%t", trusted)
	if source, err := ref.SourceOf(acc.Password); err == nil {
		log.Debugf("credential reference source=%s", source)
	}
	password, locked, err := accountPassword(acc, vault, trusted)
	if err != nil {
		log.Infof("credential resolution failed")
		return nil, err
	}
	if password == "" {
		log.Infof("credential resolution missed")
		log.Debugf("credential keyring locked=%t", locked)
		if !trusted {
			return nil, errs.Config("account %q: a config in the working directory gets no env or "+
				"keychain secret and has no password; set %s and pass --config, or put password in that file",
				acc.Name, acc.EnvPasswordName())
		}
		missing := liberrs.New(liberrs.Config, "account %q: no password in %s, keychain %q or the config file",
			acc.Name, acc.EnvPasswordName(), acc.KeychainService)
		if locked {
			return nil, missing.WithHint("unlock the keyring in your own terminal first: rbw unlock")
		}
		return nil, missing
	}
	log.Infof("credential resolution succeeded")
	return openBackend(acc, password, log)
}

// accountPassword resolves a reference the config writes, else the keyring, the
// env, then the file. A reference is what the file asks for, so it wins over the
// other sources and a miss is a failure, never an empty password. The bool
// reports a locked keyring, which the caller names instead of unlocking.
func accountPassword(acc *config.Account, vault config.VaultConfig, trusted bool) (password string, locked bool, err error) {
	options := ref.Options{
		Trusted: trusted, Keyring: keychainLookup, Vaults: vault.Into(trusted),
		// The token comes from the credential chain only: a flag would persist it in
		// shell history. VAULT_ADDR and VAULT_NAMESPACE stay unread, so a stray
		// variable cannot redirect a credential.
		Token: func() (string, error) {
			return secret.Resolve("VAULT_TOKEN", "vault", "token", vault.Token, keychainLookup)
		},
	}
	source, resolved, err := options.ExpandResolved("accounts."+acc.Name+".password", acc.Password)
	if err != nil {
		return "", false, err
	}
	if source != "" {
		return resolved, false, nil
	}
	envName, service := acc.EnvPasswordName(), acc.KeychainService
	if !trusted {
		envName, service = "", ""
	}
	password, keyringErr := secret.Resolve(envName, service, acc.Email, resolved, keychainLookup)
	errs.Register(password)
	errs.Register(acc.Password)
	return password, errors.Is(keyringErr, secret.ErrLocked), nil
}

// openBackend picks the protocol from the account, never from a default.
func openBackend(acc *config.Account, password string, log liblog.Logger) (mailbox.Backend, error) {
	switch acc.Protocol {
	case "ews":
		return ews.Open(acc, password, log)
	case "imap":
		return imap.Open(acc, password, log)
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
