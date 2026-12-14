package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

// stubBackend serves canned answers for methods the harness cannot call live.
type stubBackend struct {
	folders []mailbox.Folder
	mime    []byte
}

func (s *stubBackend) Folders(ctx context.Context) ([]mailbox.Folder, error) {
	return s.folders, nil
}

func (s *stubBackend) Sync(ctx context.Context, folder string, marker mailbox.Marker) ([]mailbox.Summary, error) {
	return nil, nil
}

func (s *stubBackend) FetchMIME(ctx context.Context, folder, serverID string) ([]byte, error) {
	return s.mime, nil
}

// useBackend answers every connect from memory, so no test resolves a secret
// or dials a server.
func useBackend(t *testing.T, backend mailbox.Backend) {
	t.Helper()
	previous := connectHook
	connectHook = func(*config.Account, config.VaultConfig, bool, liblog.Logger) (mailbox.Backend, error) {
		return backend, nil
	}
	t.Cleanup(func() { connectHook = previous })
}

func TestListFoldersMarksConfigured(t *testing.T) {
	var out bytes.Buffer
	a := &app{
		stdout:  &out,
		format:  formatText,
		account: &config.Account{Folders: []string{"Inbox", "Sent"}},
		backend: &stubBackend{folders: []mailbox.Folder{
			{Name: "Drafts"}, {Name: "Inbox"}, {Name: "Sent"},
		}},
	}
	if err := a.listFolders(context.Background()); err != nil {
		t.Fatalf("listFolders: %v", err)
	}
	want := "Drafts\nInbox  [configured]\nSent  [configured]\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

func TestListFoldersJSON(t *testing.T) {
	var out bytes.Buffer
	a := &app{
		stdout:  &out,
		format:  formatJSON,
		account: &config.Account{Folders: []string{"Inbox"}},
		backend: &stubBackend{folders: []mailbox.Folder{{Name: "Inbox"}, {Name: "Archive"}}},
	}
	if err := a.listFolders(context.Background()); err != nil {
		t.Fatalf("listFolders: %v", err)
	}
	for _, part := range []string{`"count":2`, `"name":"Inbox"`, `"configured":true`, `"name":"Archive"`, `"configured":false`} {
		requireContains(t, out.String(), part)
	}
}

func TestListFoldersSubcommandRegistered(t *testing.T) {
	root := newRoot(nil)
	list, _, err := root.Find([]string{"list"})
	if err != nil {
		t.Fatalf("find list: %v", err)
	}
	if _, _, err := list.Find([]string{"folders"}); err != nil {
		t.Fatalf("list folders not registered: %v", err)
	}
	if !strings.Contains(list.CommandPath(), "jmmail list") {
		t.Fatalf("command path = %q", list.CommandPath())
	}
}
