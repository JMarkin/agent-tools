package cli

import (
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

func (a *app) inventoryCodeHostRows(decls []codeHostDecl) ([]codeHostDecl, []secret.Credential) {
	rows := decls
	credentials := a.tokenCredentials()
	if strings.TrimSpace(a.cfg.GitHub.Token) == "" && strings.TrimSpace(a.cfg.GitHub.Host) == "" && len(rows) > 0 && rows[0].compat {
		rows, credentials = rows[1:], credentials[1:]
	}
	return rows, credentials
}

func (a *app) codeHostCredentials(cfg Config, loc libconfig.Location) ([]secret.Credential, error) {
	selected := app{cfg: cfg}
	decls, err := selected.codeHostDecls()
	if err != nil {
		return nil, err
	}
	for i := range decls {
		decls[i].trusted, decls[i].envTrusted = loc.Trusted, loc.Trusted
	}
	// Hidden implicit rows still participate in runtime ambiguity and token selection.
	rows, credentials := selected.inventoryCodeHostRows(decls)
	// An explicit scope switch must not borrow the already loaded document's authority.
	if a.cfgPath != "" && a.cfgPath == loc.Path {
		decls, err = a.codeHostDecls()
		if err != nil {
			return nil, err
		}
	}
	choice := app{diag: a.diag}
	entries, err := choice.resolveCodeHostDecls(decls)
	if err != nil {
		return nil, err
	}
	return choice.describeCodeHostSelection(rows, credentials, entries, loc.Trusted)
}

func (a *app) describeCodeHostSelection(rows []codeHostDecl, credentials []secret.Credential, entries []fetch.Entry, documentTrusted bool) ([]secret.Credential, error) {
	winners := make(map[string]fetch.Entry, len(entries))
	for _, entry := range entries {
		winners[originOf(entry.Base)] = entry
	}
	for i, row := range rows {
		entry, ok := winners[originOf(row.entry.Base)]
		if !ok {
			entry = row.entry
		}
		if entry.Kind != row.entry.Kind {
			credentials[i].Trusted = documentTrusted
			credentials[i].Preselected = &secret.SourceStatus{Source: secret.SourceFile, Name: credentials[i].ConfigKey, State: secret.StateNotTried}
			continue
		}
		trusted := documentTrusted
		if state, ok := a.hostTokens[originOf(entry.Base)]; ok {
			trusted = state.trusted
		}
		if err := selectCodeHostCredential(&credentials[i], entry, trusted); err != nil {
			return nil, err
		}
	}
	return credentials, nil
}

func selectCodeHostCredential(c *secret.Credential, entry fetch.Entry, trusted bool) error {
	c.Trusted = trusted
	if name, ok := strings.CutPrefix(entry.Source, envSource); ok {
		c.EnvName = name
		c.Preselected = &secret.SourceStatus{Source: secret.SourceEnv, Name: name, State: secret.StateSelected}
		return nil
	}
	c.ConfigValue = strings.TrimSpace(entry.Token)
	if err := ref.Validate(c.ConfigKey, c.ConfigValue); err != nil {
		return errs.New(errs.Config, "%s: invalid credential reference", c.ConfigKey)
	}
	c.Ref, _ = ref.Reference(c.ConfigValue)
	if c.Ref != "" {
		return nil
	}
	state := secret.StateUnavailable
	if c.ConfigValue != "" {
		state = secret.StateSelected
	}
	c.Preselected = &secret.SourceStatus{Source: secret.SourceFile, Name: c.ConfigKey, State: state}
	return nil
}
