package ref

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

// DefaultTimeout bounds one read. It is longer than the keyring's because it
// crosses a network.
const DefaultTimeout = 5 * time.Second

// maxBody caps one response, so a wrong endpoint cannot fill memory.
const maxBody = 1 << 20

// DefaultBackend is the key of the bare [vault] table: a reference without a
// backend name reads it.
const DefaultBackend = ""

// Backend is one configured vault. It names an address and nothing secret.
type Backend struct {
	Name      string
	Address   string
	Namespace string
	CAFile    string
	// Version selects the key/value layout: 1 or 2, defaulting to 2.
	Version int
	Timeout time.Duration
}

// send is the production transport seam; tests swap it, as every other seam in
// this repo does, so no test needs a server.
var send = func(client *http.Client, request *http.Request) (*http.Response, error) {
	return client.Do(request)
}

// readVault reads one field of one record, and reports a miss and a failure
// apart: a missing path means the config is wrong, an unreachable vault means
// the source did not answer.
func readVault(o Options, r reference) (string, error) {
	backend, found := o.Vaults[r.backend]
	if !found {
		name := r.backend
		if name == "" {
			name = "default"
		}
		return "", errs.New(errs.Config, "no vault backend named %q is configured", name)
	}
	if backend.Version == 0 {
		backend.Version = 2
	}
	if backend.Version != 1 && backend.Version != 2 {
		return "", errs.New(errs.Config, "vault %s kv must be 1 or 2", backend.Name)
	}
	if o.Token == nil {
		return "", errs.New(errs.Config, "vault %s is configured but no token source is", backend.Name)
	}
	// The chain can return a config token alongside an earlier keyring failure.
	token, _ := o.Token()
	if token == "" {
		return "", errs.New(errs.Config, "vault %s is configured but no token answers", backend.Name)
	}
	errs.Register(token)
	request, err := readRequest(backend, token, r.arg)
	if err != nil {
		return "", err
	}
	return fetch(backend, request, r.arg, r.field)
}

// readRequest builds one GET: KV v2 reads through /data/, KV v1 reads directly.
func readRequest(backend Backend, token, target string) (*http.Request, error) {
	mount, secretPath, found := strings.Cut(target, "/")
	if !found || mount == "" || secretPath == "" {
		return nil, errs.New(errs.Config, "%s must be MOUNT/PATH", target)
	}
	// The contract defaults kv to 2, so anything but an explicit 1 reads through
	// /data/: an unset version in a config file must not pick the older layout.
	collection := "data"
	if backend.Version == 1 {
		collection = ""
	}
	endpoint, err := url.Parse(strings.TrimRight(backend.Address, "/") +
		"/" + path.Join("v1", mount, collection, secretPath))
	if err != nil || endpoint.Scheme == "" || endpoint.Host == "" {
		return nil, errs.New(errs.Config, "vault %s has an address that is not a URL", backend.Name)
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint.String(), http.NoBody)
	if err != nil {
		return nil, errs.New(errs.Config, "vault %s has an address that is not a URL", backend.Name)
	}
	request.Header.Set("X-Vault-Token", token)
	if backend.Namespace != "" {
		request.Header.Set("X-Vault-Namespace", backend.Namespace)
	}
	return request, nil
}

// fetch performs the read inside the backend's deadline. Target is the
// MOUNT/PATH as written: diagnostics never show the engine's internal layout.
func fetch(backend Backend, request *http.Request, target, field string) (string, error) {
	ctx, cancel := context.WithTimeout(request.Context(), timeoutOf(backend))
	defer cancel()
	transport, err := vaultTransport(backend.CAFile)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: timeoutOf(backend), CheckRedirect: noRedirect,
		Transport: transport}
	if owned, ok := transport.(*http.Transport); ok && backend.CAFile != "" {
		defer owned.CloseIdleConnections()
	}

	response, err := send(client, request.WithContext(ctx))
	if err != nil {
		return "", failed(backend, target, "did not answer")
	}
	defer response.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if readErr != nil {
		return "", failed(backend, target, "answered incompletely")
	}
	return record(backend, response.StatusCode, body, target, field)
}

// record turns one response into a value, or into the reason there is none.
func record(backend Backend, status int, body []byte, target, field string) (string, error) {
	switch {
	case status == http.StatusNotFound:
		return "", errs.New(errs.Config, "vault %s holds no %s", backend.Name, target)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "", failed(backend, target, "refused the token")
	case status < 200 || status >= 300:
		return "", failed(backend, target, fmt.Sprintf("answered %d", status))
	}
	value, found := fieldOf(body, backend.Version, field)
	switch {
	case !found:
		return "", errs.New(errs.Config, "vault %s holds no %s field %q", backend.Name, target, field)
	case value == "":
		return "", errs.New(errs.Config, "the %q field of %s in vault %s is empty", field, target, backend.Name)
	}
	return value, nil
}

// fieldOf lifts one field out of a KV response, unwrapping the v2 envelope.
// A body that is not the expected shape is a miss, never a crash.
func fieldOf(body []byte, version int, field string) (string, bool) {
	var outer struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &outer) != nil || len(outer.Data) == 0 {
		return "", false
	}
	fields := map[string]any{}
	if version == 2 {
		var nested struct {
			Data map[string]any `json:"data"`
		}
		if json.Unmarshal(outer.Data, &nested) != nil {
			return "", false
		}
		fields = nested.Data
	} else if json.Unmarshal(outer.Data, &fields) != nil {
		return "", false
	}
	return scalar(fields[field])
}

// scalar renders one field. A number or a bool is usable; a nested value is not,
// because a credential is a string.
func scalar(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case bool:
		return fmt.Sprintf("%t", typed), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	}
	return "", false
}

// noRedirect refuses a redirect: the standard library strips only its own
// credential headers, so it would forward X-Vault-Token to another host.
func noRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

func timeoutOf(backend Backend) time.Duration {
	if backend.Timeout <= 0 {
		return DefaultTimeout
	}
	return backend.Timeout
}

// failed reports a source that did not answer, naming the backend and the path
// and never the token or the response body.
func failed(backend Backend, target, reason string) error {
	return errs.New(errs.Upstream, "vault %s at %s chose %s: %s", backend.Name, liblog.URLTarget(backend.Address), target, reason).
		WithHint("check the address, the token and whether the vault is unsealed")
}
