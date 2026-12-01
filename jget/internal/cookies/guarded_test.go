package cookies

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

func TestKeychainNeverFlag(t *testing.T) {
	t.Setenv("JGET_KEYCHAIN_INTERACTION", "never")
	if !KeychainNever() {
		t.Fatal("never not detected")
	}
	t.Setenv("JGET_KEYCHAIN_INTERACTION", "always")
	if KeychainNever() {
		t.Fatal("always detected as never")
	}
}

func TestLoadGuardedPassesThrough(t *testing.T) {
	t.Setenv("JGET_KEYCHAIN_INTERACTION", "never")
	src, err := LoadGuarded(context.Background(), Options{Browser: "chrome", URL: "https://example.com/", Inline: &Inline{JSON: []byte(fixture)}})
	if err != nil {
		t.Fatalf("fast read failed: %v", err)
	}
	if len(src.Cookies) == 0 {
		t.Fatal("no cookies loaded")
	}
}

func TestLoadGuardedTimesOutOnAKeychainWait(t *testing.T) {
	t.Setenv("JGET_KEYCHAIN_INTERACTION", "never")
	previous := loadFunc
	loadFunc = func(context.Context, Options) (*Source, error) {
		time.Sleep(500 * time.Millisecond)
		return &Source{Browser: "chrome"}, nil
	}
	t.Cleanup(func() { loadFunc = previous })

	_, err := LoadGuarded(context.Background(), Options{Browser: "chrome", Timeout: 20 * time.Millisecond})
	if err == nil {
		t.Fatal("a blocked keychain read returned success")
	}
	if code := errs.CodeOf(err); code != errs.Blocked {
		t.Fatalf("code = %d, want blocked", code)
	}
	if !strings.Contains(err.Error(), "keychain") {
		t.Fatalf("error = %v", err)
	}
}

func TestLoadGuardedWithoutThePolicy(t *testing.T) {
	os.Unsetenv("JGET_KEYCHAIN_INTERACTION")
	if _, err := LoadGuarded(context.Background(), Options{Browser: "none"}); err != nil {
		t.Fatalf("plain read failed: %v", err)
	}
}
