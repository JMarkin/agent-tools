package cli

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// configAdapter binds the shared `config` commands to the accounts file. jmmail
// overrides no setting from the environment or a flag, so an entry is either from
// the file or a loader default.
func configAdapter() configcmd.Adapter {
	return configcmd.Adapter{
		Tool: config.Tool,
		ExplicitPath: func(cmd *cobra.Command) string {
			path, _ := cmd.Root().PersistentFlags().GetString("config")
			return path
		},
		Effective:   effectiveEntries,
		SecretKey:   passwordKey,
		Credentials: accountCredentials,
		Setup:       initCommand,
	}
}

// effectiveEntries loads the file the way a run does, defaults included, and
// flattens the result into entries carrying their origin.
func effectiveEntries(loc libconfig.Location) ([]configcmd.Entry, error) {
	doc, err := libconfig.ReadDocument(loc.Path)
	if err != nil {
		return nil, err
	}
	cfg := &config.Config{}
	if !loc.Missing {
		if cfg, err = config.Load(loc.Path); err != nil {
			return nil, err
		}
	}
	tree, err := document(cfg)
	if err != nil {
		return nil, err
	}
	return entries(tree, doc), nil
}

// document renders the effective config in the shape the file has, so the same
// flattening serves the values and the document.
func document(cfg *config.Config) (map[string]any, error) {
	body, err := toml.Marshal(cfg)
	if err != nil {
		return nil, errs.Config("render config: %v", err)
	}
	tree := map[string]any{}
	if err := toml.Unmarshal(body, &tree); err != nil {
		return nil, errs.Config("render config: %v", err)
	}
	return tree, nil
}

// entries flattens the tree, then appends the document keys jmmail does not know:
// a write keeps them, so a show that hides them would misreport the file.
func entries(tree, doc map[string]any) []configcmd.Entry {
	flat := leaves("", tree, any(doc))
	if len(doc) == 0 {
		return flat
	}
	known := make(map[string]struct{}, len(flat))
	for _, entry := range flat {
		known[entry.Key] = struct{}{}
	}
	for _, entry := range leaves("", any(doc), any(doc)) {
		if _, ok := known[entry.Key]; !ok {
			flat = append(flat, entry)
		}
	}
	return flat
}

// leaves flattens node into dotted keys, naming array items [n] so a printed key
// is one `config set` accepts. A leaf the document holds is from the file; the
// rest come from the loader's defaults.
func leaves(key string, node, file any) []configcmd.Entry {
	switch typed := node.(type) {
	case map[string]any:
		if len(typed) == 0 {
			return []configcmd.Entry{{Key: key, Value: typed, Origin: originOf(file)}}
		}
		out := make([]configcmd.Entry, 0, len(typed))
		for name, child := range typed {
			out = append(out, leaves(join(key, name), child, table(file, name))...)
		}
		return out
	case []any:
		if len(typed) == 0 {
			return []configcmd.Entry{{Key: key, Value: typed, Origin: originOf(file)}}
		}
		out := make([]configcmd.Entry, 0, len(typed))
		for i, item := range typed {
			out = append(out, leaves(key+"["+strconv.Itoa(i)+"]", item, element(file, i))...)
		}
		return out
	}
	return []configcmd.Entry{{Key: key, Value: node, Origin: originOf(file)}}
}

// originOf labels a leaf the document holds as a file value, everything else as
// a default the loader supplied.
func originOf(file any) string {
	if file == nil {
		return "default"
	}
	return "file"
}

// table returns the document subtree under name, nil when it is absent.
func table(file any, name string) any {
	values, ok := file.(map[string]any)
	if !ok {
		return nil
	}
	return values[name]
}

// element returns the document subtree of one array item, nil when it is absent.
func element(file any, i int) any {
	items, ok := file.([]any)
	if !ok || i < 0 || i >= len(items) {
		return nil
	}
	return items[i]
}

