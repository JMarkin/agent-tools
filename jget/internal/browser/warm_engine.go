package browser

import (
	"context"

	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/engine"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/warm"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// statusProbe bounds the probe a status or doctor read may spend.
const statusProbe = 300 * time.Millisecond

// Warm keeps one named machine alive between renders and attaches to it. Every
// effect is injected: smolvm, the clock, the port allocator, the HTTP probe and
// the log, so the decision paths run without a VM.
type Warm struct {
	Identity warm.Identity
	// Artifact is the resolved single-file engine image, empty when this host has
	// none; it is the offline and per-render fallback.
	Artifact    string
	Dir         string
	Idle        time.Duration
	BootBudget  time.Duration
	StartBudget time.Duration
	Now         func() time.Time
	PortAlloc   func() (int, error)
	Get         engine.Get
	Run         func(ctx context.Context, args ...string) ([]byte, error)
	Log         io.Writer
}

// recordPath is the only durable claim jget makes about the machine.
func (w Warm) recordPath() string { return filepath.Join(w.Dir, "machine.json") }

// Start is the Renderer.Launcher seam: attach to a warm machine, boot one if
// there is none, and fall back to a machine per render when both fail.
func (w Warm) Start(ctx context.Context) (cdpURL string, release func(), err error) {
	rec, lock, err := w.attach(ctx)
	if err == nil {
		return w.releaseFor(rec, lock)
	}
	if rec, lock, err = w.boot(ctx); err == nil {
		return w.releaseFor(rec, lock)
	}
	w.logf("warm engine unavailable: %v", err)
	return w.fallback(ctx, err)
}

// attach returns the record of a healthy machine while holding the shared lease.
func (w Warm) attach(ctx context.Context) (warm.Record, *warm.Lock, error) {
	lock, err := w.lockRender(ctx, false)
	if err != nil {
		return warm.Record{}, nil, err
	}
	rec, err := w.healthy(ctx)
	if err != nil {
		_ = lock.Unlock()
		return warm.Record{}, nil, err
	}
	return rec, lock, nil
}

// boot replaces whatever was there with a fresh machine, holding both leases.
func (w Warm) boot(ctx context.Context) (warm.Record, *warm.Lock, error) {
	// flock cannot upgrade a shared lease, so the attach lease is dropped first.
	lock, err := w.lockRender(ctx, true)
	if err != nil {
		return warm.Record{}, nil, err
	}
	create, err := w.lockCreate(ctx)
	if err != nil {
		_ = lock.Unlock()
		return warm.Record{}, nil, err
	}
	defer func() { _ = create.Unlock() }()

	// Another process may have booted while this one waited for the exclusive lease.
	if rec, err := w.healthy(ctx); err == nil {
		return rec, lock, nil
	}
	rec, err := w.create(ctx)
	if err != nil {
		_ = lock.Unlock()
		return warm.Record{}, nil, err
	}
	return rec, lock, nil
}

// healthy loads the record and proves the engine answers. Any error means rebuild.
func (w Warm) healthy(ctx context.Context) (warm.Record, error) {
	rec, err := warm.Load(w.recordPath())
	if err != nil {
		return warm.Record{}, err
	}
	if err := warm.Usable(rec, w.Identity); err != nil {
		return warm.Record{}, err
	}
	probe, cancel := context.WithTimeout(ctx, warm.AttachBudget)
	defer cancel()
	if !engine.Probe(probe, rec.Port, w.Get) {
		return warm.Record{}, fmt.Errorf("engine on 127.0.0.1:%d does not answer /health", rec.Port)
	}
	return rec, nil
}

// create removes the old machine and starts a new one from the pinned image.
func (w Warm) create(ctx context.Context) (warm.Record, error) {
	port, err := w.portAlloc()
	if err != nil {
		return warm.Record{}, err
	}
	w.remove(ctx)
	// The pull happens on the first start and can take minutes, so it is not the
	// readiness budget that bounds it.
	start, cancelStart := context.WithTimeout(ctx, w.startBudget())
	defer cancelStart()
	if err := w.run(start, warm.CreateArgs(w.Identity.Ref, w.Identity.Name, port, engine.GuestPort)...); err != nil {
		return warm.Record{}, fmt.Errorf("create the engine machine: %w", err)
	}
	w.logf("starting %s from %s; the first start pulls the image", w.Identity.Name, w.Identity.Ref)
	if err := w.run(start, warm.StartArgs(w.Identity.Name)...); err != nil {
		return warm.Record{}, fmt.Errorf("start the engine machine: %w", err)
	}

	boot, cancel := context.WithTimeout(ctx, w.bootBudget())
	defer cancel()
	url, err := engine.WaitReady(boot, port, engine.DefaultProbeInterval, w.Get)
	if err != nil {
		w.remove(ctx)
		return warm.Record{}, fmt.Errorf("wait for the engine machine: %w", err)
	}
	rec := warm.New(w.Identity, port, w.now())
	if err := warm.Save(w.recordPath(), rec); err != nil {
		w.remove(ctx)
		return warm.Record{}, err
	}
	w.logf("engine machine ready on %s", url)
	return rec, nil
}

// remove stops and deletes the machine, ignoring every failure: a leftover is
// deleted by the next boot, and no caller changes its behavior on it.
func (w Warm) remove(ctx context.Context) {
	_ = w.run(ctx, warm.StopArgs(w.Identity.Name)...)
	_ = w.run(ctx, warm.DeleteArgs(w.Identity.Name)...)
}

// releaseFor returns the release of one render: move the idle clock, unlock and
// keep a reaper alive. It never stops the machine.
//
//nolint:gocritic // the signature is the Renderer.Launcher contract
func (w Warm) releaseFor(rec warm.Record, lock *warm.Lock) (string, func(), error) {
	release := func() {
		touched := warm.Touch(rec, w.now())
		_ = warm.Save(w.recordPath(), touched)
		_ = lock.Unlock()
		_ = lock.Close()
		w.spawnReaper()
	}
	return rec.CDPURL(), release, nil
}

// fallback renders in a machine of its own, exactly as before this feature.
func (w Warm) fallback(ctx context.Context, warmErr error) (cdpURL string, release func(), err error) {
	if w.Artifact == "" {
		return "", nil, engine.Unavailable(errs.Wrap(errs.Failure, warmErr, "warm engine, and no artifact to fall back on"))
	}
	if err := engine.Preflight(exec.LookPath, kvmExists, runtime.GOOS); err != nil {
		return "", nil, engine.Unavailable(errs.Wrap(errs.Failure, warmErr, "warm engine, and no machine can boot"))
	}
	return (&Launcher{Artifact: w.Artifact, Log: w.Log}).Start(ctx)
}

// kvmExists reports whether this host can boot a microVM.
func kvmExists() bool {
	_, err := os.Stat("/dev/kvm")
	return err == nil
}

// Ensure starts the machine and keeps it running: `jget engine start`.
func (w Warm) Ensure(ctx context.Context) (warm.Record, error) {
	if rec, err := w.healthy(ctx); err == nil {
		return rec, nil
	}
	rec, lock, err := w.boot(ctx)
	if err != nil {
		return warm.Record{}, err
	}
	if lock != nil {
		_ = lock.Unlock()
		_ = lock.Close()
	}
	w.spawnReaper()
	return rec, nil
}

// Stop removes the machine: `jget engine stop`.
func (w Warm) Stop(ctx context.Context) error {
	lock, err := w.lockRender(ctx, true)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	w.remove(ctx)
	if err := os.Remove(w.recordPath()); err != nil && !os.IsNotExist(err) {
		return errs.Wrap(errs.Failure, err, "remove the engine record")
	}
	return nil
}

// Status reports the machine without booting, locking or waiting on a boot budget.
func (w Warm) Status(ctx context.Context) (warm.Record, error, bool) {
	rec, err := warm.Load(w.recordPath())
	if err != nil {
		return warm.Record{}, err, false
	}
	probe, cancel := context.WithTimeout(ctx, statusProbe)
	defer cancel()
	return rec, err, engine.Probe(probe, rec.Port, w.Get)
}

// Reap enforces the idle period: `jget engine reap`, spawned detached.
func (w Warm) Reap(ctx context.Context) error {
	for {
		rec, loadErr := warm.Load(w.recordPath())
		action, wait := warm.Decide(w.now(), rec, loadErr, w.Idle, w.renderFree())
		switch action {
		case warm.ActionExit:
			return nil
		case warm.ActionJanitor, warm.ActionStop:
			w.remove(ctx)
			_ = os.Remove(w.recordPath())
			return nil
		case warm.ActionSleep:
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(wait):
			}
		}
	}
}

