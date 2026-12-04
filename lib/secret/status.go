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
)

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
	Trusted                                    bool
	Required                                   bool // drives the exit code only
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
func Status(c Credential, rbw, keychain Lookup) StatusResult {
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
