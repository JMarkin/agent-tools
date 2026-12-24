package cli

import (
	"errors"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/safeoutput"
	"os"
	"path/filepath"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/guard"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

func (o *fetchOptions) selectionConflict(c Config) bool {
	return o.selection.Active() && (o.routeOnly || c.Offline && c.NoCache || o.rawHTML || o.diff || o.focus != "" || c.Focus != "" || o.jsonPath != "" || c.GuardBypass)
}

func (o *fetchOptions) budget(limit int) int {
	if o.selection.Active() {
		return 0
	}
	return limit
}

func (o *fetchOptions) selectBody(env *output.Envelope, action string) error {
	if env.ResolvedMode == output.ModeRaw {
		return errs.New(errs.Usage, "cannot select from raw content")
	}
	body, _, err := o.selection.Apply(env.Markdown)
	if err != nil {
		return errs.New(errs.Usage, "%s", err)
	}
	env.Markdown = body
	if !o.selection.Outline() {
		return nil
	}
	res, err := guard.Scan([]byte(body), body, action)
	if err != nil {
		return err
	}
	env.Markdown = res.Markdown
	env.Guard.Ingest = append(env.Guard.Ingest, res.Report.Ingest...)
	env.Guard.Yara = append(env.Guard.Yara, res.Report.Yara...)
	return nil
}

func (a *app) renderFetch(env output.Envelope, o *fetchOptions) error {
	if !o.selection.Active() {
		return a.render(env, o.out)
	}
	if err := o.selectBody(&env, a.cfg.GuardAction); err != nil {
		return err
	}
	if g := env.Guard; g != nil && !g.Empty() {
		a.diag.Notice("warn", "guard: ingest=%d signatures=%d", len(g.Ingest), len(g.Yara))
	}
	if a.cfg.MaxTokens > 0 && o.out == "" {
		body, cut := output.Truncate(env.Markdown, a.cfg.MaxTokens)
		env.Markdown, env.Truncated = body, env.Truncated || cut
	}
	env.Tokens = textcap.Tokens(env.Markdown)
	return a.writeEnvelope(env, o.out, true)
}

var unsafeSelection = errs.New(errs.Usage, "output must be a new file outside the archive without linked parents")

func writeSelection(dest, archive string, data []byte) error {
	dir, err := safeoutput.Parent(dest, archive)
	if errors.Is(err, safeoutput.ErrUnsafe) {
		return unsafeSelection
	}
	if err != nil {
		return errs.Wrap(errs.Failure, err, "resolve output")
	}
	defer dir.Close()
	f, err := dir.OpenFile(filepath.Base(dest), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return unsafeSelection
	}
	if err != nil {
		return errs.Wrap(errs.Failure, err, "create output")
	}

	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return errs.Wrap(errs.Failure, err, "write output")
	}
	return nil
}
