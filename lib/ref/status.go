package ref

import "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"

// Validate checks raw credentials before inventories can mistake malformed references for literals.
func Validate(key, value string) error {
	if _, err := parse(value, key); err != nil {
		return errs.New(errs.Config, "%s: invalid source reference", key)
	}
	return nil
}

// Check reports local availability without returning a secret or contacting Vault.
func (o Options) Check(value string) (string, error) {
	parsed, err := parse(value, "credential")
	if err != nil || !parsed.isRef {
		return "", errs.New(errs.Config, "credential: invalid source reference")
	}
	r := parsed.ref
	if !o.Trusted {
		return r.source, refused(r.source, r.arg)
	}
	switch r.source {
	case SourceEnv:
		_, err = fromEnv(r.arg)
	case SourceKeyring:
		_, err = fromKeyring(o.Keyring, r.arg)
	case SourceVault:
		// Selected means locally configured; reachability would require a secret and HTTP.
		if backend, found := o.Vaults[r.backend]; !found || backend.Address == "" {
			err = errs.New(errs.Config, "vault backend is not configured")
		}
	}
	return r.source, err
}
