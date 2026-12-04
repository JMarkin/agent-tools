# Contract: shared library API

**Feature**: `specs/tool-config-auth/spec.md` | **Date**: 2026-02-14

Signatures are contracts for the implementation; names may shift only inside the same package. Everything below lives in `lib/`, so no tool imports another tool's `internal/`.

## `lib/config` — additions

```go
// Scope selects a write destination.
type Scope uint8

const (
	ScopeDefault Scope = iota // whatever the tool reads today
	ScopeGlobal               // user-level config directory
	ScopeLocal                // ./<tool.Project>/<tool.File>
)

// LocateScope resolves a destination, refusing conflicts before any write.
func LocateScope(t Tool, explicit string, scope Scope) (Location, error)

// WriteAtomic replaces an existing regular file atomically, or creates one.
// A symlink destination is refused, not replaced.
func WriteAtomic(path string, body []byte) error

// document.go
func ReadDocument(path string) (map[string]any, error)   // missing file => empty map
func SetValues(doc map[string]any, assignments []string) error
func UnsetValue(doc map[string]any, key string) (bool, error)

// setup.go
type SetupField struct {
	Key, Label, RetryLabel, Default string
	Secret                          bool
	Validate                        func(string) bool
}

type SetupNotice struct {
	Message string
	Err     error
}

type SetupBuild func(answers map[string]string) ([]byte, []SetupNotice, error)

func RunSetup(out io.Writer, path string, fields []SetupField, build SetupBuild) error
```

`WriteNew` keeps its current "refuse to replace" contract and stays the publishing path for a first write. `SecretAllowed` keeps its signature and changes one behaviour: an unknown git state (no binary, `rev-parse` failure) reports not allowed.

## `lib/secret` — additions

```go
// RBW reads a password through rbw. Bounded, noninteractive.
func RBW(service, account string) (string, error)

// ErrLocked reports a backend that is present but wants unlocking. The tools
// never unlock: the caller reports it and moves on.
var ErrLocked = errors.New("keyring is locked")

// Chain is the production keyring lookup: rbw, then the macOS keychain.
var Chain Lookup = chainLookup

type Source string // "rbw", "security", "env", "file"

type Credential struct {
	Name, EnvName, Service, Account, ConfigKey string
	ConfigValue                               string // never printed
	Trusted                                   bool
	Required                                  bool // drives the exit code only
}

type SourceStatus struct {
	Source Source
	Name   string // exact lookup name
	State  string // selected | unavailable | locked | not applicable (untrusted config) | not tried
}

type StatusResult struct {
	Credential Credential
	Sources    []SourceStatus
	Selected   Source // empty when no source answers
}

func Status(c Credential, rbw, keychain Lookup) StatusResult
```

`Resolve` keeps its signature and gains one behaviour change required by spec FR-019: the keyring lookup it is given now wins over the environment variable, so the effective order becomes keyring → environment → file. An untrusted config still attaches neither. Callers keep passing a `Lookup`, and the three call sites pass `Chain`.

`Chain` classifies a failed read instead of guessing from its stderr: an empty stdout with a non-zero exit is followed by one `rbw unlocked` call (0.0 s). `unlocked` exit 1 with a lock/agent message ⇒ `ErrLocked`; exit 0, a pinentry "cannot prompt here" message, or anything else ⇒ `unavailable`. Both cases return the error upward so the caller moves to the next source; no unlock is attempted, ever. Reads run in their own process group so the deadline can kill the whole tree. `Status` uses the same classification and prints `locked`, `unavailable`, `not applicable (untrusted config)` or `not tried`.

## `lib/configcmd` — new package

```go
// Adapter binds shared commands to one tool's semantics.
type Adapter struct {
	Tool         config.Tool
	ExplicitPath func(*cobra.Command) string
	// Effective merges the loaded file with the tool's defaults and loader
	// overrides, returning entries with their origin.
	Effective func(config.Location) ([]Entry, error)
	// SecretKey reports whether a key path holds a credential and which
	// environment variable replaces it.
	SecretKey func(path string) (envName string, secret bool)
	// Credentials lists every credential the tool may need.
	Credentials func(config.Location) ([]secret.Credential, error)
	// Setup runs the tool's required-field wizard at the given destination.
	// A tool with no required fields leaves it nil and gets no `config init`.
	Setup func(cmd *cobra.Command, loc config.Location) error
}

type Entry struct {
	Key    string
	Value  any
	Origin string // "file" | "default" | "env" | "flag"
}

// Add registers `config` (with actions) and `auth status` under root.
func Add(root *cobra.Command, a Adapter)
```

Rules: `Add` never prints on its own; it writes payload through the root command's `OutOrStdout` and diagnostics through `ErrOrStderr`, and returns errors unchanged so each tool renders them with its own error type and exit code. A tool with no required fields (`jget`) leaves `Setup` nil and gets no `config init`.
