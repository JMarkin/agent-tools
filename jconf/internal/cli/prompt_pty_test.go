//go:build linux

package cli

import (
	"io"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// openPTY allocates a pseudo-terminal pair; tests skip when the host has none.
func openPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal on this host: %v", err)
	}
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		_ = master.Close()
		t.Skipf("cannot unlock /dev/ptmx: %v", err)
	}
	number, err := unix.IoctlGetUint32(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		_ = master.Close()
		t.Skipf("cannot name the pty: %v", err)
	}
	slave, err = os.OpenFile("/dev/pts/"+itoa(number), os.O_RDWR, 0)
	if err != nil {
		_ = master.Close()
		t.Skipf("cannot open the pty slave: %v", err)
	}
	t.Cleanup(func() {
		_ = slave.Close()
		_ = master.Close()
	})
	return master, slave
}

// itoa keeps fmt out of a test that only formats one number.
func itoa(value uint32) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// echoOff reports whether the terminal currently swallows typed characters.
func echoOff(t *testing.T, file *os.File) bool {
	t.Helper()
	state, err := unix.IoctlGetTermios(int(file.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatalf("read termios: %v", err)
	}
	return state.Lflag&unix.ECHO == 0
}

// waitFor polls cond until it holds or the deadline passes.
func waitFor(t *testing.T, cond func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(message)
}

// TestSecretReadIsNotEchoed covers FR-005 on a real terminal: echo is off while
// the token is typed and comes back afterwards.
func TestSecretReadIsNotEchoed(t *testing.T) {
	master, slave := openPTY(t)
	type result struct {
		token string
		err   error
	}
	done := make(chan result, 1)
	go func() {
		raw, err := term.ReadPassword(int(slave.Fd()))
		done <- result{string(raw), err}
	}()
	waitFor(t, func() bool { return echoOff(t, slave) }, "echo was not switched off for the token")
	if _, err := master.WriteString("s3cr3t\n"); err != nil {
		t.Fatalf("feed the pty: %v", err)
	}
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("ReadPassword: %v", got.err)
		}
		if got.token != "s3cr3t" {
			t.Fatalf("token = %q", got.token)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReadPassword never returned")
	}
	if echoOff(t, slave) {
		t.Fatal("echo was not restored after the hidden read")
	}
}

// TestConsoleReadsOneLine covers the visible path on a real terminal too.
func TestConsoleReadsOneLine(t *testing.T) {
	master, slave := openPTY(t)
	console := newConsole(slave, io.Discard)
	go func() {
		time.Sleep(100 * time.Millisecond)
		_, _ = master.WriteString("https://wiki.example.com\n")
	}()
	line, err := console.askLine("Confluence URL: ")
	if err != nil {
		t.Fatalf("askLine: %v", err)
	}
	if line != "https://wiki.example.com" {
		t.Fatalf("line = %q", line)
	}
}