// join appends a table or array name to a dotted key.
func join(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

// accountCredentials lists one password per configured account. A run needs its
// mailbox password, so every account's credential is required.
func accountCredentials(loc libconfig.Location) ([]secret.Credential, error) {
	if loc.Missing {
		return nil, nil
	}
	cfg, err := config.Load(loc.Path)
	if err != nil {
		return nil, err
	}
	names := slices.Sorted(maps.Keys(cfg.Accounts))
	creds := make([]secret.Credential, 0, len(names))
	for _, name := range names {
		account := cfg.Accounts[name]
		key := "accounts." + name + ".password"
		if err := ref.Validate(key, account.Password); err != nil {
			return nil, err
		}
		reference, _ := ref.Reference(account.Password)
		creds = append(creds, secret.Credential{
			Name:        key,
			EnvName:     account.EnvPasswordName(),
			Service:     account.KeychainService,
			Account:     account.Email,
			ConfigKey:   key,
			ConfigValue: account.Password,
			Ref:         reference,
			Trusted:     loc.Trusted,
			Required:    true,
		})
	}
	return creds, nil
}

// initFields are the answers jmmail cannot default: every other field keeps the
// loader default.
var initFields = []libconfig.SetupField{
	{Key: fieldAccount, Label: "Account name: ", RetryLabel: "Account name (letters, digits, - and _): ", Validate: validAccountName},
	{Key: fieldProtocol, Label: "Protocol (ews or imap): ", RetryLabel: "Protocol (ews or imap): ", Validate: validProtocol},
	{Key: fieldEmail, Label: "E-mail: ", RetryLabel: "E-mail (user@host): ", Validate: validEmail},
	{Key: fieldEndpoint, Label: "Endpoint (EWS URL for ews, IMAP host for imap): "},
	{Key: fieldPassword, Label: "Password: ", Secret: true},
}

// Field keys the wizard answers under.
const (
	fieldAccount  = "account"
	fieldProtocol = "protocol"
	fieldEmail    = "email"
	fieldEndpoint = "endpoint"
	fieldPassword = "password"
)

// initCommand writes the first account, asking only for what has no default.
func initCommand(cmd *cobra.Command, loc libconfig.Location) error {
	return libconfig.RunSetup(cmd.ErrOrStderr(), loc.Path, initFields, buildInit)
}

// buildInit renders the answers through the tool's own types, so the file reads
// back through the same loader and its defaults.
func buildInit(answers map[string]string) ([]byte, []libconfig.SetupNotice, error) {
	name := answers[fieldAccount]
	account := &config.Account{
		Name:     name, // toml:"-": only the environment variable name needs it
		Protocol: strings.ToLower(answers[fieldProtocol]),
		Email:    answers[fieldEmail],
		Password: answers[fieldPassword],
	}
	switch account.Protocol {
	case "ews":
		account.EWS = &config.EWS{URL: answers[fieldEndpoint]}
	case "imap":
		account.IMAP = &config.IMAP{Host: answers[fieldEndpoint]}
	}
	// default_account is what a run without --account resolves, so the first
	// account has to be it.
	cfg := &config.Config{DefaultAccount: name, Accounts: map[string]*config.Account{name: account}}
	body, err := renderInit(cfg)
	if err != nil {
		return nil, nil, err
	}
	return body, []libconfig.SetupNotice{plaintextNotice(account)}, nil
}

// renderInit marshals the answers and drops the zero leaves, so every field the
// wizard did not ask about keeps the loader default instead of a written zero.
func renderInit(cfg *config.Config) ([]byte, error) {
	body, err := toml.Marshal(cfg)
	if err != nil {
		return nil, errs.Config("render config: %v", err)
	}
	tree := map[string]any{}
	if err := toml.Unmarshal(body, &tree); err != nil {
		return nil, errs.Config("render config: %v", err)
	}
	body, err = toml.Marshal(pruneZero(tree))
	if err != nil {
		return nil, errs.Config("render config: %v", err)
	}
	return body, nil
}

// pruneZero removes the leaves and empty tables the loader would replace with a
// default anyway.
func pruneZero(node any) any {
	switch typed := node.(type) {
	case map[string]any:
		kept := make(map[string]any, len(typed))
		for name, child := range typed {
			if pruned := pruneZero(child); !isZero(pruned) {
				kept[name] = pruned
			}
		}
		return kept
	case []any:
		kept := make([]any, 0, len(typed))
		for _, item := range typed {
			if pruned := pruneZero(item); !isZero(pruned) {
				kept = append(kept, pruned)
			}
		}
		return kept
	default:
		return node
	}
}

// isZero reports a value the loader would treat as absent.
func isZero(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed == ""
	case bool:
		return !typed
	case int64:
		return typed == 0
	case float64:
		return typed == 0
	case map[string]any:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	}
	return false
}

// plaintextNotice keeps the run's own advice: the wizard writes the password into
// the file, where anyone reading it reads the secret.
func plaintextNotice(account *config.Account) libconfig.SetupNotice {
	return libconfig.SetupNotice{Message: fmt.Sprintf(
		"password written in plaintext; prefer the keyring (`rbw add %s %s`) or %s",
		config.DefaultKeychainService, account.Email, account.EnvPasswordName())}
}

// validAccountName keeps the name usable as a bare TOML key and a cache file name.
func validAccountName(name string) bool {
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
			return false
		}
	}
	return name != ""
}

// validProtocol accepts the two protocols the loader knows, in any case.
func validProtocol(name string) bool {
	switch strings.ToLower(name) {
	case "ews", "imap":
		return true
	}
	return false
}

// validEmail requires a local part and a domain.
func validEmail(email string) bool {
	local, domain, ok := strings.Cut(email, "@")
	return ok && local != "" && domain != ""
}

// passwordKey names the credential of accounts.<name>.password and the variable
// that replaces it.
func passwordKey(key string) (string, bool) {
	rest, ok := strings.CutPrefix(key, "accounts.")
	if !ok {
		return "", false
	}
	name, ok := strings.CutSuffix(rest, ".password")
	if !ok || name == "" {
		return "", false
	}
	return (&config.Account{Name: name}).EnvPasswordName(), true
}
