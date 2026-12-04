package secret

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// ErrLocked reports a backend that is present but wants unlocking. The tools
// never unlock: the caller reports it and moves on.
var ErrLocked = errors.New("keyring is locked")

// errUnavailable means a backend answered nothing usable; the caller tries the
// next source. It never carries backend output, which can hold a password.
var errUnavailable = errors.New("keyring backend unavailable")

// keyringTimeout bounds one backend call so a locked vault cannot stall a CLI.
const keyringTimeout = 2 * time.Second

// runKeyring is the exec seam for both backends: tests answer without a binary.
var runKeyring = execGroup

// lockMarkers are the rbw agent's own words; nothing else counts as locked.
var lockMarkers = []string{"agent is locked", "agent not running"}

// RBW reads a password through `rbw get <service> <account>`. Bounded,
// noninteractive, and it never unlocks the vault.
func RBW(service, account string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), keyringTimeout)
	defer cancel()

	stdout, _, err := runKeyring(ctx, "rbw", "get", service, account)
	value := strings.TrimRight(string(stdout), "\r\n")
	switch {
	case err == nil && value != "":
		return value, nil
	case err == nil || value != "":
		return "", errUnavailable
	}
	// The read failed silently, so only the agent itself can say it is locked.
	probeOut, probeErrOut, probeErr := runKeyring(ctx, "rbw", "unlocked")
	if probeErr != nil && mentionsLock(probeOut, probeErrOut) {
		return "", ErrLocked
	}
	return "", errUnavailable
}

// mentionsLock scans the probe output for the agent's lock messages. A pinentry
// "cannot prompt here" message is a miss, not a lock.
func mentionsLock(chunks ...[]byte) bool {
	for _, chunk := range chunks {
		message := strings.ToLower(string(chunk))
		for _, marker := range lockMarkers {
			if strings.Contains(message, marker) {
				return true
			}
		}
	}
	return false
}

// execGroup runs one subprocess in its own process group, without a terminal, so
// the deadline can kill a spawned pinentry helper instead of leaving it holding
// the user's tty.
func execGroup(ctx context.Context, name string, args ...string) (stdout, captured []byte, err error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed binary and argv from this package
	cmd.Stdin = nil
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	setProcessGroup(cmd)
	cmd.Cancel = func() error { return killProcessGroup(cmd.Process.Pid) }
	cmd.WaitDelay = 500 * time.Millisecond

	stdout, err = cmd.Output()
	return stdout, stderr.Bytes(), err
}
