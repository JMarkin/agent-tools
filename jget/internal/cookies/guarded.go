package cookies

import (
	"context"
	"os"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// loadFunc is the reader LoadGuarded wraps; tests replace it.
var loadFunc = Load

// KeychainNever reports whether the environment forbids a keychain prompt.
func KeychainNever() bool {
	return strings.EqualFold(os.Getenv("JGET_KEYCHAIN_INTERACTION"), "never")
}

// LoadGuarded reads cookies and turns a hanging keychain read into a typed
// error when JGET_KEYCHAIN_INTERACTION=never.
func LoadGuarded(ctx context.Context, o Options) (*Source, error) {
	if !KeychainNever() {
		return loadFunc(ctx, o)
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	type result struct {
		src *Source
		err error
	}
	done := make(chan result, 1)
	go func() {
		src, err := loadFunc(ctx, o)
		done <- result{src: src, err: err}
	}()
	select {
	case res := <-done:
		return res.src, res.err
	case <-time.After(timeout):
		return nil, errs.New(errs.Blocked, "cookie decryption is waiting for a keychain prompt").
			WithHint("unlock the keychain, or unset JGET_KEYCHAIN_INTERACTION=never to allow the prompt")
	}
}
