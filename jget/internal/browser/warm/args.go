package warm

import (
	"strconv"
	"time"
)

// CreateArgs is the argv that creates the machine from its pinned image. A bare
// port pair is required: smolvm rejects an address in -p.
func CreateArgs(ref, name string, hostPort, guestPort int) []string {
	return []string{
		"machine", "create",
		"-I", ref,
		"-n", name,
		"--net",
		"-p", strconv.Itoa(hostPort) + ":" + strconv.Itoa(guestPort),
	}
}

// StartArgs starts an existing machine.
func StartArgs(name string) []string {
	return []string{"machine", "start", "-n", name}
}

// StopArgs stops the machine, flushing its disks.
func StopArgs(name string) []string {
	return []string{"machine", "stop", "-n", name}
}

// DeleteArgs removes the machine. jget always stops before it deletes, and -f is not
// optional: smolvm wants a confirmation prompt and refuses without a terminal.
func DeleteArgs(name string) []string {
	return []string{"machine", "delete", "-f", "-n", name}
}

// ReapArgs is the argv of the detached reaper: the resolved idle period and the
// state directory, so a flag given for one fetch governs the machine it spawned.
// Neither value is a secret.
func ReapArgs(idle time.Duration, stateDir string) []string {
	return []string{"engine", "reap", "--engine-idle", idle.String(), "--state-dir", stateDir}
}
