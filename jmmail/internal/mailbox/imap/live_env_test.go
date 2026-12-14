//go:build live

// Live tests run only when the owner provides real credentials; the unit gate
// never compiles them. Env: JMMMAIL_TEST_IMAP_HOST, JMMMAIL_TEST_IMAP_PORT,
// JMMMAIL_TEST_IMAP_TLS, JMMMAIL_TEST_IMAP_USER, JMMMAIL_TEST_IMAP_PASSWORD.
package imap

import (
	"os"
	"strconv"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func liveAccount(t *testing.T) (*config.Account, string) {
	t.Helper()
	host := os.Getenv("JMMMAIL_TEST_IMAP_HOST")
	user := os.Getenv("JMMMAIL_TEST_IMAP_USER")
	password := os.Getenv("JMMMAIL_TEST_IMAP_PASSWORD")
	if host == "" || user == "" || password == "" {
		t.Skip("JMMMAIL_TEST_IMAP_* is not set")
	}
	port := 993
	if raw := os.Getenv("JMMMAIL_TEST_IMAP_PORT"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			t.Fatalf("JMMMAIL_TEST_IMAP_PORT: %v", err)
		}
		port = parsed
	}
	tlsMode := os.Getenv("JMMMAIL_TEST_IMAP_TLS")
	if tlsMode == "" {
		tlsMode = "implicit"
	}
	return &config.Account{
		Name:     "live",
		Protocol: "imap",
		Email:    user,
		Folders:  []string{"Inbox"},
		IMAP:     &config.IMAP{Host: host, Port: port, TLS: tlsMode, Username: user},
	}, password
}

func TestLiveIMAPFoldersAndSync(t *testing.T) {
	account, password := liveAccount(t)
	backend, err := Open(account, password, liblog.Logger{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	folders, err := backend.Folders(t.Context())
	if err != nil {
		t.Fatalf("folders: %v", err)
	}
	if len(folders) == 0 {
		t.Fatal("no folder listed")
	}
	summaries, err := backend.Sync(t.Context(), "Inbox", mailbox.Marker{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(summaries) == 0 {
		t.Skip("inbox is empty; nothing to read")
	}
	if _, err := backend.FetchMIME(t.Context(), "Inbox", summaries[0].ServerID); err != nil {
		t.Fatalf("fetch mime: %v", err)
	}
}
