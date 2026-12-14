package secret

import (
	"errors"
	"os"
)

// Source names one credential source in resolution order.
type Source string

// Sources in the order resolution tries them.
const (
	SourceRBW      Source = "rbw"
	SourceSecurity Source = "security"
	SourceEnv      Source = "env"
	SourceFile     Source = "file"
	// SourceVault is what a `{{vault:...}}` reference reads. It is reported, never
	// resolved here: this package imports no reference grammar.
	SourceVault Source = "vault"
)

// RefResolver names a reference's source and checks its local availability without Vault I/O.
type RefResolver func(refText string) (source string, err error)

// States a source can report; `auth status` prints them verbatim.
const (
	StateSelected      = "selected"
	StateUnavailable   = "unavailable"
	StateLocked        = "locked"
	StateNotApplicable = "not applicable (untrusted config)"
	StateNotTried      = "not tried"
)

// Credential describes one secret a tool may need, without its value.
type Credential struct {
	Name, EnvName, Service, Account, ConfigKey string
	ConfigValue                                string // answers "is there a value", never returned
	// Ref is the reference the config file writes instead of a value. When it is
	// set without preselection, it chooses that source without fallback.
	Ref string
	// Preselected reports tool-owned selection without reading another source.
	Preselected *SourceStatus
	Trusted     bool
	Required    bool // drives the exit code only
}

// SourceStatus is one source's answer for one credential.
type SourceStatus struct {
	Source Source
	Name   string // exact lookup name
	State  string
}

// StatusResult is what `auth status` renders. It holds no credential value.
type StatusResult struct {
	Credential Credential
	Sources    []SourceStatus
	Selected   Source // empty when no source answers
}

// Status reports every source in resolution order and the one that answers. It
// never reads through Chain and never unlocks a backend.
func Status(c Credential, rbw, keychain Lookup, resolve RefResolver) StatusResult {
	if c.Preselected != nil {
		source := *c.Preselected
		c.ConfigValue, c.Ref, c.Preselected = "", "", nil
		result := StatusResult{Credential: c, Sources: []SourceStatus{source}}
		if source.State == StateSelected {
			result.Selected = source.Source
		}
		return result
	}
	if c.Ref != "" {
		return referenceStatus(c, resolve)
	}
	configValue := c.ConfigValue
	candidates := []struct {
		source Source
		name   string
		find   func() (string, error)
	}{
		{SourceRBW, c.Service, func() (string, error) { return lookupValue(rbw, c.Service, c.Account) }},
		{SourceSecurity, c.Service, func() (string, error) { return lookupValue(keychain, c.Service, c.Account) }},
		{SourceEnv, c.EnvName, func() (string, error) { return os.Getenv(c.EnvName), nil }},
		{SourceFile, c.ConfigKey, func() (string, error) { return configValue, nil }},
	}

	result := StatusResult{Sources: make([]SourceStatus, 0, len(candidates))}
	for _, candidate := range candidates {
		state := StateNotTried
		switch {
		case !c.Trusted && candidate.source != SourceFile:
			state = StateNotApplicable
		case result.Selected == "":
			value, err := candidate.find()
			state = sourceState(value, err)
			if state == StateSelected {
				result.Selected = candidate.source
			}
		}
		result.Sources = append(result.Sources, SourceStatus{Source: candidate.source, Name: candidate.name, State: state})
	}
	c.ConfigValue = ""
	result.Credential = c
	return result
}

// referenceStatus reports one reference. The credential named a source, so
// there is no precedence walk and nothing to fall back to.
func referenceStatus(c Credential, resolve RefResolver) StatusResult {
	source, err := "", errNoResolver
	if resolve != nil {
		source, err = resolve(c.Ref)
	}
	state := StateSelected
	switch {
	case !c.Trusted:
		state = StateNotApplicable
	case errors.Is(err, ErrLocked):
		state = StateLocked
	case err != nil:
		state = StateUnavailable
	}
	result := StatusResult{
		Credential: Credential{Name: c.Name, Ref: c.Ref, Trusted: c.Trusted, Required: c.Required},
		Sources:    []SourceStatus{{Source: Source(source), Name: c.Ref, State: state}},
	}
	if state == StateSelected {
		result.Selected = Source(source)
	}
	return result
}

// errNoResolver stands for a credential whose reference nothing can answer, so a
// report says "unavailable" instead of resolving nothing at all.
var errNoResolver = errors.New("no reference resolver")

// sourceState turns one lookup answer into the reported state.
func sourceState(value string, err error) string {
	switch {
	case err == nil && value != "":
		return StateSelected
	case errors.Is(err, ErrLocked):
		return StateLocked
	default:
		return StateUnavailable
	}
}

// lookupValue guards the seam: no lookup or no name means the source cannot answer.
func lookupValue(l Lookup, service, account string) (string, error) {
	if l == nil || service == "" || account == "" {
		return "", errUnavailable
	}
	return l(service, account)
}
