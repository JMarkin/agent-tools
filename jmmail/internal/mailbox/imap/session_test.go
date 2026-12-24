package imap

import (
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	imapv2 "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

// recorder is a TCP proxy that records everything the client sends, so the
// read-only guard can be asserted on the real wire.
type recorder struct {
	mu    sync.Mutex
	lines []string
}

func (r *recorder) add(p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, string(p))
}

func (r *recorder) wire() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.lines, "")
}

// memServer is one in-memory IMAP endpoint behind a recording proxy.
type memServer struct {
	addr     string
	recorder *recorder
	user     *imapmemserver.User
	server   *imapserver.Server
}

func newMemServer(t *testing.T) *memServer {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("user@example.com", "pa55word")
	mem.AddUser(user)

	server := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		InsecureAuth: true, // the proxy is plain TCP; TLS modes have their own test
		Caps: imapv2.CapSet{
			imapv2.CapIMAP4rev1: {},
			imapv2.CapCondStore: {},
		},
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	proxyListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("proxy listen: %v", err)
	}
	record := &recorder{}
	go func() {
		for {
			client, err := proxyListener.Accept()
			if err != nil {
				return
			}
			upstream, err := net.Dial("tcp", listener.Addr().String())
			if err != nil {
				_ = client.Close()
				return
			}
			go proxy(upstream, client, record) // record what the client sends
			go proxy(client, upstream, nil)
		}
	}()
	t.Cleanup(func() { _ = proxyListener.Close() })

	return &memServer{addr: proxyListener.Addr().String(), recorder: record, user: user, server: server}
}

func proxy(dst, src net.Conn, record *recorder) {
	buf := make([]byte, 4096)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if record != nil {
				record.add(buf[:n])
			}
			if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
				break
			}
		}
		if err != nil {
			break
		}
	}
	_ = dst.Close()
	_ = src.Close()
}

// account points the client at the proxy with TLS off and the shared password.
func (s *memServer) account(t *testing.T) *config.Account {
	t.Helper()
	host, port, err := net.SplitHostPort(s.addr)
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	portNumber := parsePort(port)
	return &config.Account{
		Name:     "work",
		Protocol: "imap",
		Email:    "user@example.com",
		IMAP: &config.IMAP{
			Host: host, Port: portNumber, TLS: tlsNone,
			Username: "user@example.com",
		},
	}
}

func (s *memServer) seed(t *testing.T, folder, body string, flags ...imapv2.Flag) {
	t.Helper()
	// INBOX is canonical on the server; the client addresses it as "Inbox".
	folder = serverName(folder)
	if err := s.user.Create(folder, nil); err != nil && !strings.Contains(err.Error(), "exists") {
		t.Fatalf("create mailbox: %v", err)
	}
	raw := "From: Ivan <ip@example.com>\r\nTo: me@example.com\r\n" +
		"Subject: тема\r\nDate: Thu, 12 Nov 2026 09:14:00 +0000\r\n\r\n" + body
	_, err := s.user.Append(folder, strings.NewReader(raw), &imapv2.AppendOptions{Flags: flags})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
}

// wireCommands keeps only the client command lines: "T3 EXAMINE "INBOX"".
func wireCommands(wire string) []string {
	lines := strings.Split(wire, "\r\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.HasPrefix(fields[0], "T") {
			out = append(out, fields[1])
		}
	}
	return out
}

// clientLines keeps the raw turned commands, arguments included.
func clientLines(wire string) []string {
	lines := strings.Split(wire, "\r\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "T") && strings.Contains(line, " ") {
			out = append(out, line)
		}
	}
	return out
}

func containsCommand(commands []string, want string) bool {
	for _, command := range commands {
		if command == want {
			return true
		}
	}
	return false
}

func parsePort(raw string) int {
	port := 0
	for _, digit := range raw {
		port = port*10 + int(digit-'0')
	}
	return port
}

func (s *memServer) connect(t *testing.T) *Backend {
	t.Helper()
	backend, err := Open(s.account(t), "pa55word", liblog.Logger{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = backend.(*Backend).Close() })
	return backend.(*Backend)
}

