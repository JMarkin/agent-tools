package browser

import (
	"context"
	"io"
	"os/exec"
	"syscall"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/engine"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// stopGrace bounds how long a machine gets to disappear after SIGTERM.
const stopGrace = 10 * time.Second

// Launcher runs the engine machine as a child process of the artifact stub.
// The stub owns the VM lifecycle: it removes the machine when it exits, so a
// killed jget leaves nothing behind and jget never talks CDP to shut it down.
type Launcher struct {
	Artifact string
	// HostPort is the planned loopback port; zero picks a free one.
	HostPort int
	// Log receives the stub's stderr; nil discards it.
	Log io.Writer
}

// Start boots a machine and returns its CDP endpoint with the stop function.
func (l *Launcher) Start(ctx context.Context) (cdpURL string, stop func(), err error) {
	port := l.HostPort
	if port <= 0 {
		var err error
		if port, err = engine.FreePort(); err != nil {
			return "", nil, engine.Unavailable(err)
		}
	}
	args := engine.RunArgs(l.Artifact, port)
	// RunArgs keeps argv complete for tests; exec wants argv[0] separately.
	cmd := exec.Command(args[0], args[1:]...) //nolint:gosec // the artifact path comes from config
	log := l.Log
	if log == nil {
		log = io.Discard
	}
	cmd.Stderr = log
	cmd.Stdout = io.Discard
	if err = cmd.Start(); err != nil {
		return "", nil, engine.Unavailable(errs.Wrap(errs.Failure, err, "start the engine machine"))
	}

	// A canceled context must ask the stub to leave; the stub then removes the VM.
	stopSignal := context.AfterFunc(ctx, func() { _ = cmd.Process.Signal(syscall.SIGTERM) })
	stop = func() {
		stopSignal()
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(stopGrace):
			_ = cmd.Process.Kill()
			<-done
		}
	}

	cdpURL, err = engine.WaitReady(ctx, port, engine.DefaultProbeInterval, engine.HTTPGet)
	if err != nil {
		stop()
		return "", nil, engine.Unavailable(errs.Wrap(errs.Failure, err, "engine machine"))
	}
	return cdpURL, stop, nil
}
