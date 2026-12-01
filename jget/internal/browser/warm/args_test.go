package warm

import (
	"strings"
	"testing"
	"time"
)

func TestCreateArgs(t *testing.T) {
	got := strings.Join(CreateArgs("ghcr.io/x/y@sha256:aaaa", MachineName, 41234, 8787), " ")
	want := "machine create -I ghcr.io/x/y@sha256:aaaa -n jget-engine --net -p 41234:8787"
	if got != want {
		t.Fatalf("CreateArgs = %q, want %q", got, want)
	}
}

func TestMachineVerbs(t *testing.T) {
	cases := map[string][]string{
		"machine start -n jget-engine":     StartArgs(MachineName),
		"machine stop -n jget-engine":      StopArgs(MachineName),
		"machine delete -f -n jget-engine": DeleteArgs(MachineName),
	}
	for want, args := range cases {
		if got := strings.Join(args, " "); got != want {
			t.Fatalf("argv = %q, want %q", got, want)
		}
	}
}

func TestReapArgsCarriesThePeriodAndStateDir(t *testing.T) {
	got := strings.Join(ReapArgs(90*time.Minute, "/tmp/state"), " ")
	want := "engine reap --engine-idle 1h30m0s --state-dir /tmp/state"
	if got != want {
		t.Fatalf("ReapArgs = %q, want %q", got, want)
	}
}

// TestNoHostAccessOrResolverFlags is the security clause: the machine never gets a
// mounted host path, and the guest resolver is left at the runtime default.
func TestNoHostAccessOrResolverFlags(t *testing.T) {
	banned := []string{"-v", "--volume", "--mount", "--allow-system-mounts", "--disk", "--dns", "--dns-option"}
	argvs := append(
		CreateArgs("ref", MachineName, 1, 8787),
		StartArgs(MachineName)...,
	)
	argvs = append(argvs, StopArgs(MachineName)...)
	argvs = append(argvs, DeleteArgs(MachineName)...)
	argvs = append(argvs, ReapArgs(time.Hour, "/tmp/x")...)
	for _, arg := range argvs {
		for _, b := range banned {
			if arg == b {
				t.Fatalf("argv carries %q: %v", b, argvs)
			}
		}
	}
}
