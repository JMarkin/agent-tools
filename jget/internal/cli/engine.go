package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/engine"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/warm"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// engineCmd groups the warm machine's explicit lifecycle commands. The machine is
// on by default, so these exist to inspect, prime and remove it.
func (a *app) engineCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "engine",
		Short: "Manage the warm render engine machine",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(a.engineStatusCmd(), a.engineStartCmd(), a.engineStopCmd(), a.engineReapCmd())
	return cmd
}

func (a *app) engineStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Report the warm engine machine without booting it",
		Args:  noArgs,
		RunE: a.run(func(cmd *cobra.Command, _ []string) error {
			return a.engineStatus(cmd.Context())
		}),
	}
}

func (a *app) engineStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "Boot the warm engine machine and leave it running",
		Args:  noArgs,
		RunE: a.run(func(cmd *cobra.Command, _ []string) error {
			return a.engineStart(cmd.Context())
		}),
	}
}

func (a *app) engineStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop and remove the warm engine machine",
		Args:  noArgs,
		RunE: a.run(func(cmd *cobra.Command, _ []string) error {
			return a.engineStop(cmd.Context())
		}),
	}
}

// engineReapCmd is spawned detached by jget and carries the resolved period and
// state directory, so the machine it watches obeys the flags of the run that
// created it.
func (a *app) engineReapCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "reap",
		Short:  "Enforce the idle period (internal)",
		Hidden: true,
		Args:   noArgs,
		RunE:   a.run(func(cmd *cobra.Command, _ []string) error { return a.engineReap(cmd.Context()) }),
	}
}

func (a *app) engineStatus(ctx context.Context) error {
	w, err := a.warmEngine()
	if err != nil {
		return err
	}
	rec, loadErr, healthy := w.Status(ctx)
	warn, detail := warm.Describe(rec, loadErr, warm.Config{Identity: w.Identity, Idle: w.Idle}, healthy, time.Now())
	if err := a.engineLine(rec, loadErr, healthy, detail); err != nil {
		return err
	}
	_ = warn // a warning state still exits 0: status reports, it does not judge
	return nil
}

// engineLine prints the status object or the human line.
func (a *app) engineLine(rec warm.Record, loadErr error, healthy bool, detail string) error {
	if a.cfg.Format == "md" {
		_, err := fmt.Fprintln(a.out, detail)
		return err
	}
	state := "running"
	if loadErr != nil {
		state = "stopped"
	} else if !healthy {
		state = "unresponsive"
	}
	body := map[string]any{
		"schema":   "jget.engine.v1",
		"machine":  warm.MachineName,
		"state":    state,
		"port":     rec.Port,
		"healthy":  healthy,
		"image":    rec.Image,
		"age_s":    ageSeconds(rec),
		"idle_rem": int64(idleRemaining(rec, a.cfg.EngineIdle.Duration)),
	}
	b, err := json.Marshal(body)
	if err != nil {
		return errs.Wrap(errs.Failure, err, "render the engine status")
	}
	_, err = fmt.Fprintln(a.out, string(b))
	return err
}

// ageSeconds is how long the machine has existed, zero when there is none.
func ageSeconds(rec warm.Record) int64 {
	if rec.Created.IsZero() {
		return 0
	}
	return int64(time.Since(rec.Created).Seconds())
}

// idleRemaining is the seconds left before the idle stop, zero when it is off.
func idleRemaining(rec warm.Record, idle time.Duration) time.Duration {
	left, ok := warm.Remaining(time.Now(), rec.Used, idle)
	if !ok || left < 0 {
		return 0
	}
	return left
}

func (a *app) engineStart(ctx context.Context) error {
	w, err := a.warmEngine()
	if err != nil {
		return err
	}
	// Priming is the only caller that may spend a cold pull, and it reports progress.
	w.StartBudget = engine.DefaultStartBudget
	w.Log = a.errOut
	rec, err := w.Ensure(ctx)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(a.out, "%s is warm on 127.0.0.1:%d\n", warm.MachineName, rec.Port)
	return err
}

func (a *app) engineStop(ctx context.Context) error {
	w, err := a.warmEngine()
	if err != nil {
		return err
	}
	if _, loadErr, _ := w.Status(ctx); loadErr != nil {
		_, err := fmt.Fprintln(a.out, "no engine machine")
		return err
	}
	stopCtx, cancel := context.WithTimeout(ctx, a.cfg.Timeout.Duration)
	defer cancel()
	if err := w.Stop(stopCtx); err != nil {
		if stopCtx.Err() != nil {
			return errs.New(errs.Failure, "engine is busy with a render, retry")
		}
		return err
	}
	_, err = fmt.Fprintf(a.out, "%s removed\n", warm.MachineName)
	return err
}

func (a *app) engineReap(ctx context.Context) error {
	w, err := a.warmEngine()
	if err != nil {
		// A host without smolvm has no machine to reap: log and succeed, so the
		// detached child never becomes a stream of failures.
		a.diag.Notice("info", "engine reap: %v", err)
		return nil
	}
	return w.Reap(ctx)
}