func TestSessionUsesExamineAndNeverWrites(t *testing.T) {
	server := newMemServer(t)
	server.seed(t, "Inbox", "тело")
	backend := server.connect(t)

	if _, err := backend.Folders(t.Context()); err != nil {
		t.Fatalf("folders: %v", err)
	}
	if _, err := backend.Sync(t.Context(), "Inbox", mailbox.Marker{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, err := backend.FetchMIME(t.Context(), "Inbox", "1"); err != nil {
		t.Fatalf("fetch: %v", err)
	}

	wire := server.recorder.wire()
	commands := wireCommands(wire)
	if !containsCommand(commands, "EXAMINE") {
		t.Fatalf("no EXAMINE on the wire:\n%s", wire)
	}
	for _, forbidden := range []string{"SELECT", "STORE", "APPEND", "EXPUNGE"} {
		if containsCommand(commands, forbidden) {
			t.Fatalf("%s reached the server:\n%s", forbidden, wire)
		}
	}
	for _, line := range clientLines(wire) {
		if strings.Contains(line, "BODY[]") {
			t.Fatalf("a body fetch without PEEK set \\Seen: %s", line)
		}
	}
	if !strings.Contains(strings.Join(clientLines(wire), "\n"), "BODY.PEEK[]") {
		t.Fatalf("the body fetch must use BODY.PEEK[]:\n%s", wire)
	}
}

func TestFoldersReportCounters(t *testing.T) {
	server := newMemServer(t)
	server.seed(t, "Inbox", "одно")
	server.seed(t, "Inbox", "два", imapv2.FlagSeen)
	server.seed(t, "Inbox/Reports", "три")
	backend := server.connect(t)

	folders, err := backend.Folders(t.Context())
	if err != nil {
		t.Fatalf("folders: %v", err)
	}
	byName := make(map[string]mailbox.Folder, len(folders))
	for _, folder := range folders {
		byName[folder.Name] = folder
	}
	inbox, ok := byName["Inbox"]
	if !ok {
		t.Fatalf("no Inbox in %+v", folders)
	}
	if inbox.Total != 2 || inbox.Unread != 1 {
		t.Fatalf("inbox counters = %+v", inbox)
	}
	if _, ok := byName["Inbox/Reports"]; !ok {
		t.Fatalf("nested folder missing: %+v", folders)
	}
}

func TestSyncReadsHeadersAndReportsMarker(t *testing.T) {
	server := newMemServer(t)
	server.seed(t, "Inbox", "тело")
	backend := server.connect(t)

	summaries, err := backend.Sync(t.Context(), "Inbox", mailbox.Marker{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("summaries = %d", len(summaries))
	}
	got := summaries[0]
	if got.ServerID != "1" || got.Subject != "тема" {
		t.Fatalf("summary = %+v", got)
	}
	if !strings.Contains(got.Sender, "ip@example.com") {
		t.Fatalf("sender = %q", got.Sender)
	}
	if !backend.TookFullSync("Inbox") {
		t.Fatal("a first pass must report a full sync")
	}
	var reporter mailbox.MarkerReporter = backend
	marker, ok := reporter.Marker("Inbox")
	if !ok {
		t.Fatal("missing marker")
	}
	if _, err := backend.FetchMIMEAt(t.Context(), "Inbox", "1", marker.UIDValidity+1); errs.Code(err) != errs.CodeNotFound {
		t.Fatal(err)
	}
	if _, err := backend.FetchMIMEAt(t.Context(), "Inbox", "1", marker.UIDValidity); err != nil {
		t.Fatal(err)
	}
	if marker.UIDValidity == 0 || marker.UIDNext == 0 {
		t.Fatalf("marker = %+v", marker)
	}
}

func TestSyncAfterUIDValidityChangeIsFull(t *testing.T) {
	server := newMemServer(t)
	server.seed(t, "Inbox", "тело")
	backend := server.connect(t)
	if _, err := backend.Sync(t.Context(), "Inbox", mailbox.Marker{}); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	stale := mailbox.Marker{UIDValidity: 999, UIDNext: 5, LastSync: time.Now()}
	if _, err := backend.Sync(t.Context(), "Inbox", stale); err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if !backend.TookFullSync("Inbox") {
		t.Fatal("a UIDVALIDITY change must force a full pass")
	}
}

func TestFetchMIMEReturnsRawMessage(t *testing.T) {
	server := newMemServer(t)
	server.seed(t, "Inbox", "тело")
	backend := server.connect(t)

	raw, err := backend.FetchMIME(t.Context(), "Inbox", "1")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !strings.Contains(string(raw), "тело") {
		t.Fatalf("raw = %q", raw)
	}
}

func TestFetchMIMERejectsBadIDs(t *testing.T) {
	server := newMemServer(t)
	server.seed(t, "Inbox", "тело")
	backend := server.connect(t)

	if _, err := backend.FetchMIME(t.Context(), "Inbox", "not-a-uid"); errs.Code(err) != errs.CodeNotFound {
		t.Fatalf("code = %d", errs.Code(err))
	}
	if _, err := backend.FetchMIME(t.Context(), "Inbox", "99"); errs.Code(err) != errs.CodeNotFound {
		t.Fatalf("missing uid code = %d", errs.Code(err))
	}
}

// A spent ctx must reach exit 13 on both backends: the CLI contract is protocol-independent.
func TestSpentContextMapsToUnreachable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Nil client: a command would panic, so a clean run proves nothing was sent.
	backend := &Backend{}
	cases := []struct {
		name string
		call func() error
	}{
		{"folders", func() error { _, err := backend.Folders(ctx); return err }},
		{"sync", func() error { _, err := backend.Sync(ctx, "Inbox", mailbox.Marker{}); return err }},
		{"fetch mime", func() error { _, err := backend.FetchMIME(ctx, "Inbox", "1"); return err }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if err == nil {
				t.Fatalf("%s on a spent ctx returned no error", tc.name)
			}
			if code := errs.Code(err); code != errs.CodeUnreachable {
				t.Fatalf("%s code = %d, want %d (%v)", tc.name, code, errs.CodeUnreachable, err)
			}
			if !strings.Contains(err.Error(), "context canceled") {
				t.Fatalf("%s lost the cause: %v", tc.name, err)
			}
		})
	}
}

func TestOpenSeparatesAuthFromUnreachable(t *testing.T) {
	server := newMemServer(t)
	account := server.account(t)

	if _, err := Open(account, "wrong", liblog.Logger{}); errs.Code(err) != errs.CodeAuth {
		t.Fatalf("wrong password code = %d (%v)", errs.Code(err), err)
	}
	if _, err := Open(&config.Account{Name: "x"}, "pa55word", liblog.Logger{}); errs.Code(err) != errs.CodeConfig {
		t.Fatalf("missing imap section code = %d", errs.Code(err))
	}
	account.IMAP.TLS = "carrier-pigeon"
	if _, err := Open(account, "pa55word", liblog.Logger{}); errs.Code(err) != errs.CodeConfig {
		t.Fatalf("unknown tls mode code = %d", errs.Code(err))
	}
}

// unusedReader keeps io imported for the helper signature above.
var _ = io.Discard
var _ = context.Background
