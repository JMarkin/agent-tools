// Package session stores named cookie jars encrypted with AES-256-GCM.
package session

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// keySize is the AES-256 key length.
const keySize = 32

// Store keeps one jar per name under <state>/sessions.
type Store struct {
	Dir     string
	KeyPath string
}

// StoredCookie is the on-disk shape of one cookie.
type StoredCookie struct {
	Name     string     `json:"name"`
	Value    string     `json:"value"`
	Domain   string     `json:"domain"`
	Path     string     `json:"path"`
	Secure   bool       `json:"secure"`
	HTTPOnly bool       `json:"http_only"`
	Expires  *time.Time `json:"expires,omitempty"`
}

// New returns a store rooted in the state directory.
func New(stateDir string) *Store {
	return &Store{
		Dir:     filepath.Join(stateDir, "sessions"),
		KeyPath: filepath.Join(stateDir, "session.key"),
	}
}

// Validate rejects a session name that would escape the store.
func Validate(name string) error {
	if name == "" {
		return errs.New(errs.Usage, "session name is empty")
	}
	if strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return errs.New(errs.Usage, "bad session name %q", name)
	}
	return nil
}

// Save writes the cookies of one session.
func (s *Store) Save(name string, cookies []StoredCookie) error {
	if err := Validate(name); err != nil {
		return err
	}
	key, err := s.key()
	if err != nil {
		return err
	}
	payload, err := json.Marshal(cookies)
	if err != nil {
		return errs.Wrap(errs.Failure, err, "encode session %q", name)
	}
	sealed, err := seal(key, payload)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return errs.Wrap(errs.Failure, err, "create %s", s.Dir)
	}
	path := s.jarPath(name)
	if err := os.WriteFile(path, sealed, 0o600); err != nil {
		return errs.Wrap(errs.Failure, err, "write %s", path)
	}
	return nil
}

// Load reads the cookies of one session. A wrong key fails loudly and never
// resets the jar.
func (s *Store) Load(name string) ([]StoredCookie, error) {
	if err := Validate(name); err != nil {
		return nil, err
	}
	key, err := s.readKey()
	if err != nil {
		return nil, err
	}
	path := s.jarPath(name)
	sealed, err := os.ReadFile(path) //nolint:gosec // path is derived from the state dir
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errs.New(errs.Usage, "no session %q", name).
				WithHint("create it with `jget login <url> --session %s`", name)
		}
		return nil, errs.Wrap(errs.Failure, err, "read %s", path)
	}
	payload, err := open(key, sealed)
	if err != nil {
		return nil, errs.New(errs.Failure, "session %q cannot be decrypted", name).
			WithHint("the key in %s does not match this jar; remove the jar instead of overwriting the key", s.KeyPath)
	}
	var cookies []StoredCookie
	if err := json.Unmarshal(payload, &cookies); err != nil {
		return nil, errs.Wrap(errs.Failure, err, "decode session %q", name)
	}
	return cookies, nil
}

// List reports the stored session names.
func (s *Store) List() ([]string, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, errs.Wrap(errs.Failure, err, "read %s", s.Dir)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jar") {
			continue
		}
		names = append(names, strings.TrimSuffix(e.Name(), ".jar"))
	}
	sort.Strings(names)
	return names, nil
}

// Remove deletes one jar.
func (s *Store) Remove(name string) error {
	if err := Validate(name); err != nil {
		return err
	}
	if err := os.Remove(s.jarPath(name)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errs.New(errs.Usage, "no session %q", name)
		}
		return errs.Wrap(errs.Failure, err, "remove session %q", name)
	}
	return nil
}

// jarPath is the file of one session.
func (s *Store) jarPath(name string) string { return filepath.Join(s.Dir, name+".jar") }

// readKey reads the master key, which is created on first use.
func (s *Store) readKey() ([]byte, error) {
	key, err := os.ReadFile(s.KeyPath) //nolint:gosec // path is derived from the state dir
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errs.New(errs.Usage, "no session key at %s", s.KeyPath).
				WithHint("create a session first")
		}
		return nil, errs.Wrap(errs.Failure, err, "read %s", s.KeyPath)
	}
	if len(key) != keySize {
		return nil, errs.New(errs.Failure, "session key at %s is %d bytes, want %d", s.KeyPath, len(key), keySize)
	}
	return key, nil
}

// key returns the master key, creating it with 0600 on first use.
func (s *Store) key() ([]byte, error) {
	key, err := s.readKey()
	if err == nil {
		return key, nil
	}
	if !strings.Contains(err.Error(), "no session key") {
		return nil, err
	}
	fresh := make([]byte, keySize)
	if _, err := rand.Read(fresh); err != nil {
		return nil, errs.Wrap(errs.Failure, err, "generate session key")
	}
	if err := os.MkdirAll(filepath.Dir(s.KeyPath), 0o700); err != nil {
		return nil, errs.Wrap(errs.Failure, err, "create %s", filepath.Dir(s.KeyPath))
	}
	if err := os.WriteFile(s.KeyPath, fresh, 0o600); err != nil {
		return nil, errs.Wrap(errs.Failure, err, "write %s", s.KeyPath)
	}
	return fresh, nil
}

// seal encrypts a payload with AES-256-GCM.
func seal(key, payload []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "cipher")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "gcm")
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, errs.Wrap(errs.Failure, err, "nonce")
	}
	return gcm.Seal(nonce, nonce, payload, nil), nil
}

// open decrypts a sealed payload.
func open(key, sealed []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, errors.New("ciphertext too short")
	}
	nonce, body := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	return gcm.Open(nil, nonce, body, nil)
}
