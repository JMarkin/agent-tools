package session

import (
	"os"
	"path/filepath"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// cookies is a fixture jar.
func cookies(name string) []StoredCookie {
	return []StoredCookie{
		{Name: name, Value: "secret-value", Domain: "example.com", Path: "/", Secure: true},
		{Name: "csrf", Value: "another-secret", Domain: "example.com", Path: "/"},
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	want := cookies("session_id")
	if err := store.Save("work", want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load("work")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) || got[0].Name != want[0].Name || got[0].Value != want[0].Value {
		t.Fatalf("loaded %+v", got)
	}
}

func TestKeyFileIsPrivate(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	if err := store.Save("work", cookies("sid")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(store.KeyPath)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("key mode = %o, want 600", mode)
	}
	jar, err := os.Stat(filepath.Join(store.Dir, "work.jar"))
	if err != nil {
		t.Fatal(err)
	}
	if mode := jar.Mode().Perm(); mode != 0o600 {
		t.Fatalf("jar mode = %o, want 600", mode)
	}
}

func TestJarIsCiphertext(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	if err := store.Save("work", cookies("sid")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(store.Dir, "work.jar"))
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{"secret-value", "session_id"} {
		if contains(raw, needle) {
			t.Fatalf("jar holds plaintext %q", needle)
		}
	}
}

// contains reports whether b holds the text.
func contains(b []byte, text string) bool {
	return text != "" && len(b) >= len(text) && indexOf(string(b), text) >= 0
}

// indexOf is a plain substring search.
func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}

func TestWrongKeyFailsLoudly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store := New(dir)
	if err := store.Save("work", cookies("sid")); err != nil {
		t.Fatal(err)
	}
	// Replace the key with another one: the jar must not decrypt and must not be reset.
	replacement := make([]byte, keySize)
	for i := range replacement {
		replacement[i] = byte(i + 1)
	}
	if err := os.WriteFile(store.KeyPath, replacement, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := store.Load("work")
	if err == nil {
		t.Fatal("a wrong key decrypted the jar")
	}
	if code := errs.CodeOf(err); code != errs.Failure {
		t.Fatalf("code = %d, want failure", code)
	}
	if !contains([]byte(err.Error()), "cannot be decrypted") {
		t.Fatalf("error = %v", err)
	}
	raw, readErr := os.ReadFile(filepath.Join(store.Dir, "work.jar"))
	if readErr != nil || len(raw) == 0 {
		t.Fatal("the jar was reset after a failed decryption")
	}
}

func TestMissingJarAndKey(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	if _, err := store.Load("absent"); err == nil {
		t.Fatal("a missing jar loaded")
	} else if code := errs.CodeOf(err); code != errs.Usage {
		t.Fatalf("code = %d, want usage", code)
	}
	if _, err := store.Load("absent"); err == nil {
		t.Fatal("a missing key loaded")
	}
}

func TestListAndRemove(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	for _, name := range []string{"work", "home"} {
		if err := store.Save(name, cookies("sid")); err != nil {
			t.Fatal(err)
		}
	}
	assertNames(t, store, "home", "work")
	if err := store.Remove("work"); err != nil {
		t.Fatal(err)
	}
	assertNames(t, store, "home")
	if err := store.Remove("work"); err == nil {
		t.Fatal("removing an absent session succeeded")
	}
}

// assertNames checks the stored session names in order.
func assertNames(t *testing.T, store *Store, want ...string) {
	t.Helper()
	names, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for i, name := range want {
		if names[i] != name {
			t.Fatalf("names = %v, want %v", names, want)
		}
	}
}

func TestBadNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "../escape", "a/b", ".hidden"} {
		if err := Validate(name); err == nil {
			t.Fatalf("%q accepted", name)
		}
	}
}

func TestKeyOfWrongLengthIsRejected(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	if err := os.WriteFile(store.KeyPath, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := store.Load("work")
	if err == nil {
		t.Fatal("a short key was accepted")
	}
	if code := errs.CodeOf(err); code != errs.Failure {
		t.Fatalf("code = %d, want failure", code)
	}
	if !contains([]byte(err.Error()), "want 32") {
		t.Fatalf("error = %v", err)
	}
}

func TestListOnMissingDirectory(t *testing.T) {
	t.Parallel()
	store := New(filepath.Join(t.TempDir(), "absent"))
	names, err := store.List()
	if err != nil {
		t.Fatalf("a missing sessions dir must not fail: %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("names = %v", names)
	}
}

func TestCorruptedJarFails(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	if err := store.Save("work", cookies("sid")); err != nil {
		t.Fatal(err)
	}
	jar := filepath.Join(store.Dir, "work.jar")
	if err := os.WriteFile(jar, []byte("not ciphertext"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load("work"); err == nil {
		t.Fatal("a corrupted jar loaded")
	}
}

func TestSaveReplacesTheJar(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	if err := store.Save("work", cookies("first")); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("work", cookies("second")); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load("work")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Name != "second" {
		t.Fatalf("jar holds %q", got[0].Name)
	}
}

func TestSaveWithUnreadableKeyFails(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(store.KeyPath), 0o700); err != nil {
		t.Fatal(err)
	}
	// A directory where the key file should be makes both read and write fail.
	if err := os.MkdirAll(store.KeyPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("work", cookies("sid")); err == nil {
		t.Fatal("save succeeded with an unusable key path")
	}
}

func TestLoadWithNonJSONPayloadFails(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	if err := store.Save("work", cookies("sid")); err != nil {
		t.Fatal(err)
	}
	key, err := store.key()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := seal(key, []byte("not json at all"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Dir, "work.jar"), sealed, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load("work"); err == nil {
		t.Fatal("a non-JSON payload was accepted")
	}
}

func TestRemoveAndSaveFailures(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	jar := filepath.Join(store.Dir, "work.jar")
	if err := os.MkdirAll(jar, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jar, "child"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove("work"); err == nil {
		t.Fatal("removing a directory named like a jar succeeded")
	}
	blocked := New(filepath.Join(t.TempDir(), "state"))
	if err := os.MkdirAll(filepath.Dir(blocked.Dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked.Dir, []byte("a file where the sessions dir should be"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := blocked.Save("work", cookies("sid")); err == nil {
		t.Fatal("save succeeded with a file in place of the sessions dir")
	}
}

func TestShortCiphertextFails(t *testing.T) {
	t.Parallel()
	store := New(t.TempDir())
	if err := store.Save("work", cookies("sid")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Dir, "work.jar"), []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load("work"); err == nil {
		t.Fatal("a short ciphertext was accepted")
	}
}
