package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/format"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

// Output formats an agent can ask for; text is the token-cheap default.
const (
	formatText  = "text"
	formatJSON  = "json"
	formatJSONL = "jsonl"
)

// Sync modes shared by every cache-backed command.
const (
	syncAuto  = "auto"
	syncNever = "never"
	syncForce = "force"
)

// app is one command's wired state: account, cache and, when needed, a backend.
type app struct {
	stdout   io.Writer
	stderr   io.Writer
	log      liblog.Logger
	account  *config.Account
	vault    config.VaultConfig
	store    *cache.Cache // nil until a sync has created the file
	backend  mailbox.Backend
	format   string
	syncMode string
	syncNote string // "done" or "skipped: unreachable ...", quoted in the json envelope
	trusted  bool   // env and keychain secrets may be attached to the file
}

// openApp loads config, opens the account cache and connects only when asked.
func openApp(cmd *cobra.Command, needBackend bool) (*app, error) {
	name, _ := cmd.Flags().GetString("account")
	formatName, _ := cmd.Flags().GetString("format")
	syncMode, _ := cmd.Flags().GetString("sync")
	location, err := locate(cmd)
	if err != nil {
		return nil, err
	}
	cfg, err := config.LoadLocation(location)
	if err != nil {
		return nil, err
	}
	acc, err := cfg.Account(name)
	if err != nil {
		return nil, err
	}
	a := &app{
		stdout:   cmd.OutOrStdout(),
		stderr:   cmd.ErrOrStderr(),
		log:      loggerOf(cmd),
		account:  acc,
		vault:    cfg.Vault,
		format:   normaliseFormat(formatName),
		syncMode: syncMode,
		trusted:  location.Trusted,
	}
	a.log.Debugf("config: %s", location.Path)
	target := endpoint(acc)
	if acc.Protocol == "ews" {
		target = liblog.URLTarget(target)
	}
	a.log.Infof("account %s (%s %s)", acc.Name, acc.Protocol, target)
	if warning := cfg.PlaintextPasswordWarning(location.Path); warning != "" {
		a.note("%s", warning)
	}
	// A missing cache is not an error here: read commands report it, sync builds it.
	if store, err := cache.Open(a.cachePath(), acc.BusyTimeout()); err == nil {
		a.store = store
		a.log.Debugf("cache: %s", a.cachePath())
	} else if !errors.Is(err, cache.ErrNotSynced) {
		return nil, err
	} else {
		a.log.Debugf("cache: %s (not synced)", a.cachePath())
	}
	if !needBackend {
		return a, nil
	}
	backend, err := a.connect()
	if err != nil {
		return nil, err
	}
	a.backend = backend
	return a, nil
}

// close releases the database; a failing close has nothing left to report to.
func (a *app) close() {
	if a.store != nil {
		_ = a.store.Close()
	}
}

// cachePath is this account's database; only a write session creates it.
func (a *app) cachePath() string { return cache.DefaultPath(a.account.Name) }

// requireStore reports the documented outcome for a read with no cache to read.
func (a *app) requireStore() error {
	if a.store == nil {
		return errs.NotFound("%s", cache.ErrNotSynced)
	}
	return nil
}

// write runs one short write session on behalf of a read command.
func (a *app) write(ctx context.Context, fn func(*cache.Writer) error) error {
	if err := a.requireStore(); err != nil {
		return err
	}
	return a.store.WithWrite(ctx, a.account.BusyTimeout(), fn)
}

// reopenRead replaces the read handle after a sync wrote through another one;
// a rebuild left the old handle pointing at a removed file.
func (a *app) reopenRead() error {
	if a.store != nil {
		_ = a.store.Close()
		a.store = nil
	}
	store, err := cache.Open(a.cachePath(), a.account.BusyTimeout())
	if err != nil {
		return err
	}
	a.store = store
	return nil
}

func (a *app) connect() (mailbox.Backend, error) {
	return connectHook(a.account, a.vault, a.trusted, a.log)
}

// locate resolves the config file, honoring --config before the environment.
func locate(cmd *cobra.Command) (libconfig.Location, error) {
	explicit, _ := cmd.Flags().GetString("config")
	return config.Locate(explicit)
}

// normaliseFormat defaults only an absent flag: validateEnumFlags rejects
// every other value before the command runs.
func normaliseFormat(name string) string {
	if name == "" {
		return formatText
	}
	return name
}

// note writes one scrubbed diagnostic line to stderr; stdout stays data only.
func (a *app) note(msgFormat string, args ...any) {
	fmt.Fprintf(a.stderr, "note: %s\n", errs.Scrub(fmt.Sprintf(msgFormat, args...)))
}

// warning writes a contract-level line (sync skipped) to stderr.
func (a *app) warning(msgFormat string, args ...any) {
	fmt.Fprintf(a.stderr, "%s\n", errs.Scrub(fmt.Sprintf(msgFormat, args...)))
}

func (a *app) print(text string) {
	_, _ = io.WriteString(a.stdout, text)
}

// printJSON writes one JSON document, newline terminated.
func (a *app) printJSON(value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	_, err = fmt.Fprintf(a.stdout, "%s\n", encoded)
	return err
}

// printJSONL writes one object per line, without an envelope.
func (a *app) printJSONL(items []map[string]any) error {
	for _, item := range items {
		encoded, err := json.Marshal(item)
		if err != nil {
			return fmt.Errorf("encode jsonl: %w", err)
		}
		if _, err := fmt.Fprintf(a.stdout, "%s\n", encoded); err != nil {
			return err
		}
	}
	return nil
}

// budget reads JMMMAIL_BUDGET: empty or -1 means unlimited.
func budget() (int, error) {
	raw := strings.TrimSpace(os.Getenv("JMMMAIL_BUDGET"))
	value, ok := textcap.ParseBudget(raw)
	if !ok {
		return 0, errs.Config("JMMMAIL_BUDGET=%q is not a byte count", raw)
	}
	return value, nil
}

// row turns a cached header into the one-line contract shape.
func row(msg cache.Message) format.Row {
	return format.Row{
		ShortID: msg.ShortID,
		Date:    msg.Date.Format(cache.DateLayout),
		Unread:  !msg.IsRead,
		Sender:  msg.Sender,
		Subject: msg.Subject,
	}
}

// fields is the shared json shape of one header.
func fields(msg cache.Message) map[string]any {
	return map[string]any{
		"id":       msg.ServerID,
		"short_id": msg.ShortID,
		"folder":   msg.Folder,
		"subject":  msg.Subject,
		"sender":   msg.Sender,
		"date":     msg.Date.Format(cache.DateLayout),
		"is_read":  msg.IsRead,
	}
}

// renderRows prints listings as text, json or jsonl and reports truncation.
func (a *app) renderRows(rows []format.Row, items []map[string]any) error {
	limit, err := budget()
	if err != nil {
		return err
	}
	switch a.format {
	case formatJSON:
		return a.printJSON(map[string]any{
			"sync": a.syncNote, "count": len(rows), "items": items,
		})
	case formatJSONL:
		return a.printJSONL(items)
	default:
		text, cut := format.Lines(rows, limit)
		if text != "" {
			a.print(text + "\n")
		}
		if cut {
			a.note("rows cut (budget)")
		}
		return nil
	}
}
