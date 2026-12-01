package engine

import (
	"fmt"
	"net"
	"testing"
)

func bind(t *testing.T, port int) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("bind 127.0.0.1:%d: %v", port, err)
	}
	return l
}

func TestFreePort(t *testing.T) {
	t.Parallel()
	port, err := FreePort()
	if err != nil {
		t.Fatalf("FreePort: %v", err)
	}
	if port <= 0 || port > 65535 {
		t.Fatalf("FreePort() = %d, want a real port", port)
	}
	l := bind(t, port)
	if err := l.Close(); err != nil {
		t.Fatalf("close the verification listener: %v", err)
	}
}

func TestFreePortAvoidsTakenPort(t *testing.T) {
	t.Parallel()
	taken := bind(t, 0)
	defer func() { _ = taken.Close() }()
	takenPort := taken.Addr().(*net.TCPAddr).Port

	for range 8 {
		port, err := FreePort()
		if err != nil {
			t.Fatalf("FreePort: %v", err)
		}
		if port == takenPort {
			t.Fatalf("FreePort() handed back the taken port %d", takenPort)
		}
	}
}