// renderFree reports whether no render holds the shared lease right now.
func (w Warm) renderFree() bool {
	lock, err := warm.Open(filepath.Join(w.Dir, "render.lock"))
	if err != nil {
		return false
	}
	defer func() { _ = lock.Close() }()
	got, err := lock.TryExclusive()
	return err == nil && got
}

// spawnReaper starts the detached idle watcher when no other one holds the lease.
func (w Warm) spawnReaper() {
	if w.Idle == 0 {
		return
	}
	held, err := warm.Open(filepath.Join(w.Dir, "reaper.pid"))
	if err != nil {
		return
	}
	got, err := held.TryExclusive()
	if err != nil || !got {
		_ = held.Close()
		return
	}
	exe, err := os.Executable()
	if err != nil {
		_ = held.Close()
		return
	}
	log, err := w.openReaperLog()
	if err != nil {
		_ = held.Close()
		return
	}
	cmd := exec.Command(exe, warm.ReapArgs(w.Idle, filepath.Dir(w.Dir))...) //nolint:gosec // the executable is this binary
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = held.Close()
		_ = log.Close()
		return
	}
	_ = log.Close()
	_ = cmd.Process.Release()
	_ = held.Close()
}

// openReaperLog appends to reaper.log, rotating it once past a megabyte so the
// crash that matters is not the one that gets truncated.
func (w Warm) openReaperLog() (*os.File, error) {
	path := filepath.Join(w.Dir, "reaper.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		_ = os.Rename(path, path+".1")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // a path under the state dir
}

// lockRender takes the shared lease of a render, or the exclusive one of a stop.
func (w Warm) lockRender(ctx context.Context, exclusive bool) (*warm.Lock, error) {
	lock, err := warm.Open(filepath.Join(w.Dir, "render.lock"))
	if err != nil {
		return nil, err
	}
	if exclusive {
		err = lock.Exclusive(ctx)
	} else {
		err = lock.Shared(ctx)
	}
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	return lock, nil
}

// lockCreate serializes the create/start/delete sequence.
func (w Warm) lockCreate(ctx context.Context) (*warm.Lock, error) {
	lock, err := warm.Open(filepath.Join(w.Dir, "create.lock"))
	if err != nil {
		return nil, err
	}
	if err := lock.Exclusive(ctx); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return lock, nil
}

// run execs smolvm through the injected runner and reports a non-zero exit.
func (w Warm) run(ctx context.Context, args ...string) error {
	run := w.Run
	if run == nil {
		run = runSmolvm
	}
	if _, err := run(ctx, args...); err != nil {
		return errs.Wrap(errs.Failure, err, "smolvm %s", args[0])
	}
	return nil
}

// runSmolvm is the only place that starts a process for the machine's lifecycle.
func runSmolvm(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "smolvm", args...) //nolint:gosec // argv is built by the warm package
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%w: %s", err, firstLine(out))
	}
	return out, nil
}

// firstLine keeps a smolvm failure short enough for one diagnostic line.
func firstLine(b []byte) string {
	for i, c := range b {
		if c == '\n' {
			return string(b[:i])
		}
	}
	return string(b)
}

// now, portAlloc, bootBudget and logf default the injected effects.
func (w Warm) now() time.Time {
	if w.Now == nil {
		return time.Now()
	}
	return w.Now()
}

func (w Warm) portAlloc() (int, error) {
	if w.PortAlloc == nil {
		return engine.FreePort()
	}
	return w.PortAlloc()
}

func (w Warm) startBudget() time.Duration {
	if w.StartBudget > 0 {
		return w.StartBudget
	}
	return engine.DefaultBootBudget
}

func (w Warm) bootBudget() time.Duration {
	if w.BootBudget > 0 {
		return w.BootBudget
	}
	return engine.DefaultBootBudget
}

func (w Warm) logf(format string, args ...any) {
	if w.Log == nil {
		return
	}
	fmt.Fprintf(w.Log, "jget: info: "+format+"\n", args...)
}
