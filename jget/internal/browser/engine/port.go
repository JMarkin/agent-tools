package engine

import (
	"fmt"
	"net"
)

// FreePort reserves a loopback port, releases it and returns the number. The kernel
// picks it, so a busy port is never handed out (contract C3: no --auto-ports).
func FreePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("allocating a host port: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		return 0, fmt.Errorf("releasing the port probe: %w", err)
	}
	return port, nil
}
