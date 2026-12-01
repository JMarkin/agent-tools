// Package warm holds every decision about the long-lived render engine machine:
// its record, staleness, idle math, argv, locks and status text. It starts no
// process, so the coverage gate measures decisions instead of wiring.
package warm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

const (
	// RecordVersion rises when the record shape changes; an older reaper treats a
	// newer record as stale instead of guessing.
	RecordVersion = 1
	// MachineName is the only smolvm machine jget owns (contract engine-cli).
	MachineName = "jget-engine"
	// AttachBudget bounds the health probe that decides attach vs boot.
	AttachBudget = 2 * time.Second
)

// Identity is what the running build expects the machine to be.
type Identity struct {
	Name  string
	Image string
	Ref   string
}

// Record is the local claim about the machine, enough to attach without asking
// smolvm anything.
type Record struct {
	Version int       `json:"version"`
	Name    string    `json:"machine"`
	Image   string    `json:"image"`
	Ref     string    `json:"ref"`
	Port    int       `json:"host_port"`
	Created time.Time `json:"created_at"`
	Used    time.Time `json:"last_used"`
}

// New builds the record for a freshly created machine.
func New(want Identity, port int, now time.Time) Record {
	return Record{
		Version: RecordVersion,
		Name:    want.Name,
		Image:   want.Image,
		Ref:     want.Ref,
		Port:    port,
		Created: now,
		Used:    now,
	}
}

// Load reads the record. Any error means "not usable, rebuild the machine": the
// caller never inspects the cause beyond reporting it.
func Load(path string) (Record, error) {
	b, err := os.ReadFile(path) //nolint:gosec // the path is built from the resolved state dir
	if err != nil {
		return Record{}, err
	}
	var r Record
	if err := json.Unmarshal(b, &r); err != nil {
		return Record{}, errs.Wrap(errs.Failure, err, "read the engine record")
	}
	return r, nil
}

// Save writes the record atomically: a crash leaves the old record or the new
// one, never a torn file.
func Save(path string, r Record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return errs.Wrap(errs.Failure, err, "encode the engine record")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errs.Wrap(errs.Failure, err, "create the engine state directory")
	}
	tmp, err := os.CreateTemp(dir, ".machine-*.json")
	if err != nil {
		return errs.Wrap(errs.Failure, err, "write the engine record")
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return errs.Wrap(errs.Failure, err, "write the engine record")
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return errs.Wrap(errs.Failure, err, "protect the engine record")
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return errs.Wrap(errs.Failure, err, "flush the engine record")
	}
	if err := tmp.Close(); err != nil {
		return errs.Wrap(errs.Failure, err, "close the engine record")
	}
	if err := os.Rename(name, path); err != nil {
		return errs.Wrap(errs.Failure, err, "replace the engine record")
	}
	return nil
}

// Usable reports why the record cannot be trusted, so the machine is rebuilt.
func Usable(r Record, want Identity) error {
	switch {
	case r.Version != RecordVersion:
		return errs.New(errs.Failure, "engine record version %d, want %d", r.Version, RecordVersion)
	case r.Name != want.Name:
		return errs.New(errs.Failure, "engine record names %q, want %q", r.Name, want.Name)
	case r.Image != want.Image:
		return errs.New(errs.Failure, "engine record image %s, this build expects %s", r.Image, want.Image)
	case r.Port < 1 || r.Port > 65535:
		return errs.New(errs.Failure, "engine record port %d is not a port", r.Port)
	}
	return nil
}

// Touch moves the idle clock forward and never backwards.
func Touch(r Record, now time.Time) Record {
	if now.After(r.Used) {
		r.Used = now
	}
	return r
}

// CDPURL is the endpoint chromedp attaches to inside the machine.
func (r Record) CDPURL() string {
	return "ws://127.0.0.1:" + strconv.Itoa(r.Port) + "/devtools/browser"
}
