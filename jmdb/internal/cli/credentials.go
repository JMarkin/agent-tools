package cli

import (
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func lookupCredential(log liblog.Logger, alias string) (store.Conn, bool, error) {
	log.Infof("credential resolution started")
	if location, err := store.Locate(); err == nil {
		log.Debugf("credential policy: trusted=%t", location.Trusted)
	}
	conn, ok, err := store.Lookup(alias)
	logCredentialOutcome(log, ok, err)
	return conn, ok, err
}

func logCredentialOutcome(log liblog.Logger, found bool, err error) {
	switch {
	case err != nil:
		log.Infof("credential resolution failed")
	case !found:
		log.Infof("credential resolution missed")
	default:
		log.Infof("credential resolution succeeded")
	}
}
