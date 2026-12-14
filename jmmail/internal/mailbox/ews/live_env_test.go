//go:build live

// Live tests run only when the owner provides real credentials; the unit gate
// never compiles them. Env: JMMMAIL_TEST_EWS_URL, JMMMAIL_TEST_EWS_EMAIL,
// JMMMAIL_TEST_EWS_PASSWORD, optional JMMMAIL_TEST_EWS_DOMAIN.
package ews

import (
	"context"
	"os"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func liveAccount(t *testing.T) (*config.Account, string) {
	t.Helper()
	url := os.Getenv("JMMMAIL_TEST_EWS_URL")
	email := os.Getenv("JMMMAIL_TEST_EWS_EMAIL")
	password := os.Getenv("JMMMAIL_TEST_EWS_PASSWORD")
	if url == "" || email == "" || password == "" {
		t.Skip("JMMMAIL_TEST_EWS_* is not set")
	}
	return &config.Account{
		Name:     "live",
		Protocol: "ews",
		Email:    email,
		Folders:  []string{"Inbox"},
		EWS: &config.EWS{
			URL:    url,
			Domain: os.Getenv("JMMMAIL_TEST_EWS_DOMAIN"),
			Auth:   []string{"ntlm", "basic"},
		},
	}, password
}

func TestLiveEWSSyncAndRead(t *testing.T) {
	account, password := liveAccount(t)
	backend, err := Open(account, password, liblog.Logger{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	summaries, err := backend.Sync(ctx, "Inbox", mailbox.Marker{LastSync: time.Now().AddDate(0, 0, -3)})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(summaries) == 0 {
		t.Skip("no mail in the last three days; nothing to read")
	}
	if _, err := backend.FetchMIME(ctx, "Inbox", summaries[0].ServerID); err != nil {
		t.Fatalf("fetch mime: %v", err)
	}
}

func TestLiveEWSCalendarAndContacts(t *testing.T) {
	account, password := liveAccount(t)
	backend, err := Open(account, password, liblog.Logger{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	live, ok := backend.(interface {
		Calendar(context.Context, time.Time, time.Time) ([]Event, error)
		Contacts(context.Context, string, int) ([]Contact, error)
		Tasks(context.Context) ([]Task, error)
	})
	if !ok {
		t.Fatal("backend does not expose the live queries")
	}
	if _, err := live.Calendar(context.Background(), time.Now(), time.Now().AddDate(0, 0, 7)); err != nil {
		t.Fatalf("calendar: %v", err)
	}
	if _, err := live.Tasks(context.Background()); err != nil {
		t.Fatalf("tasks: %v", err)
	}
}
