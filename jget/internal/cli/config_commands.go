package cli

import (
	"os"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/session"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/configcmd"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// envKeys mirrors applyEnv: the variable that overrides a setting. A setting the
// loader reads from no variable is absent here and stays a file or default value.
//
//nolint:gosec // variable names only: no credential value appears in this table.
var envKeys = map[string]string{
	"archive":            "JGET_ARCHIVE",
	"archive_dir":        "JGET_ARCHIVE_DIR",
	"archive_raw":        "JGET_ARCHIVE_RAW",
	"browser_path":       "JGET_BROWSER_PATH",
	"cdp_url":            "JGET_CDP_URL",
	"engine_idle":        "JGET_ENGINE_IDLE",
	"firefox_profile":    "JGET_FIREFOX_PROFILE",
	"guard_action":       "JGET_GUARD_ACTION",
	"guard_bypass":       "JGET_GUARD_BYPASS",
	"kitesurf_artifact":  "JGET_KITESURF_ARTIFACT",
	"max_stale":          "JGET_MAX_STALE",
	"no_vm_cookies":      "JGET_NO_VM_COOKIES",
	"no_warm_engine":     "JGET_NO_WARM_ENGINE",
	"ssrf_allow_private": "JGET_SSRF_ALLOW_PRIVATE",
	"ssrf_allowlist":     "JGET_SSRF_ALLOWLIST",
	"state_dir":          "JGET_STATE_DIR",
	"verbose":            "JGET_VERBOSE",
}

// configAdapter binds the shared `config` commands to jget's settings file. jget
// has no required field, so it stays without Setup and registers no `config init`.
func (a *app) configAdapter(root *cobra.Command) configcmd.Adapter {
	return configcmd.Adapter{
		Tool: Tool,
		ExplicitPath: func(cmd *cobra.Command) string {
			path, _ := cmd.Root().PersistentFlags().GetString("config")
			return path
		},
		Effective: func(loc libconfig.Location) ([]configcmd.Entry, error) {
			return a.effectiveEntries(loc, root.PersistentFlags())
		},
		SecretKey:   a.tokenKey,
		Credentials: a.credentialInventory,
	}
}

// keyringService is the identity a jget credential would answer under. jget reads
// tokens from the environment and the file only, so this names where one could
// live: shortcut, revisit when a run reads a keyring.
const keyringService = "jget"

// credentialInventory reports the selected document, preserving its source trust.
func (a *app) credentialInventory(loc libconfig.Location) ([]secret.Credential, error) {
	doc, err := libconfig.ReadDocument(loc.Path)
	if err != nil {
		return nil, err
	}
	body, err := toml.Marshal(doc)
	if err != nil {
		return nil, errs.Wrap(errs.Config, err, "read credential inventory")
	}
	var cfg Config
	if err := toml.Unmarshal(body, &cfg); err != nil {
		return nil, errs.Wrap(errs.Config, err, "read credential inventory")
	}
	creds, err := a.codeHostCredentials(cfg, loc)
	if err != nil {
		return nil, err
	}
	for i, instance := range cfg.Confluence.Instances {
		key := "confluence.instances[" + strconv.Itoa(i) + "].token"
		credential := tokenCredential(key, "", baseHost(instance.URL), key, instance.Token)
		credential.Trusted = loc.Trusted
		creds = append(creds, credential)
	}
	if err := validateCredentialReferences(creds); err != nil {
		return nil, err
	}
	sessions, err := session.New(a.cfg.StateDir).List()
	if err != nil {
		return nil, err
	}
	for _, name := range sessions {
		creds = append(creds, sessionCredentials(name)...)
	}
	return creds, nil
}

func validateCredentialReferences(creds []secret.Credential) error {
	for i := range creds {
		if creds[i].Preselected != nil {
			continue
		}
		if err := ref.Validate(creds[i].ConfigKey, creds[i].ConfigValue); err != nil {
			return errs.New(errs.Config, "%s: invalid credential reference", creds[i].ConfigKey)
		}
		creds[i].Ref, _ = ref.Reference(creds[i].ConfigValue)
	}
	return nil
}

// tokenCredentials lists the token of every declaration: the [github] section
// first, then the project file's code hosts, then the user's.
func (a *app) tokenCredentials() []secret.Credential {
	creds := make([]secret.Credential, 0, 1+len(a.cfg.CodeHosts)+len(a.project.CodeHosts))
	if a.compatDeclared() {
		creds = append(creds, tokenCredential("github.token", "GITHUB_TOKEN", "github",
			"github.token", a.compatToken()))
	}
	for _, hosts := range [][]CodeHostEntry{a.project.CodeHosts, a.cfg.CodeHosts} {
		for i, entry := range hosts {
			key := "code_hosts[" + strconv.Itoa(i) + "].token"
			creds = append(creds, tokenCredential(key, hostTokenEnv(hosts, key),
				baseHost(entry.URL), key, entry.Token))
		}
	}
	return creds
}

// tokenCredential describes one token field; its value stays a yes/no answer.
func tokenCredential(name, envName, account, key, value string) secret.Credential {
	return secret.Credential{
		Name:        name,
		EnvName:     envName,
		Service:     keyringService,
		Account:     account,
		ConfigKey:   key,
		ConfigValue: value,
	}
}

// compatToken is the [github] token the run would use, in its own order.
func (a *app) compatToken() string {
	for _, section := range []GitHubConfig{a.project.GitHub, a.cfg.GitHub} {
		if token := strings.TrimSpace(section.Token); token != "" {
			return token
		}
	}
	return ""
}

// sessionCredentials names the two login variables and the stored jar of one
// session: all three carry the same login.
func sessionCredentials(name string) []secret.Credential {
	prefix := "JGET_LOGIN_" + strings.ToUpper(name)
	base := secret.Credential{Service: keyringService, Account: name, Trusted: true}
	user, password, jar := base, base, base
	user.Name, user.EnvName = "session "+name+" user", prefix+"_USER"
	password.Name, password.EnvName = "session "+name+" password", prefix+"_PASSWORD"
	jar.Name, jar.ConfigKey, jar.ConfigValue = "session "+name+" cookies", "session "+name, "stored"
	return []secret.Credential{user, password, jar}
}

// effectiveEntries loads the destination the way a run would and flattens it, so
// every line is a value this file really produces.
func (a *app) effectiveEntries(loc libconfig.Location, flags *pflag.FlagSet) ([]configcmd.Entry, error) {
	doc, err := libconfig.ReadDocument(loc.Path)
	if err != nil {
		return nil, err
	}
	cfg, err := a.settingsFor(loc)
	if err != nil {
		return nil, err
	}
	tree, err := document(cfg)
	if err != nil {
		return nil, err
	}
	changed := changedKeys(flags)
	if err := a.applyFlags(tree, changed); err != nil {
		return nil, err
	}
	return entries(tree, doc, override(changed)), nil
}

// applyFlags copies the flag-set keys of the run's own config into tree: a flag is
// no part of a file, so it outranks whichever file --global or --local selects.
func (a *app) applyFlags(tree map[string]any, changed map[string]bool) error {
	if len(changed) == 0 {
		return nil
	}
	own, err := document(a.cfg)
	if err != nil {
		return err
	}
	for key := range changed {
		if value, ok := own[key]; ok {
			tree[key] = value
		}
	}
	return nil
}

// settingsFor returns the config a destination produces: the run's own file, which
// the loader already merged, or another file loaded and overridden the same way,
// minus the flags bound to the first one.
func (a *app) settingsFor(loc libconfig.Location) (Config, error) {
	if loc.Path == a.cfgPath {
		return a.cfg, nil
	}
	cfg := Default()
	if !loc.Missing {
		if err := cfg.loadFile(loc.Path); err != nil {
			return Config{}, errs.Wrap(errs.Config, err, "read %s", loc.Path)
		}
	}
	cfg.applyEnv()
	return cfg, nil
}

// document renders the config in the shape the file has, so one flattening serves
// the effective values and the document keys jget does not know.
func document(cfg Config) (map[string]any, error) {
	body, err := toml.Marshal(cfg)
	if err != nil {
		return nil, errs.Wrap(errs.Config, err, "render configuration")
	}
	tree := map[string]any{}
	if err := toml.Unmarshal(body, &tree); err != nil {
		return nil, errs.Wrap(errs.Config, err, "render configuration")
	}
	return tree, nil
}

// entries flattens the tree, then appends the document keys jget does not know: a
// write keeps them, so a show that hides them would misreport the file.
func entries(tree, doc map[string]any, override func(string) string) []configcmd.Entry {
	flat := leaves("", tree, any(doc), override)
	if len(doc) == 0 {
		return flat
	}
	known := make(map[string]struct{}, len(flat))
	for _, entry := range flat {
		known[entry.Key] = struct{}{}
	}
	for _, entry := range leaves("", any(doc), any(doc), override) {
		if _, ok := known[entry.Key]; !ok {
			flat = dropContainer(flat, entry.Key)
			flat = append(flat, entry)
		}
	}
	return flat
}

// dropContainer removes the empty table or array a key replaces: the loader keeps a
// project file's credential sections out of the config, so only the document has them.
func dropContainer(flat []configcmd.Entry, key string) []configcmd.Entry {
	kept := make([]configcmd.Entry, 0, len(flat))
	for _, entry := range flat {
		if strings.HasPrefix(key, entry.Key+".") || strings.HasPrefix(key, entry.Key+"[") {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}

// leaves flattens node into dotted keys, naming array items [n] so a printed key
// is one `config set` accepts.
func leaves(key string, node, file any, override func(string) string) []configcmd.Entry {
	switch typed := node.(type) {
	case map[string]any:
		if len(typed) == 0 {
			return []configcmd.Entry{{Key: key, Value: typed, Origin: origin(key, file, override)}}
		}
		out := make([]configcmd.Entry, 0, len(typed))
		for name, child := range typed {
			out = append(out, leaves(join(key, name), child, table(file, name), override)...)
		}
		return out
	case []any:
		if len(typed) == 0 {
			return []configcmd.Entry{{Key: key, Value: typed, Origin: origin(key, file, override)}}
		}
		out := make([]configcmd.Entry, 0, len(typed))
		for i, item := range typed {
			out = append(out, leaves(key+"["+strconv.Itoa(i)+"]", item, element(file, i), override)...)
		}
		return out
	}
	return []configcmd.Entry{{Key: key, Value: node, Origin: origin(key, file, override)}}
}

// origin labels a leaf in the order the loader applies: an override, then the file,
// then the default.
func origin(key string, file any, override func(string) string) string {
	if name := override(key); name != "" {
		return name
	}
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

// changedKeys names the settings a flag on this command line set. A flag binds the
// key with the same name and dashes folded to underscores, except the two flags
// that are not settings. VisitAll, not Visit: cobra parses through the command's own
// set, which leaves the parent's set of set flags empty.
func changedKeys(flags *pflag.FlagSet) map[string]bool {
	keys := map[string]bool{}
	flags.VisitAll(func(flag *pflag.Flag) {
		if !flag.Changed || flag.Name == "config" || flag.Name == "print-config" {
			return
		}
		keys[strings.ReplaceAll(flag.Name, "-", "_")] = true
	})
	return keys
}

// override reports the source that beats the file for a key: a changed flag, then
// the environment variable applyEnv reads.
func override(flags map[string]bool) func(string) string {
	return func(key string) string {
		name := baseKey(key)
		if flags[name] {
			return "flag"
		}
		if variable := envKeys[name]; variable != "" && os.Getenv(variable) != "" {
			return "env"
		}
		return ""
	}
}

// baseKey drops the array index: an override applies to the whole array.
func baseKey(key string) string {
	name, _, _ := strings.Cut(key, "[")
	return name
}

// tokenKey reports the credential a token key holds and the variable that replaces
// it. Only a declared code host names a variable: its entry carries the name and
// the kind the variable is built from.
func (a *app) tokenKey(key string) (string, bool) {
	if key == "github.token" {
		return "GITHUB_TOKEN", true
	}
	if !strings.HasSuffix(key, ".token") {
		return "", false
	}
	return hostTokenEnv(a.cfg.CodeHosts, key), true
}

// hostTokenEnv names the variable of the code host a token key belongs to, empty
// when the key names no declared entry.
func hostTokenEnv(hosts []CodeHostEntry, key string) string {
	rest, ok := strings.CutPrefix(key, "code_hosts[")
	if !ok {
		return ""
	}
	digits, ok := strings.CutSuffix(rest, "].token")
	if !ok {
		return ""
	}
	index, err := strconv.Atoi(digits)
	if err != nil || index < 0 || index >= len(hosts) {
		return ""
	}
	entry := hosts[index]
	if name := strings.TrimSpace(entry.Name); name != "" {
		return libconfig.EnvName(Tool, name, "TOKEN")
	}
	if known, ok := vendors[fetch.Kind(entry.Kind)]; ok && baseHost(entry.URL) == known.host {
		return known.variable
	}
	return libconfig.EnvName(Tool, entry.Kind, "TOKEN")
}
